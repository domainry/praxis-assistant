package recording

import (
	"context"
	"errors"
	"time"

	"github.com/domainry/domainry-foundation/apperror"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func LabelSpeakerHandler() (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.LabelSpeaker, ObjectKey: recording.ObjectKey, Label: "标注说话人",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.SpeakerLabelAudit, HandlerRevision: recording.SpeakerActionRevision,
		InputType: runtimeext.TypeIdentity[recording.LabelSpeakerRequest](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.LabelSpeakerRequest](),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		OutputFields:     runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.OccasionRangeObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
		},
	}, func(exec runtimeext.ActionExecution) (*speakerBinding, error) {
		return &speakerBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *speakerBinding, request recording.LabelSpeakerRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		result, err := usecase.LabelSpeaker(ctx, caps, request.Label)
		switch {
		case errors.Is(err, recording.ErrInvalidSpeaker):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidSpeaker, Message: err.Error()}
		case errors.Is(err, recording.ErrSpeakerLabelChanged):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeSpeakerLabelChanged, Message: err.Error()}
		case errors.Is(err, recording.ErrVoiceMatchStale):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.VoiceMatchStale, Message: err.Error()}
		}
		return result, transcriptStateError(err)
	})
}

type speakerBinding struct {
	exec            runtimeext.ActionExecution
	recordingID     string
	defaultOccasion string
	newConsent      voiceConsent
	confirmation    recording.VoiceprintSegment
	stagedParent    bool
}

func (b *speakerBinding) LoadSpeaker(ctx context.Context, segmentID string) (recording.SpeakerAssignment, error) {
	id := b.recordingID
	if !recording.ValidReference(id) {
		return recording.SpeakerAssignment{}, recording.ErrInvalidSpeaker
	}
	item, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.SpeakerAssignment{}, err
	}
	if item.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.SpeakerAssignment{}, recording.ErrInvalidSpeaker
	}
	b.defaultOccasion, _ = item.Fields[recording.FieldOccasion].(string)
	segment, err := getAnalysisRecord(ctx, b.exec, recording.TranscriptSegmentObject, segmentID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.SpeakerAssignment{}, err
	}
	if segment.Fields[recording.FieldSuperseded] == true {
		return recording.SpeakerAssignment{}, recording.ErrTranscriptLayoutConflict
	}
	if segment.Fields[recording.FieldRecording] != id {
		return recording.SpeakerAssignment{}, recording.ErrInvalidSpeaker
	}
	b.confirmation = voiceprintSegment(segment)
	label := b.confirmation.Speaker
	if label == "" {
		return recording.SpeakerAssignment{}, nil
	}
	result, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: id},
			{Field: recording.FieldSpeakerLabel, Operator: "eq", Value: label},
		},
	})
	current := recording.SpeakerAssignment{Label: label}
	if err != nil || len(result.Records) == 0 {
		return current, err
	}
	entry := result.Records[0]
	current.ID = entry.ID
	current.ContactID, _ = entry.Fields[recording.FieldContact].(string)
	current.MatchID, _ = entry.Fields[recording.FieldConfirmedMatch].(string)
	current.Revision = recordInteger(entry.Fields[recording.FieldRevision])
	return current, nil
}

func (b speakerBinding) ResolveMatch(ctx context.Context, id, label string, updatedAt int64) (string, error) {
	row, err := getAnalysisRecord(ctx, b.exec, recording.VoiceMatchObject, id, runtimeext.QueryGet)
	if err != nil {
		return "", voiceMatchEvidenceError(err)
	}
	match, err := voiceMatchSnapshot(row)
	if err != nil || !match.CanConfirm(b.recordingID, label, updatedAt) {
		return "", recording.ErrVoiceMatchStale
	}
	enrollment, err := getAnalysisRecord(ctx, b.exec, recording.VoiceEnrollmentObject, match.EnrollmentID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return "", voiceMatchEvidenceError(err)
	}
	source := voiceprintBinding{exec: b.exec}
	valid, err := source.validMatchSource(ctx, enrollment, b.exec.Principal().UserID)
	if err != nil {
		return "", voiceMatchEvidenceError(err)
	}
	if !valid || enrollment.Fields[recording.FieldContact] != match.ContactID {
		return "", recording.ErrVoiceMatchStale
	}
	return match.ContactID, nil
}

