package recording

import (
	"context"
	"errors"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func ReassignSegmentSpeakerHandler() (runtimeext.BusinessHandler, error) {
	descriptor := runtimeext.HandlerDescriptor{
		ActionKey: recording.ReassignSegmentSpeaker, ObjectKey: recording.ObjectKey, Label: "调整片段说话人",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.ReassignSegmentSpeakerAudit, HandlerRevision: recording.ReassignSegmentSpeakerRevision,
		InputType: runtimeext.TypeIdentity[recording.SegmentSpeakerRequest](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.SegmentSpeakerRequest](),
		OutputFields:  runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate, runtimeext.ObjectCapabilityExists}},
			{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityExists}},
			{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate}},
		},
	}
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (*transcriptSpeakerBinding, error) {
		return &transcriptSpeakerBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *transcriptSpeakerBinding, request recording.SegmentSpeakerRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		output, err := usecase.ReassignSegmentSpeaker(ctx, caps, request.Edit)
		switch {
		case errors.Is(err, recording.ErrSegmentSpeakerInvalid):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeSegmentSpeakerInvalid, Message: err.Error()}
		case errors.Is(err, recording.ErrSegmentSpeakerConflict):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeSegmentSpeakerConflict, Message: err.Error()}
		}
		return output, transcriptStateError(err)
	})
}

type transcriptSpeakerBinding struct {
	exec        runtimeext.ActionExecution
	recordingID string
}

func (binding transcriptSpeakerBinding) NewSpeakerLabel() string {
	return recording.ManualSpeakerLabel(binding.exec.Identity().ExecutionID)
}

func (binding transcriptSpeakerBinding) LockSegmentSpeaker(ctx context.Context, segmentID string) (recording.SegmentSpeaker, error) {
	recordingID := binding.recordingID
	if !recording.ValidReference(binding.recordingID) {
		return recording.SegmentSpeaker{}, recording.ErrSegmentSpeakerInvalid
	}
	parent, err := getAnalysisRecord(ctx, binding.exec, recording.ObjectKey, recordingID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.SegmentSpeaker{}, err
	}
	if parent.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.SegmentSpeaker{}, recording.ErrTranscriptEditPending
	}
	result, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{Operation: runtimeext.QueryGetForUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: segmentID})
	if err != nil {
		return recording.SegmentSpeaker{}, err
	}
	if len(result.Records) != 1 || result.Records[0].ID != segmentID || result.Records[0].Fields[recording.FieldRecording] != recordingID {
		return recording.SegmentSpeaker{}, recording.ErrTranscriptSegmentGone
	}
	segment := result.Records[0]
	if segment.Fields[recording.FieldSuperseded] == true {
		return recording.SegmentSpeaker{}, recording.ErrTranscriptLayoutConflict
	}
	current, _ := segment.Fields[recording.FieldSpeakerLabel].(string)
	original, _ := segment.Fields[recording.FieldOriginalSpeakerLabel].(string)
	return recording.SegmentSpeaker{
		Current: current, Original: original, StartMS: recordInteger(segment.Fields[recording.FieldStartMS]), EndMS: recordInteger(segment.Fields[recording.FieldEndMS]),
	}, nil
}

func (binding transcriptSpeakerBinding) RequireRecordingSpeaker(ctx context.Context, speaker string) error {
	found, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryExists, ObjectKey: recording.TranscriptSegmentObject,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: binding.recordingID},
			{Field: recording.FieldSpeakerLabel, Operator: "eq", Value: speaker},
			{Field: recording.FieldSuperseded, Operator: "eq", Value: false},
		},
	})
	if err == nil && !found.Exists {
		return recording.ErrSegmentSpeakerInvalid
	}
	return err
}

func (binding transcriptSpeakerBinding) WriteSegmentSpeaker(ctx context.Context, segmentID, speaker string) error {
	parent, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.ObjectKey, RecordID: binding.recordingID,
		Fields:     map[string]any{recording.FieldSpeakersChanged: runtimeInstant(time.Now().UnixMilli())},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded), ErrorCode: recording.CodeTranscriptEditPending}},
	})
	if err != nil {
		return err
	}
	if !parent.Applied {
		return recording.ErrTranscriptEditPending
	}
	var label any
	if speaker != "" {
		label = speaker
	}
	_, err = binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: segmentID,
		Fields: map[string]any{recording.FieldSpeakerLabel: label},
	})
	return err
}

