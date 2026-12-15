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

func ContactDeletionHandlers() ([]runtimeext.BusinessHandler, error) {
	outputs := runtimeext.GeneratedActionOutputFields(
		runtimeext.GeneratedActionOutputField{Key: recording.FieldContactID, Type: "text", Required: true},
		runtimeext.GeneratedActionOutputField{Key: recording.FieldStatus, Type: "text", Required: true},
	)
	begin, err := runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.DeleteContact, ObjectKey: recording.ContactObject, Label: "永久删除联系人",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskMedium,
		AuditEvent: recording.ContactDeletionAudit, HandlerRevision: recording.DeletionRevision,
		InputType: runtimeext.TypeIdentity[recording.ContactDeletionRequest](), OutputType: runtimeext.TypeIdentity[recording.ContactDeletionReceipt](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.ContactDeletionRequest](), OutputFields: outputs,
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.ContactDeletionObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.RequestContactDeletionCapabilities, error) {
		return contactDeletionBinding{deletionBinding{exec: exec}}, nil
	}, func(ctx context.Context, caps usecase.RequestContactDeletionCapabilities, input recording.ContactDeletionRequest) (recording.ContactDeletionReceipt, error) {
		result, err := usecase.RequestContactDeletion(ctx, caps, input)
		switch {
		case errors.Is(err, recording.ErrContactDeletionConfirm):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeContactDeletionConfirm, Message: err.Error()}
		case errors.Is(err, recording.ErrInvalidReference):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidInput, Message: "联系人编号无效。"}
		}
		return result, err
	})
	if err != nil {
		return nil, err
	}
	advance, err := runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.AdvanceContactDeletion, ObjectKey: recording.ContactDeletionObject, Label: "清理已请求删除的联系人",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskMedium, PermissionGrantMode: runtimeext.PermissionGrantInternal,
		AuditEvent: recording.AdvanceContactDeletionAudit, HandlerRevision: recording.DeletionAdvanceRevision,
		InputType: runtimeext.TypeIdentity[recording.DeletionJob](), OutputType: runtimeext.TypeIdentity[recording.ContactDeletionReceipt](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.DeletionJob](), OutputFields: outputs,
		FileCapabilities:   []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: contactDeletionWorkerCapabilities(),
	}, func(exec runtimeext.ActionExecution) (usecase.AdvanceContactDeletionCapabilities, error) {
		return contactDeletionBinding{deletionBinding{exec: exec}}, nil
	}, usecase.AdvanceContactDeletion)
	if err != nil {
		return nil, err
	}
	return []runtimeext.BusinessHandler{begin, advance}, nil
}

func contactDeletionWorkerCapabilities() []runtimeext.ActionObjectCapability {
	return []runtimeext.ActionObjectCapability{
		{ObjectKey: recording.ContactDeletionObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.MemoryEvidenceObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.PersonMemoryObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.VoiceEmbeddingObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
		{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityConditionalUpdate}},
		{ObjectKey: recording.ParticipantObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.RecordingSummaryObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityConditionalUpdate}},
		{ObjectKey: recording.ActionItemObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityConditionalUpdate}},
		{ObjectKey: recording.NoteCheckpointObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
	}
}

type contactDeletionBinding struct{ deletionBinding }

