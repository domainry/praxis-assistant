package recording

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func SaveHandler(worker string, checkClipUpload func(string, string, string) error) (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.SaveAudio, ObjectKey: recording.ObjectKey,
		Label: "保存录音音频", Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.SaveAudioAudit, HandlerRevision: recording.SaveAudioRevision,
		InputType: runtimeext.TypeIdentity[recording.NewRecording](), OutputType: runtimeext.TypeIdentity[usecase.SavedRecording](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.NewRecording](),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		OutputFields: runtimeext.GeneratedActionOutputFields(
			runtimeext.GeneratedActionOutputField{Key: recording.RecordingID, Type: "text", Required: true},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldSavedAt, Type: "integer", Required: true},
		),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityExists}},
			{ObjectKey: recording.JobObject, Operations: []string{runtimeext.ObjectCapabilityCreate}},
			{ObjectKey: recording.OccasionObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.SaveCapabilities, error) {
		return saveBinding{exec: exec, worker: worker, checkClipUpload: checkClipUpload}, nil
	}, func(ctx context.Context, caps usecase.SaveCapabilities, input recording.NewRecording) (usecase.SavedRecording, error) {
		result, err := usecase.Save(ctx, caps, input)
		if errors.Is(err, recording.ErrInvalidRecording) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidInput, Message: recording.ErrInvalidRecording.Error()}
		}
		return result, err
	})
}

type saveBinding struct {
	exec            runtimeext.ActionExecution
	worker          string
	checkClipUpload func(string, string, string) error
}

func (b saveBinding) SavedClipRecording(ctx context.Context, audio recording.Audio) (usecase.SavedRecording, error) {
	var empty usecase.SavedRecording
	principal := b.exec.Principal()
	storage := runtimeext.Filter{Field: recording.FieldStorage, Operator: "eq", Value: audio.StorageKey}
	deletion, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		ObjectKey: recording.RecordingDeletionObject, Operation: runtimeext.QueryExists,
		Filters: []runtimeext.Filter{storage, {Field: recording.FieldAudioOwner, Operator: "eq", Value: principal.UserID}},
	})
	if err != nil {
		return empty, err
	}
	if deletion.Exists {
		return empty, clipRecordingErased()
	}
	assets, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		ObjectKey: recording.AudioObject, Operation: runtimeext.QueryList, Limit: 2, Filters: []runtimeext.Filter{storage},
		Projection: []string{recording.FieldSourceSHA, recording.FieldWAVSHA},
	})
	if err != nil {
		return empty, err
	}
	if len(assets.Records) == 0 {
		err = b.checkClipUpload(b.exec.Tenant().ID, principal.UserID, audio.StorageKey)
		var failure *recording.AudioFailure
		if errors.As(err, &failure) && failure.Code == recording.CodeRecordingDeleting {
			return empty, clipRecordingErased()
		}
		return empty, err
	}
	asset := assets.Records[0]
	if len(assets.Records) != 1 || asset.Fields[recording.FieldSourceSHA] != audio.SourceSHA ||
		asset.Fields[recording.FieldWAVSHA] != audio.WAVSHA {
		return empty, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeUploadSequence, Message: "Clip 音频与已保存的分段不一致。"}
	}
	recordings, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		ObjectKey: recording.ObjectKey, Operation: runtimeext.QueryList, Limit: 2,
		Filters:    []runtimeext.Filter{{Field: recording.FieldAudio, Operator: "eq", Value: asset.ID}},
		Projection: []string{recording.FieldSavedAt, recording.FieldStatus},
	})
	if err != nil {
		return empty, err
	}
	if len(recordings.Records) == 0 {
		return empty, clipRecordingErased()
	}
	item := recordings.Records[0]
	if item.Fields[recording.FieldStatus] == string(recording.Deleting) {
		return empty, clipRecordingErased()
	}
	stamp, _ := item.Fields[recording.FieldSavedAt].(string)
	savedAt, err := time.Parse(time.RFC3339Nano, stamp)
	if len(recordings.Records) != 1 || err != nil || savedAt.UnixMilli() <= 0 {
		return empty, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorUnavailable, Code: recording.CodeAudioStorage, Message: "暂时无法核对已保存的 Clip 录音。"}
	}
	return usecase.SavedRecording{ID: item.ID, SavedAt: savedAt.UnixMilli()}, nil
}

