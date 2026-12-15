package recording

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/domainry/domainry-foundation/apperror"
	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

type EraseRecordingAudio func(context.Context, string, string, string) error

const deletionBatchSize = 80

func DeletionHandlers(erase EraseRecordingAudio) ([]runtimeext.BusinessHandler, error) {
	begin, err := runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.DeleteRecording, ObjectKey: recording.ObjectKey, Label: "永久删除录音",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskMedium,
		AuditEvent: recording.DeleteRecordingAudit, HandlerRevision: recording.DeletionRevision,
		InputType: runtimeext.TypeIdentity[recording.DeleteRequest](), OutputType: runtimeext.TypeIdentity[recording.DeletionReceipt](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.DeleteRequest](),
		OutputFields:  runtimeext.GeneratedActionOutputFields(deletionOutputFields()...), FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
			{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.RequestDeletionCapabilities, error) {
		return deletionBinding{exec: exec}, nil
	}, func(ctx context.Context, caps usecase.RequestDeletionCapabilities, input recording.DeleteRequest) (recording.DeletionReceipt, error) {
		result, err := usecase.RequestDeletion(ctx, caps, input)
		if errors.Is(err, recording.ErrDeleteConfirm) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeDeleteConfirm, Message: err.Error()}
		}
		return result, err
	})
	if err != nil {
		return nil, err
	}
	advance, err := runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.AdvanceRecordingDeletion, ObjectKey: recording.RecordingDeletionObject, Label: "清理已请求删除的录音",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskMedium, PermissionGrantMode: runtimeext.PermissionGrantInternal,
		AuditEvent: recording.AdvanceDeletionAudit, HandlerRevision: recording.RecordingDeletionAdvanceRevision,
		InputType: runtimeext.TypeIdentity[recording.DeletionJob](), OutputType: runtimeext.TypeIdentity[recording.DeletionReceipt](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.DeletionJob](),
		OutputFields:  runtimeext.GeneratedActionOutputFields(deletionOutputFields()...), FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: deletionWorkerCapabilities(),
	}, func(exec runtimeext.ActionExecution) (usecase.AdvanceDeletionCapabilities, error) {
		return deletionBinding{exec: exec, erase: erase}, nil
	}, usecase.AdvanceDeletion)
	if err != nil {
		return nil, err
	}
	return []runtimeext.BusinessHandler{begin, advance}, nil
}

func deletionOutputFields() []runtimeext.GeneratedActionOutputField {
	return []runtimeext.GeneratedActionOutputField{
		runtimeext.GeneratedActionOutputField{Key: recording.RecordingID, Type: "text", Required: true},
		runtimeext.GeneratedActionOutputField{Key: recording.FieldStatus, Type: "text", Required: true},
	}
}

func deletionWorkerCapabilities() []runtimeext.ActionObjectCapability {
	caps := []runtimeext.ActionObjectCapability{
		{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.PersonMemoryObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
		{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate, runtimeext.ObjectCapabilityDelete}},
		{ObjectKey: recording.VoiceEmbeddingObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
	}
	for _, object := range []string{
		recording.JobObject, recording.RecordingSummaryObject, recording.ActionItemObject, recording.TranscriptSegmentOrigin,
		recording.MemoryEvidenceObject,
		recording.OccasionRangeObject, recording.TranscriptSegmentObject, recording.TranscriptObject, recording.NoteCheckpointObject,
	} {
		caps = append(caps, runtimeext.ActionObjectCapability{ObjectKey: object, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}})
	}
	return caps
}

type deletionBinding struct {
	exec  runtimeext.ActionExecution
	erase EraseRecordingAudio
}

// A durable timer can be delivered after its recording is gone. A deletion
// receipt turns only that missing target into a successful no-op.
func recordingForJob(ctx context.Context, exec runtimeext.ActionExecution, operation runtimeext.QueryOperation) (runtimeext.Record, error) {
	id := exec.Identity().RecordID
	item, err := getAnalysisRecord(ctx, exec, recording.ObjectKey, id, operation)
	if err == nil {
		return item, nil
	}
	receipts, lookupErr := exec.QueryRecords(ctx, deletionQuery(recording.RecordingDeletionObject, recording.FieldDeletionRecording, id))
	if lookupErr == nil && len(receipts.Records) == 1 {
		return runtimeext.Record{}, nil
	}
	return runtimeext.Record{}, err
}

