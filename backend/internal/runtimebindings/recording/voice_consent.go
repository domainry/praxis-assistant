package recording

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

type voiceConsent struct {
	contact    string
	epoch      int64
	authorized string
	active     bool
}

func consentFromRecord(contact runtimeext.Record) voiceConsent {
	at, _ := contact.Fields[recording.FieldVoiceAuthorizedAt].(string)
	instant, err := time.Parse(time.RFC3339Nano, at)
	if err != nil || instant.UnixMilli() <= 0 {
		at = ""
	}
	return voiceConsent{
		contact: contact.ID, epoch: recordInteger(contact.Fields[recording.FieldVoiceConsentEpoch]), authorized: at,
		active: contact.Fields[recording.FieldStatus] == recording.ContactActive,
	}
}

func voiceConsentFields(epoch int64, at string) map[string]any {
	fields := map[string]any{
		recording.FieldVoiceConsentEpoch: epoch, recording.FieldVoiceAuthorizedAt: nil, recording.FieldVoiceConsentSource: nil,
	}
	if at != "" {
		fields[recording.FieldVoiceAuthorizedAt] = at
		fields[recording.FieldVoiceConsentSource] = recording.VoiceConsentFromLabel
	}
	return fields
}

func (b *speakerBinding) ScheduleVoiceprint(ctx context.Context, assignment recording.SpeakerAssignment, confirmationID string, grant bool) error {
	consent, err := b.resolveVoiceConsent(ctx, assignment.ContactID, grant)
	if err != nil || consent.authorized == "" {
		return err
	}
	current, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceEnrollmentObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldAssignment, Operator: "eq", Value: assignment.ID},
			{Field: recording.FieldAssignmentRevision, Operator: "eq", Value: assignment.Revision},
			{Field: recording.FieldConsentEpoch, Operator: "eq", Value: consent.epoch},
		},
	})
	if err != nil {
		return err
	}
	if len(current.Records) == 1 {
		row := current.Records[0]
		switch row.Fields[recording.FieldStatus] {
		case string(recording.Failed), recording.VoiceRejected:
		case string(recording.Queued):
			valid, err := b.queuedConfirmationValid(ctx, row, confirmationID, assignment.Label)
			if err != nil || valid {
				return err
			}
		default:
			return nil
		}
	}
	parent := b.recordingID
	segment := b.confirmation
	job := recording.VoiceprintJob{
		ConfirmationSegmentID: confirmationID, ConfirmationStartMS: segment.StartMS, ConfirmationEndMS: segment.EndMS,
	}
	if !job.Confirms(segment, assignment.Label) {
		return recording.ErrSpeakerLabelChanged
	}
	if err := b.stageParent(ctx); err != nil {
		return err
	}
	ranges, err := activeOccasionRanges(ctx, b.exec, parent)
	if err != nil {
		return err
	}

	attempt := int64(1)
	mutation := runtimeext.RecordMutation{Operation: runtimeext.MutationCreate, ObjectKey: recording.VoiceEnrollmentObject}
	if len(current.Records) == 1 {
		row := current.Records[0]
		attempt = recordInteger(row.Fields[recording.FieldAttempts]) + 1
		mutation.Operation, mutation.RecordID = runtimeext.MutationUpdate, row.ID
		mutation.Fields = map[string]any{recording.FieldAttempts: attempt, recording.FieldStatus: string(recording.Queued), recording.FieldFailure: nil}
	} else {
		mutation.Fields = map[string]any{
			recording.FieldRecording: parent, recording.FieldContact: assignment.ContactID, recording.FieldAssignment: assignment.ID,
			recording.FieldAssignmentRevision: assignment.Revision, recording.FieldConsentEpoch: consent.epoch,
			recording.FieldAuthorizedAt: consent.authorized, recording.FieldAttempts: attempt,
		}
	}
	// Until registration succeeds the source is the user's confirmation, so an
	// unsuccessful attempt can return to the same point on the recording.
	mutation.Fields[recording.FieldSourceSegment] = segment.ID
	mutation.Fields[recording.FieldStartMS] = segment.StartMS
	mutation.Fields[recording.FieldOccasionRange] = nil
	mutation.Fields[recording.FieldConfirmationDefaultOccasion] = nil
	if rangeID := recording.OccasionRangeAt(ranges, segment.StartMS); rangeID != "" {
		mutation.Fields[recording.FieldOccasionRange] = rangeID
	} else if b.defaultOccasion != "" {
		mutation.Fields[recording.FieldConfirmationDefaultOccasion] = b.defaultOccasion
	}
	saved, err := b.exec.ApplyRecordMutation(ctx, mutation)
	if err != nil {
		return err
	}
	id := saved.Record.ID
	job.EnrollmentID, job.Attempt = id, attempt
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, err = runtimeext.RunBusinessJob(ctx, b.exec, runtimeext.BusinessJobRequest{
		JobKey: id + "." + strconv.FormatInt(attempt, 10), ObjectKey: recording.ObjectKey, RecordID: parent,
		ActionKey: recording.ProcessVoiceprint, Payload: payload, MaxAttempts: 5, RetryDelaySeconds: 4, RetryMaxDelaySeconds: 45,
	})
	return err
}

