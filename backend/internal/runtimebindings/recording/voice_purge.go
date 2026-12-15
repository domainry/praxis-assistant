package recording

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func PurgeVoiceprintHandler() (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.PurgeRevokedVoiceprints, ObjectKey: recording.ContactObject, Label: "清除已撤权的声纹向量",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskMedium,
		AuditEvent: recording.VoicePurgeRequestedAudit, HandlerRevision: recording.VoicePurgeRequestRevision,
		InputType: runtimeext.TypeIdentity[recording.PurgeVoiceprintInput](), OutputType: runtimeext.TypeIdentity[recording.PurgeVoiceprintResult](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.PurgeVoiceprintInput](),
		OutputFields:     runtimeext.GeneratedActionOutputFields(voicePurgeOutputFields()...),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		},
	}, func(exec runtimeext.ActionExecution) (voiceConsentBinding, error) {
		return voiceConsentBinding{exec: exec}, nil
	}, func(ctx context.Context, caps voiceConsentBinding, input recording.PurgeVoiceprintInput) (recording.PurgeVoiceprintResult, error) {
		caps.contactID = input.ContactID
		result, err := usecase.PurgeRevokedVoiceprints(ctx, caps, input)
		switch {
		case errors.Is(err, recording.ErrVoicePurgeConfirm):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.VoicePurgeConfirm, Message: err.Error()}
		case errors.Is(err, recording.ErrVoiceConsentChanged):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.VoiceConsentInvalid, Message: err.Error()}
		case errors.Is(err, recording.ErrContactDeleting):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeContactDeleting, Message: err.Error()}
		}
		return result, err
	})
}

func VoiceprintPurgeJobHandler() (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.ProcessVoiceprintPurge, ObjectKey: recording.ContactObject, Label: "后台清除声纹向量",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskMedium,
		PermissionGrantMode: runtimeext.PermissionGrantInternal, AuditEvent: recording.VoicePurgeAudit, HandlerRevision: recording.VoicePurgeJobRevision,
		InputType: runtimeext.TypeIdentity[recording.VoicePurgeJob](), OutputType: runtimeext.TypeIdentity[recording.PurgeVoiceprintResult](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.VoicePurgeJob](),
		OutputFields:     runtimeext.GeneratedActionOutputFields(voicePurgeOutputFields()...),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.VoiceEmbeddingObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		},
	}, func(exec runtimeext.ActionExecution) (voiceConsentBinding, error) {
		return voiceConsentBinding{exec: exec, contactID: exec.Identity().RecordID}, nil
	}, func(ctx context.Context, caps voiceConsentBinding, job recording.VoicePurgeJob) (recording.PurgeVoiceprintResult, error) {
		result, err := usecase.ProcessVoiceprintPurge(ctx, caps, job)
		logCleanupFailure(ctx, caps.exec, "revoked_vectors", "暂时无法清理已撤权的声纹向量。", err,
			zap.Int64("consent_epoch", job.Cutoff))
		return result, err
	})
}

func voicePurgeOutputFields() []runtimeext.GeneratedActionOutputField {
	return []runtimeext.GeneratedActionOutputField{
		{Key: recording.FieldStatus, Type: "text", Required: true},
		{Key: recording.FieldDeletedVectors, Type: "integer", Required: true},
	}
}

func (b voiceConsentBinding) CurrentPurge(ctx context.Context) (recording.VoicePurgeState, error) {
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, b.contactID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.VoicePurgeState{}, err
	}
	status, _ := contact.Fields[recording.FieldVoicePurgeStatus].(string)
	return recording.VoicePurgeState{
		ConsentEpoch:    recordInteger(contact.Fields[recording.FieldVoiceConsentEpoch]),
		RequestedEpoch:  recordInteger(contact.Fields[recording.FieldVoicePurgeEpoch]),
		Status:          status,
		DeletedVectors:  recordInteger(contact.Fields[recording.FieldVoicePurgeCount]),
		CanRetry:        recording.CanRetryVoicePurge(status, contact.UpdatedAt, time.Now()),
		ContactDeleting: contact.Fields[recording.FieldStatus] == string(recording.Deleting),
	}, nil
}

func (b voiceConsentBinding) QueueVoiceprintPurge(ctx context.Context, cutoff, deleted int64) error {
	return b.SaveVoiceprintPurgeBatch(ctx, recording.VoicePurgeJob{Cutoff: cutoff},
		recording.PurgeVoiceprintResult{Status: string(recording.Queued), DeletedVectors: deleted})
}

func (b voiceConsentBinding) SaveVoiceprintPurgeBatch(ctx context.Context, job recording.VoicePurgeJob, result recording.PurgeVoiceprintResult) error {
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ContactObject, RecordID: b.contactID,
		Fields: map[string]any{
			recording.FieldVoicePurgeEpoch: job.Cutoff, recording.FieldVoicePurgeStatus: result.Status,
			recording.FieldVoicePurgeCount: result.DeletedVectors,
		},
	}); err != nil || result.Status != string(recording.Queued) {
		return err
	}
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	// Continuations and confirmed retries need distinct timer receipts at the same cutoff.
	return queueCleanup(ctx, b.exec, runtimeext.BusinessJobRequest{
		JobKey:    b.contactID + ".voice-purge." + strconv.FormatInt(job.Cutoff, 10) + "." + b.exec.Identity().ExecutionID,
		ObjectKey: recording.ContactObject, RecordID: b.contactID,
		ActionKey: recording.ProcessVoiceprintPurge, Payload: payload,
	})
}

func (b voiceConsentBinding) DeleteRevokedVoiceprintBatch(ctx context.Context, job recording.VoicePurgeJob) (int64, string, error) {
	query := deletionQuery(recording.VoiceEnrollmentObject, recording.FieldContact, b.contactID)
	query.Cursor = job.Cursor
	query.Filters = append(query.Filters, runtimeext.Filter{Field: recording.FieldConsentEpoch, Operator: "lt", Value: job.Cutoff})
	query.Projection = []string{recording.FieldContact}
	enrollments, err := b.exec.QueryRecords(ctx, query)
	if err != nil {
		return 0, "", err
	}
	if enrollments.NextCursor != "" && enrollments.NextCursor == job.Cursor {
		return 0, "", invalidAnalysis()
	}
	if len(enrollments.Records) == 0 {
		return 0, enrollments.NextCursor, nil
	}
	ids := make([]any, 0, len(enrollments.Records))
	for _, item := range enrollments.Records {
		ids = append(ids, item.ID)
	}
	lookup := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceEmbeddingObject, Limit: len(ids),
		Filters:    []runtimeext.Filter{{Field: recording.FieldEnrollment, Operator: "in", Values: ids}},
		Sorts:      []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldEnrollment},
	}
	var deleted int64
	err = eachVoicePage(ctx, b.exec, lookup, func(vectors []runtimeext.Record) error {
		for _, vector := range vectors {
			if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
				Operation: runtimeext.MutationDelete, ObjectKey: recording.VoiceEmbeddingObject, RecordID: vector.ID,
			}); err != nil {
				return err
			}
			deleted++
		}
		return nil
	})
	if err != nil {
		return 0, "", err
	}
	return deleted, enrollments.NextCursor, nil
}