func (b deletionBinding) RequestDeletion(ctx context.Context, id string, retrySequence int64) (recording.DeletionReceipt, error) {
	if !recording.ValidReference(id) || id == "" || b.exec.Principal().UserID == "" {
		return recording.DeletionReceipt{}, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidInput, Message: "录音编号无效。"}
	}
	existing, err := b.exec.QueryRecords(ctx, deletionQuery(recording.RecordingDeletionObject, recording.FieldDeletionRecording, id))
	if err != nil {
		return recording.DeletionReceipt{}, err
	}
	if len(existing.Records) > 0 {
		row := existing.Records[0]
		state := projectDeletionState(row)
		receipt := state.Receipt(state.Complete)
		if (retrySequence > 0 && retrySequence != state.Sequence) || !recording.CanRetryDeletion(receipt.Status, row.UpdatedAt, time.Now()) {
			return receipt, nil
		}
		row, err := getAnalysisRecord(ctx, b.exec, recording.RecordingDeletionObject, row.ID, runtimeext.QueryGetForUpdate)
		if err != nil {
			return recording.DeletionReceipt{}, err
		}
		state = projectDeletionState(row)
		receipt = state.Receipt(state.Complete)
		if (retrySequence == 0 || retrySequence == state.Sequence) && recording.CanRetryDeletion(receipt.Status, row.UpdatedAt, time.Now()) {
			state.Sequence++
			err = b.SaveDeletionProgress(ctx, state, false)
		}
		return receipt, err
	}
	if retrySequence != 0 {
		return recording.DeletionReceipt{}, recording.ErrDeleteConfirm
	}
	item, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.DeletionReceipt{}, err
	}
	assetID, _ := item.Fields[recording.FieldAudio].(string)
	asset, err := getAnalysisRecord(ctx, b.exec, recording.AudioObject, assetID, runtimeext.QueryGet)
	if err != nil {
		return recording.DeletionReceipt{}, err
	}
	key, _ := asset.Fields[recording.FieldStorage].(string)
	if !recording.SHA256(key) {
		return recording.DeletionReceipt{}, invalidAnalysis()
	}
	if err := b.update(ctx, recording.ObjectKey, id, map[string]any{recording.FieldStatus: string(recording.Deleting)}); err != nil {
		return recording.DeletionReceipt{}, err
	}
	row, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.RecordingDeletionObject,
		Fields: map[string]any{
			recording.FieldDeletionRecording: id, recording.FieldDeletionAsset: assetID,
			recording.FieldAudioOwner: b.exec.Principal().UserID, recording.FieldStorage: key,
			recording.FieldDeletionStep: 0, recording.FieldDeletionSequence: 1, recording.FieldStatus: string(recording.Deleting),
		},
	})
	if err != nil {
		return recording.DeletionReceipt{}, err
	}
	state := recording.DeletionState{ID: row.Record.ID, RecordingID: id, Sequence: 1}
	return state.Receipt(false), b.queue(ctx, state)
}

func projectDeletionState(row runtimeext.Record) recording.DeletionState {
	id, _ := row.Fields[recording.FieldDeletionRecording].(string)
	asset, _ := row.Fields[recording.FieldDeletionAsset].(string)
	owner, _ := row.Fields[recording.FieldAudioOwner].(string)
	key, _ := row.Fields[recording.FieldStorage].(string)
	return recording.DeletionState{
		ID: row.ID, RecordingID: id, AudioAssetID: asset, Owner: owner, StorageKey: key,
		Step: recordInteger(row.Fields[recording.FieldDeletionStep]), Sequence: recordInteger(row.Fields[recording.FieldDeletionSequence]),
		Complete: row.Fields[recording.FieldStatus] == recording.DeletionComplete,
	}
}