func (b *speakerBinding) queuedConfirmationValid(ctx context.Context, enrollment runtimeext.Record, confirmationID, label string) (bool, error) {
	previousID, _ := enrollment.Fields[recording.FieldSourceSegment].(string)
	if previousID == confirmationID {
		return true, nil
	}
	if !recording.ValidReference(previousID) {
		return false, nil
	}
	result, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryGetForUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: previousID,
	})
	if err != nil || len(result.Records) != 1 {
		return false, err
	}
	source := result.Records[0]
	return source.Fields[recording.FieldRecording] == b.recordingID && source.Fields[recording.FieldSuperseded] != true &&
		source.Fields[recording.FieldSpeakerLabel] == label, nil
}

func (b *speakerBinding) resolveVoiceConsent(ctx context.Context, id string, grant bool) (voiceConsent, error) {
	if b.newConsent.contact == id {
		return b.newConsent, nil
	}
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return voiceConsent{}, err
	}
	state := consentFromRecord(contact)
	if !state.active {
		if grant {
			return voiceConsent{}, recording.ErrInvalidSpeaker
		}
		return voiceConsent{}, nil
	}
	if !grant || state.authorized != "" {
		return state, nil
	}
	state.epoch++
	state.authorized = runtimeInstant(time.Now().UnixMilli())
	_, err = b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ContactObject, RecordID: id,
		Fields: voiceConsentFields(state.epoch, state.authorized),
	})
	return state, err
}

func RevokeVoiceConsentHandler() (runtimeext.BusinessHandler, error) {
	descriptor := runtimeext.HandlerDescriptor{
		ActionKey: recording.RevokeVoiceConsent, ObjectKey: recording.ContactObject, Label: "撤销声纹授权",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.VoiceConsentAudit, HandlerRevision: recording.VoiceprintRevision,
		InputType: runtimeext.TypeIdentity[recording.RevokeVoiceInput](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.RevokeVoiceInput](),
		OutputFields:  runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		},
	}
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (voiceConsentBinding, error) {
		return voiceConsentBinding{exec: exec}, nil
	}, func(ctx context.Context, caps voiceConsentBinding, input recording.RevokeVoiceInput) (recording.IdentifiedRecord, error) {
		caps.contactID = input.ContactID
		value, err := usecase.RevokeVoiceConsent(ctx, caps, input)
		if errors.Is(err, recording.ErrVoiceConsentChanged) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.VoiceConsentInvalid, Message: err.Error()}
		}
		return value, err
	})
}

type voiceConsentBinding struct {
	exec      runtimeext.ActionExecution
	contactID string
}

func (b voiceConsentBinding) CurrentConsent(ctx context.Context) (recording.VoiceConsentState, error) {
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, b.contactID, runtimeext.QueryGetForUpdate)
	state := consentFromRecord(contact)
	return recording.VoiceConsentState{ContactID: state.contact, Epoch: state.epoch, Authorized: state.authorized != "", Active: state.active}, err
}

func (b voiceConsentBinding) RevokeConsent(ctx context.Context, next int64) error {
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ContactObject, RecordID: b.contactID,
		Fields: voiceConsentFields(next, ""),
	})
	return err
}

func (b voiceConsentBinding) ArchiveContact(ctx context.Context, next int64) error {
	fields := voiceConsentFields(next, "")
	fields[recording.FieldStatus] = recording.ContactArchived
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ContactObject, RecordID: b.contactID,
		Fields: fields,
	})
	return err
}