func clipRecordingErased() error {
	return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeRecordingDeleting, Message: "这条 Clip 录音已请求删除。"}
}

func (b saveBinding) RequireOccasion(ctx context.Context, id string) error {
	_, err := getAnalysisRecord(ctx, b.exec, recording.OccasionObject, id, runtimeext.QueryGet)
	return err
}

func (b saveBinding) CreateAudio(ctx context.Context, a recording.Audio) (string, error) {
	created, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{Operation: runtimeext.MutationCreate, ObjectKey: recording.AudioObject, Fields: map[string]any{
		recording.FieldStorage: a.StorageKey, recording.FieldFormat: a.OriginalFormat, recording.FieldSourceSHA: a.SourceSHA,
		recording.FieldSourceBytes: a.SourceBytes, recording.FieldWAVFormat: recording.PCMFormat, recording.FieldWAVSHA: a.WAVSHA,
		recording.FieldWAVBytes: a.WAVBytes, recording.FieldLength: a.DurationMS,
	}})
	return created.Record.ID, err
}

func (b saveBinding) CreateRecording(ctx context.Context, r recording.NewRecording, assetID string) (usecase.SavedRecording, error) {
	savedAt := time.Now().UTC().UnixMilli()
	fields := map[string]any{
		recording.FieldTitle: r.Title, recording.FieldSource: r.Source, recording.FieldStatus: string(recording.Queued),
		recording.FieldLength: r.Audio.DurationMS, recording.FieldSavedAt: runtimeInstant(savedAt), recording.FieldAudio: assetID,
		recording.FieldAttempts: 1, recording.FieldAnalysisWorker: b.worker, recording.FieldAnalysisUpdatedAt: runtimeInstant(savedAt),
	}
	if r.OccasionID != "" {
		fields[recording.FieldOccasion] = r.OccasionID
	}
	if r.RecordedAt > 0 {
		fields[recording.FieldRecordedAt] = runtimeInstant(r.RecordedAt)
	}
	created, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{Operation: runtimeext.MutationCreate, ObjectKey: recording.ObjectKey, Fields: fields})
	return usecase.SavedRecording{ID: created.Record.ID, SavedAt: savedAt}, err
}

func (b saveBinding) QueueAnalysis(ctx context.Context, r usecase.SavedRecording) error {
	job, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{Operation: runtimeext.MutationCreate, ObjectKey: recording.JobObject, Fields: map[string]any{
		recording.FieldRecording: r.ID, recording.FieldStatus: string(recording.Queued), recording.FieldCreatedOn: runtimeInstant(r.SavedAt),
		recording.FieldAudioOwner: b.exec.Principal().UserID, recording.FieldAttempts: 1,
	}})
	if err != nil {
		return err
	}
	if err := queueAnalysisWindow(ctx, b.exec, r.ID, recording.AnalysisRequest{JobID: job.Record.ID, Attempt: 1, Begin: true}); err != nil {
		return err
	}
	logging.FromContext(ctx).Info("recording_analysis_queue_staged",
		zap.String("recording_id", r.ID), zap.String("job_id", job.Record.ID), zap.Int64("attempt", 1),
	)
	return nil
}

func queueAnalysisWindow(ctx context.Context, exec runtimeext.ActionExecution, recordingID string, request recording.AnalysisRequest) error {
	durable, ok := exec.(runtimeext.BusinessJobExecution)
	if !ok {
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorUnavailable, Code: recording.CodeInferenceUnavailable, Message: "语音分析任务队列不可用。"}
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	step := strconv.Itoa(request.Window)
	if request.Begin {
		step = "begin"
	} else if request.Repair {
		// A repair revisits a window that already has a completed timer.
		step = "repair." + step
	}
	_, err = durable.RunBusinessJob(ctx, runtimeext.BusinessJobRequest{
		JobKey:    request.JobID + "." + strconv.FormatInt(request.Attempt, 10) + "." + step,
		ObjectKey: recording.ObjectKey, RecordID: recordingID,
		ActionKey: recording.Analyze, Payload: payload,
	})
	return err
}

func runtimeInstant(milliseconds int64) string {
	return time.UnixMilli(milliseconds).UTC().Format(time.RFC3339Nano)
}