func (b deletionBinding) LoadDeletion(ctx context.Context) (recording.DeletionState, error) {
	row, err := getAnalysisRecord(ctx, b.exec, recording.RecordingDeletionObject, b.exec.Identity().RecordID, runtimeext.QueryGetForUpdate)
	return projectDeletionState(row), err
}

func (b deletionBinding) SaveDeletionProgress(ctx context.Context, state recording.DeletionState, done bool) error {
	fields := map[string]any{
		recording.FieldDeletionStep: state.Step, recording.FieldDeletionSequence: state.Sequence,
	}
	if done {
		fields[recording.FieldStatus] = recording.DeletionComplete
		fields[recording.FieldStorage] = nil
		fields[recording.FieldDeletionAsset] = nil
		fields[recording.FieldAudioOwner] = nil
	}
	if err := b.update(ctx, recording.RecordingDeletionObject, state.ID, fields); err != nil || done {
		return err
	}
	return b.queue(ctx, state)
}

func (b deletionBinding) queue(ctx context.Context, state recording.DeletionState) error {
	payload, err := json.Marshal(recording.DeletionJob{Sequence: state.Sequence})
	if err != nil {
		return err
	}
	return queueCleanup(ctx, b.exec, runtimeext.BusinessJobRequest{
		JobKey:    state.ID + "." + strconv.FormatInt(state.Sequence, 10),
		ObjectKey: recording.RecordingDeletionObject, RecordID: state.ID, ActionKey: recording.AdvanceRecordingDeletion,
		Payload: payload,
	})
}

func queueCleanup(ctx context.Context, exec runtimeext.ActionExecution, request runtimeext.BusinessJobRequest) error {
	// One redelivery covers failures before the action is claimed. The pinned
	// Runtime cannot reclaim a failed action on this timer. Further deliveries
	// would hold up fresh work, including the owner's resumed cleanup.
	request.MaxAttempts = 2
	request.RetryDelaySeconds = 10
	request.RetryMaxDelaySeconds = 10
	_, err := runtimeext.RunBusinessJob(ctx, exec, request)
	return err
}

type recordingDeletionStage func(context.Context, recording.DeletionState) (changed, remaining bool, err error)

func (b deletionBinding) CleanDeletionStep(ctx context.Context, state recording.DeletionState) (nextStep int64, complete bool, err error) {
	stage, message := "related_records", "暂时无法清理录音关联数据。"
	defer func() {
		logCleanupFailure(ctx, b.exec, stage, message, err,
			zap.String("recording_id", state.RecordingID), zap.Int64("step", state.Step), zap.Int64("sequence", state.Sequence))
	}()

	// Stages that change records commit before the next stage. Runtime validates
	// references against the committed snapshot.
	stages := []recordingDeletionStage{
		b.deleteRecordingChildren(recording.JobObject),
		b.deleteRecordingChildren(recording.RecordingSummaryObject),
		b.deleteRecordingChildren(recording.ActionItemObject),
		b.deleteRecordingChildren(recording.TranscriptSegmentOrigin),
		b.eraseMemoryEvidence,
		b.eraseEnrollmentDependents,
		b.deleteRecordingChildren(recording.VoiceEnrollmentObject),
		b.deleteRecordingChildren(recording.SpeakerAssignmentObject),
		b.deleteRecordingChildren(recording.VoiceMatchObject),
		b.deleteRecordingChildren(recording.OccasionRangeObject),
		b.deleteRecordingChildren(recording.TranscriptSegmentObject),
		b.deleteRecordingChildren(recording.TranscriptObject),
		b.deleteRecordingChildren(recording.NoteCheckpointObject),
		func(ctx context.Context, state recording.DeletionState) (bool, bool, error) {
			return true, false, b.remove(ctx, recording.ObjectKey, state.RecordingID)
		},
		func(ctx context.Context, state recording.DeletionState) (bool, bool, error) {
			return true, false, b.remove(ctx, recording.AudioObject, state.AudioAssetID)
		},
	}
	for state.Step >= 0 && state.Step < int64(len(stages)) {
		changed, more, err := stages[state.Step](ctx, state)
		if err != nil || more {
			return state.Step, false, err
		}
		state.Step++
		if changed {
			return state.Step, false, nil
		}
	}
	if state.Step != int64(len(stages)) || b.erase == nil || !recording.SHA256(state.StorageKey) || state.Owner == "" {
		stage, message = "receipt", "录音清理任务的状态无效。"
		return state.Step, false, invalidAnalysis()
	}
	stage, message = "audio_file", "暂时无法清理录音文件。"
	if err := b.erase(ctx, b.exec.Tenant().ID, state.Owner, state.StorageKey); err != nil {
		return state.Step, false, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorUnavailable, Code: recording.CodeAudioStorage, Message: message}
	}
	return state.Step + 1, true, nil
}