func voiceMatchSnapshot(row runtimeext.Record) (recording.VoiceMatchSnapshot, error) {
	modified, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return recording.VoiceMatchSnapshot{}, err
	}
	match := recording.VoiceMatchSnapshot{UpdatedAt: modified.UnixMilli()}
	match.RecordingID, _ = row.Fields[recording.FieldRecording].(string)
	match.Speaker, _ = row.Fields[recording.FieldSpeakerLabel].(string)
	match.Status, _ = row.Fields[recording.FieldStatus].(string)
	match.FailureCode, _ = row.Fields[recording.FieldFailure].(string)
	match.ContactID, _ = row.Fields[recording.FieldContact].(string)
	match.EnrollmentID, _ = row.Fields[recording.FieldEnrollment].(string)
	return match, nil
}

func voiceMatchEvidenceError(err error) error {
	if apperror.CodeOf(err) == runtimeext.ErrorCodeRecordNotFound {
		return recording.ErrVoiceMatchStale
	}
	return err
}

func (b speakerBinding) RequireContact(ctx context.Context, id string) error {
	item, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return err
	}
	if item.Fields[recording.FieldStatus] != recording.ContactActive {
		return recording.ErrInvalidSpeaker
	}
	return nil
}

func (b *speakerBinding) CreateContact(ctx context.Context, name string, grant bool) (string, error) {
	fields := map[string]any{recording.FieldName: name}
	if grant {
		fields = voiceConsentFields(1, runtimeInstant(time.Now().UnixMilli()))
		fields[recording.FieldName] = name
	}
	created, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.ContactObject, Fields: fields,
	})
	if err == nil {
		b.newConsent = consentFromRecord(created.Record)
	}
	return created.Record.ID, err
}

func (b *speakerBinding) AssignUnknownSpeaker(ctx context.Context, segmentID string) (string, error) {
	if b.confirmation.ID != segmentID || b.confirmation.Speaker != "" {
		return "", recording.ErrSpeakerLabelChanged
	}
	if err := b.stageParent(ctx); err != nil {
		return "", err
	}
	label := recording.ManualSpeakerLabel(b.exec.Identity().ExecutionID)
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: segmentID,
		Fields: map[string]any{recording.FieldSpeakerLabel: label},
	})
	if err != nil {
		return "", err
	}
	// Runtime's read queries see committed records inside the action.
	b.confirmation.Speaker = label
	return label, nil
}

func (b *speakerBinding) stageParent(ctx context.Context) error {
	if b.stagedParent {
		return nil
	}
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: b.recordingID,
		Fields: map[string]any{recording.FieldSpeakersChanged: runtimeInstant(time.Now().UnixMilli())},
	})
	b.stagedParent = err == nil
	return err
}

func (b *speakerBinding) SaveSpeaker(ctx context.Context, assignment recording.SpeakerAssignment) (string, error) {
	parent := b.recordingID
	if err := b.stageParent(ctx); err != nil {
		return "", err
	}
	var contact any
	if assignment.ContactID != "" {
		contact = assignment.ContactID
	}
	var source any
	if assignment.MatchID != "" {
		source = assignment.MatchID
	}
	mutation := runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.SpeakerAssignmentObject,
		Fields: map[string]any{recording.FieldContact: contact, recording.FieldRevision: assignment.Revision, recording.FieldConfirmedMatch: source},
	}
	if assignment.ID == "" {
		mutation.Fields[recording.FieldRecording] = parent
		mutation.Fields[recording.FieldSpeakerLabel] = assignment.Label
	} else {
		mutation.Operation = runtimeext.MutationConditionalUpdate
		mutation.RecordID = assignment.ID
		mutation.Predicates = []runtimeext.Predicate{{Field: recording.FieldRevision, Operator: "eq", Value: assignment.Revision - 1}}
	}
	result, err := b.exec.ApplyRecordMutation(ctx, mutation)
	if err == nil && !result.Applied {
		return "", recording.ErrSpeakerLabelChanged
	}
	return result.Record.ID, err
}