func (binding transcriptSpeakerBinding) InvalidateSpeakerEvidence(ctx context.Context, change recording.SpeakerEvidenceChange) error {
	labels := change.Labels()
	if len(labels) == 0 {
		return nil
	}
	values := make([]any, len(labels))
	for i, label := range labels {
		values[i] = label
	}
	scope := []runtimeext.Filter{
		{Field: recording.FieldRecording, Operator: "eq", Value: binding.recordingID},
		{Field: recording.FieldSpeakerLabel, Operator: "in", Values: values},
	}
	assignments, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Filters: scope, Limit: len(labels),
		Projection: []string{recording.FieldRevision, recording.FieldContact},
	})
	if err != nil {
		return err
	}
	for _, assignment := range assignments.Records {
		if err := binding.invalidateEnrollment(ctx, assignment, change); err != nil {
			return err
		}
	}
	return binding.invalidateMatches(ctx, scope, len(labels))
}

func (binding transcriptSpeakerBinding) invalidateEnrollment(ctx context.Context, assignment runtimeext.Record, change recording.SpeakerEvidenceChange) error {
	contactID, _ := assignment.Fields[recording.FieldContact].(string)
	if contactID == "" {
		return nil
	}
	contact, err := getAnalysisRecord(ctx, binding.exec, recording.ContactObject, contactID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return err
	}
	consent := consentFromRecord(contact)
	if !consent.active || consent.authorized == "" {
		return nil
	}
	revision := recordInteger(assignment.Fields[recording.FieldRevision])
	found, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryExists, ObjectKey: recording.VoiceEnrollmentObject,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: binding.recordingID},
			{Field: recording.FieldAssignment, Operator: "eq", Value: assignment.ID},
			{Field: recording.FieldAssignmentRevision, Operator: "eq", Value: revision},
			{Field: recording.FieldConsentEpoch, Operator: "eq", Value: consent.epoch},
			{Operator: "or", Children: []runtimeext.Filter{
				{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Queued)},
				{Operator: "and", Children: []runtimeext.Filter{
					{Field: recording.FieldStatus, Operator: "eq", Value: recording.VoiceRegistered},
					{Field: recording.FieldStartMS, Operator: "lt", Value: change.EndMS},
					{Field: recording.FieldEndMS, Operator: "gt", Value: change.StartMS},
				}},
			}},
		},
	})
	if err != nil || !found.Exists {
		return err
	}
	// Keep the original sample as historical evidence. A new revision makes
	// that sample ineligible and lets the existing enrollment flow select again.
	updated, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.SpeakerAssignmentObject, RecordID: assignment.ID,
		Fields:     map[string]any{recording.FieldRevision: revision + 1},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldRevision, Operator: "eq", Value: revision, ErrorCode: recording.CodeSegmentSpeakerConflict}},
	})
	if err == nil && !updated.Applied {
		return recording.ErrSegmentSpeakerConflict
	}
	return err
}

func (binding transcriptSpeakerBinding) invalidateMatches(ctx context.Context, scope []runtimeext.Filter, limit int) error {
	matches, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceMatchObject, Limit: limit, Projection: []string{recording.FieldStatus},
		Filters: append(scope, runtimeext.Filter{Field: recording.FieldStatus, Operator: "in",
			Values: []any{string(recording.Queued), recording.VoiceReference, recording.VoiceReview, recording.VoiceCandidate}}),
	})
	if err != nil {
		return err
	}
	for _, match := range matches.Records {
		if _, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationUpdate, ObjectKey: recording.VoiceMatchObject, RecordID: match.ID,
			Fields: map[string]any{recording.FieldStatus: recording.VoiceUnknown, recording.FieldFailure: recording.CodeSpeakerEvidenceChanged},
		}); err != nil {
			return err
		}
	}
	return nil
}