func logCleanupFailure(ctx context.Context, exec runtimeext.ActionExecution, stage, message string, err error, evidence ...zap.Field) {
	if err == nil {
		return
	}
	identity := exec.Identity()
	fields := []zap.Field{
		zap.String("action_key", identity.ActionKey),
		zap.String("action_execution_id", identity.ExecutionID),
		zap.String("cleanup_record_id", identity.RecordID),
		zap.String("stage", stage),
		zap.String("error_code", apperror.CodeOf(err)),
		zap.String("error_message", message),
	}
	logging.FromContext(ctx).Warn("recorder_cleanup_failed", append(fields, evidence...)...)
}

func (b deletionBinding) deleteRecordingChildren(object string) recordingDeletionStage {
	return func(ctx context.Context, state recording.DeletionState) (bool, bool, error) {
		rows, err := b.exec.QueryRecords(ctx, deletionQuery(object, recording.FieldRecording, state.RecordingID))
		if err != nil {
			return false, false, err
		}
		for _, row := range rows.Records {
			if err := b.remove(ctx, object, row.ID); err != nil {
				return false, false, err
			}
		}
		return len(rows.Records) > 0, rows.NextCursor != "", nil
	}
}

func (b deletionBinding) eraseMemoryEvidence(ctx context.Context, state recording.DeletionState) (bool, bool, error) {
	rows, err := b.exec.QueryRecords(ctx, deletionQuery(recording.MemoryEvidenceObject, recording.FieldRecording, state.RecordingID))
	if err != nil {
		return false, false, err
	}
	for _, row := range rows.Records {
		memoryID, _ := row.Fields[recording.FieldMemory].(string)
		memory, err := getAnalysisRecord(ctx, b.exec, recording.PersonMemoryObject, memoryID, runtimeext.QueryGetForUpdate)
		if err != nil {
			return false, false, err
		}
		if err := b.update(ctx, recording.PersonMemoryObject, memoryID, map[string]any{
			recording.FieldStatus: recording.MemoryRemoved, recording.FieldMemoryContent: nil, recording.FieldRevision: recordInteger(memory.Fields[recording.FieldRevision]) + 1,
		}); err != nil {
			return false, false, err
		}
		if err := b.remove(ctx, recording.MemoryEvidenceObject, row.ID); err != nil {
			return false, false, err
		}
	}
	return len(rows.Records) > 0, rows.NextCursor != "", nil
}

func (b deletionBinding) eraseEnrollmentDependents(ctx context.Context, state recording.DeletionState) (bool, bool, error) {
	changed, err := b.eraseEnrollmentReferences(ctx, recording.FieldRecording, state.RecordingID, state.Owner)
	return changed, changed, err
}