func (b contactDeletionBinding) BeginContactDeletion(ctx context.Context, id string, retrySequence int64) (recording.ContactDeletionReceipt, error) {
	existing, err := b.exec.QueryRecords(ctx, deletionQuery(recording.ContactDeletionObject, recording.FieldDeletionContact, id))
	if err != nil {
		return recording.ContactDeletionReceipt{}, err
	}
	if len(existing.Records) > 0 {
		row := existing.Records[0]
		state := contactDeletionState(row)
		if (retrySequence > 0 && retrySequence != state.Sequence) || !recording.CanRetryDeletion(state.Receipt().Status, row.UpdatedAt, time.Now()) {
			return state.Receipt(), nil
		}
		row, err := getAnalysisRecord(ctx, b.exec, recording.ContactDeletionObject, row.ID, runtimeext.QueryGetForUpdate)
		if err != nil {
			return recording.ContactDeletionReceipt{}, err
		}
		state = contactDeletionState(row)
		if (retrySequence == 0 || retrySequence == state.Sequence) && recording.CanRetryDeletion(state.Receipt().Status, row.UpdatedAt, time.Now()) {
			state.Sequence++
			return state.Receipt(), b.SaveContactDeletion(ctx, state)
		}
		return state.Receipt(), nil
	}
	if retrySequence != 0 {
		return recording.ContactDeletionReceipt{}, recording.ErrContactDeletionConfirm
	}
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.ContactDeletionReceipt{}, err
	}
	fields := voiceConsentFields(recordInteger(contact.Fields[recording.FieldVoiceConsentEpoch])+1, "")
	fields[recording.FieldStatus] = string(recording.Deleting)
	fields[recording.FieldVoicePurgeStatus] = recording.VoicePurgeIdle
	if err := b.update(ctx, recording.ContactObject, id, fields); err != nil {
		return recording.ContactDeletionReceipt{}, err
	}
	row, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.ContactDeletionObject,
		Fields: map[string]any{recording.FieldDeletionContact: id},
	})
	if err != nil {
		return recording.ContactDeletionReceipt{}, err
	}
	state := recording.ContactDeletionState{ID: row.Record.ID, ContactID: id, Sequence: 1}
	return state.Receipt(), b.queueContactDeletion(ctx, state)
}

func contactDeletionState(row runtimeext.Record) recording.ContactDeletionState {
	id, _ := row.Fields[recording.FieldDeletionContact].(string)
	return recording.ContactDeletionState{ID: row.ID, ContactID: id,
		Step: recordInteger(row.Fields[recording.FieldDeletionStep]), Sequence: recordInteger(row.Fields[recording.FieldDeletionSequence]),
		Complete: row.Fields[recording.FieldStatus] == recording.DeletionComplete,
	}
}

func (b contactDeletionBinding) LoadContactDeletion(ctx context.Context) (recording.ContactDeletionState, error) {
	row, err := getAnalysisRecord(ctx, b.exec, recording.ContactDeletionObject, b.exec.Identity().RecordID, runtimeext.QueryGetForUpdate)
	return contactDeletionState(row), err
}

func (b contactDeletionBinding) SaveContactDeletion(ctx context.Context, state recording.ContactDeletionState) error {
	if err := b.update(ctx, recording.ContactDeletionObject, state.ID, map[string]any{
		recording.FieldDeletionStep: state.Step, recording.FieldDeletionSequence: state.Sequence, recording.FieldStatus: state.Receipt().Status,
	}); err != nil || state.Complete {
		return err
	}
	return b.queueContactDeletion(ctx, state)
}

func (b contactDeletionBinding) queueContactDeletion(ctx context.Context, state recording.ContactDeletionState) error {
	payload, err := json.Marshal(recording.DeletionJob{Sequence: state.Sequence})
	if err != nil {
		return err
	}
	return queueCleanup(ctx, b.exec, runtimeext.BusinessJobRequest{
		JobKey: state.ID + "." + strconv.FormatInt(state.Sequence, 10), ObjectKey: recording.ContactDeletionObject,
		RecordID: state.ID, ActionKey: recording.AdvanceContactDeletion, Payload: payload,
	})
}

func (b contactDeletionBinding) CleanContactDeletion(ctx context.Context, state recording.ContactDeletionState) (remaining, complete bool, err error) {
	stage, message := "related_records", "暂时无法清理联系人关联数据。"
	defer func() {
		logCleanupFailure(ctx, b.exec, stage, message, err,
			zap.String("contact_id", state.ContactID), zap.Int64("step", state.Step), zap.Int64("sequence", state.Sequence))
	}()

	// Runtime validates incoming references against committed state. Each
	// dependent group must commit before its parent can be deleted.
	stages := []func(context.Context, string) (bool, error){
		b.deleteContactMemoryEvidence,
		b.deleteContactChildren(recording.PersonMemoryObject),
		func(ctx context.Context, id string) (bool, error) {
			return b.eraseEnrollmentReferences(ctx, recording.FieldContact, id, "")
		},
		b.deleteContactChildren(recording.VoiceEnrollmentObject),
		b.clearContactReference(recording.VoiceMatchObject, recording.FieldContact),
		b.clearContactReference(recording.SpeakerAssignmentObject, recording.FieldContact),
		b.deleteContactChildren(recording.ParticipantObject),
		b.clearContactReference(recording.RecordingSummaryObject, recording.FieldSourceContact),
		b.clearContactReference(recording.ActionItemObject, recording.FieldSourceContact),
		b.clearContactReference(recording.ActionItemObject, recording.FieldAssignee),
		b.deleteContactNoteCheckpoints,
	}
	if state.Step >= 0 && state.Step < int64(len(stages)) {
		more, err := stages[state.Step](ctx, state.ContactID)
		return more, false, err
	}
	if state.Step != int64(len(stages)) || !recording.ValidReference(state.ContactID) {
		stage, message = "receipt", "联系人清理任务的状态无效。"
		return false, false, invalidAnalysis()
	}
	stage, message = "contact_record", "暂时无法清理联系人记录。"
	if err := b.remove(ctx, recording.ContactObject, state.ContactID); err != nil {
		return false, false, err
	}
	return false, true, nil
}

func (b contactDeletionBinding) deleteContactNoteCheckpoints(ctx context.Context, id string) (bool, error) {
	rows, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.NoteCheckpointObject, Limit: deletionBatchSize,
		Filters:    []runtimeext.Filter{{Field: recording.FieldNoteCheckpointContacts, Operator: "contains", Value: "|" + id + "|"}},
		Projection: []string{recording.FieldRecording},
	})
	if err != nil {
		return false, err
	}
	for _, row := range rows.Records {
		if err := b.remove(ctx, recording.NoteCheckpointObject, row.ID); err != nil {
			return false, err
		}
	}
	return rows.NextCursor != "", nil
}

func (b contactDeletionBinding) deleteContactMemoryEvidence(ctx context.Context, id string) (bool, error) {
	query := deletionQuery(recording.PersonMemoryObject, recording.FieldContact, id)
	for {
		page, err := b.exec.QueryRecords(ctx, query)
		if err != nil || len(page.Records) == 0 {
			return false, err
		}
		ids := make([]any, 0, len(page.Records))
		for _, row := range page.Records {
			ids = append(ids, row.ID)
		}
		evidence := deletionQuery(recording.MemoryEvidenceObject, recording.FieldMemory, "")
		evidence.Filters = []runtimeext.Filter{{Field: recording.FieldMemory, Operator: "in", Values: ids}}
		rows, err := b.exec.QueryRecords(ctx, evidence)
		if err != nil {
			return false, err
		}
		for _, row := range rows.Records {
			if err := b.remove(ctx, recording.MemoryEvidenceObject, row.ID); err != nil {
				return false, err
			}
		}
		if page.NextCursor == "" || len(rows.Records) != 0 {
			return page.NextCursor != "" || rows.NextCursor != "", nil
		}
		if page.NextCursor == query.Cursor {
			return false, invalidAnalysis()
		}
		query.Cursor = page.NextCursor
	}
}

func (b contactDeletionBinding) deleteContactChildren(object string) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, id string) (bool, error) {
		rows, err := b.exec.QueryRecords(ctx, deletionQuery(object, recording.FieldContact, id))
		if err != nil {
			return false, err
		}
		for _, row := range rows.Records {
			if err := b.remove(ctx, object, row.ID); err != nil {
				return false, err
			}
		}
		return rows.NextCursor != "", nil
	}
}

func (b contactDeletionBinding) clearContactReference(object, field string) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, id string) (bool, error) {
		rows, err := b.exec.QueryRecords(ctx, deletionQuery(object, field, id))
		if err != nil {
			return false, err
		}
		more := rows.NextCursor != ""
		for _, row := range rows.Records {
			fields := map[string]any{field: nil}
			predicates := []runtimeext.Predicate{{Field: field, Operator: "eq", Value: id}}
			if object == recording.VoiceMatchObject {
				fields = clearedVoiceMatchFields()
			} else {
				revision := recordInteger(row.Fields[recording.FieldRevision])
				fields[recording.FieldRevision] = revision + 1
				predicates = append(predicates, runtimeext.Predicate{Field: recording.FieldRevision, Operator: "eq", Value: revision})
			}
			if object == recording.SpeakerAssignmentObject {
				fields[recording.FieldConfirmedMatch] = nil
			}
			result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
				Operation: runtimeext.MutationConditionalUpdate, ObjectKey: object, RecordID: row.ID, Fields: fields, Predicates: predicates,
			})
			if err != nil {
				return false, err
			}
			more = more || !result.Applied
		}
		return more, nil
	}
}