// Detach only current, authorized registrations. Outdated speaker labels must
// never become valid again after the assignment that invalidated them is gone.
func (b deletionBinding) retainVoiceprint(ctx context.Context, enrollment runtimeext.Record, owner string) (bool, error) {
	if owner == "" {
		return false, invalidAnalysis()
	}
	assignmentID, _ := enrollment.Fields[recording.FieldAssignment].(string)
	assignment, err := getAnalysisRecord(ctx, b.exec, recording.SpeakerAssignmentObject, assignmentID, runtimeext.QueryGetForUpdate)
	if err != nil || enrollmentSpeaker(enrollment, assignment) == "" {
		return false, err
	}
	contactID, _ := enrollment.Fields[recording.FieldContact].(string)
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, contactID, runtimeext.QueryGetForUpdate)
	if err != nil || !enrollmentConsentValid(enrollment, contact) {
		return false, err
	}
	// Keep the enrollment ID: it is part of the encrypted vector's key scope.
	err = b.update(ctx, recording.VoiceEnrollmentObject, enrollment.ID, map[string]any{
		recording.FieldRetainedOwner: owner, recording.FieldRecording: nil, recording.FieldAssignment: nil,
		recording.FieldSourceSegment: nil, recording.FieldOccasionRange: nil, recording.FieldConfirmationDefaultOccasion: nil,
		recording.FieldStartMS: nil, recording.FieldEndMS: nil,
	})
	return err == nil, err
}

func (b deletionBinding) eraseEnrollmentReferences(ctx context.Context, field, target, owner string) (bool, error) {
	var cursor string
	for {
		query := deletionQuery(recording.VoiceEnrollmentObject, field, target)
		query.Cursor = cursor
		enrollments, err := b.exec.QueryRecords(ctx, query)
		if err != nil {
			return false, err
		}
		for _, enrollment := range enrollments.Records {
			if field == recording.FieldRecording && enrollment.Fields[recording.FieldStatus] == recording.VoiceRegistered {
				if retained, err := b.retainVoiceprint(ctx, enrollment, owner); retained || err != nil {
					return retained, err
				}
			}
			changed, err := b.eraseEnrollmentSamples(ctx, enrollment.ID)
			if err != nil || changed {
				return changed, err
			}
		}
		if enrollments.NextCursor == "" {
			return false, nil
		}
		if cursor == enrollments.NextCursor {
			return false, invalidAnalysis()
		}
		cursor = enrollments.NextCursor
	}
}

func (b deletionBinding) eraseEnrollmentSamples(ctx context.Context, enrollment string) (bool, error) {
	embeddings, err := b.exec.QueryRecords(ctx, deletionQuery(recording.VoiceEmbeddingObject, recording.FieldEnrollment, enrollment))
	if err != nil {
		return false, err
	}
	for _, vector := range embeddings.Records {
		if err := b.remove(ctx, recording.VoiceEmbeddingObject, vector.ID); err != nil {
			return false, err
		}
	}
	matches, err := b.exec.QueryRecords(ctx, deletionQuery(recording.VoiceMatchObject, recording.FieldEnrollment, enrollment))
	if err != nil {
		return false, err
	}
	for _, match := range matches.Records {
		if err := b.update(ctx, recording.VoiceMatchObject, match.ID, clearedVoiceMatchFields()); err != nil {
			return false, err
		}
	}
	return len(embeddings.Records) > 0 || len(matches.Records) > 0, nil
}

func clearedVoiceMatchFields() map[string]any {
	return map[string]any{
		recording.FieldStatus: recording.VoiceUnknown, recording.FieldFailure: recording.VoiceMatchStale,
		recording.FieldEnrollment: nil, recording.FieldContact: nil, recording.FieldSourceSegment: nil,
		recording.FieldMatchScore: nil, recording.FieldSecondScore: nil, recording.FieldMatchedSamples: nil,
		recording.FieldSpeakerID: nil, recording.FieldSpeakerRevision: nil, recording.FieldMatchProfile: nil,
		recording.FieldReviewThreshold: nil, recording.FieldCandidateThreshold: nil, recording.FieldMatchMargin: nil,
	}
}

func deletionQuery(object, field, value string) runtimeext.RecordQuery {
	return runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: object, Limit: deletionBatchSize,
		Filters: []runtimeext.Filter{{Field: field, Operator: "eq", Value: value}},
		Sorts:   []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
	}
}

func (b deletionBinding) update(ctx context.Context, object, id string, fields map[string]any) error {
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: object, RecordID: id, Fields: fields,
	})
	return err
}

func (b deletionBinding) remove(ctx context.Context, object, id string) error {
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationDelete, ObjectKey: object, RecordID: id,
	})
	return err
}
