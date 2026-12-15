package recording

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-foundation/requestcontext"
	"github.com/domainry/domainry-foundation/telemetry"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

type AnalyzeAudio func(context.Context, string, recording.AnalysisRequest, recording.AnalysisInput) (recording.AnalysisStep, error)

func AnalyzeHandler(analyze AnalyzeAudio, worker string) (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.Analyze, ObjectKey: recording.ObjectKey, Label: "后台转录录音",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskLow,
		PermissionGrantMode: runtimeext.PermissionGrantInternal, AuditEvent: recording.AnalyzeAudit, HandlerRevision: recording.AnalyzeRevision,
		InputType: runtimeext.TypeIdentity[recording.AnalysisRequest](), OutputType: runtimeext.TypeIdentity[recording.AnalysisOutcome](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.AnalysisRequest](),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		OutputFields: runtimeext.GeneratedActionOutputFields(
			runtimeext.GeneratedActionOutputField{Key: recording.FieldStatus, Type: "text", Required: true},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldFailure, Type: "text"},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldWindowBoundsMS, Type: "integer", Repeated: true},
		),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.JobObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
			{ObjectKey: recording.TranscriptObject, Operations: []string{runtimeext.ObjectCapabilityCreate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityCreate}},
			{ObjectKey: recording.OccasionRangeObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityCreate}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.AnalyzeCapabilities, error) {
		return analyzeBinding{exec: exec, analyze: analyze, worker: worker}, nil
	}, usecase.Analyze)
}

type analyzeBinding struct {
	exec    runtimeext.ActionExecution
	analyze AnalyzeAudio
	worker  string
}

func (b analyzeBinding) LoadAnalysis(ctx context.Context, request recording.AnalysisRequest) (recording.AnalysisInput, error) {
	input, item, err := b.job(ctx, request, runtimeext.QueryGet)
	if err != nil || !input.Matches(request) {
		return input, err
	}
	audioID, _ := item.Fields[recording.FieldAudio].(string)
	asset, err := getAnalysisRecord(ctx, b.exec, recording.AudioObject, audioID, runtimeext.QueryGet)
	if err != nil {
		return recording.AnalysisInput{}, err
	}
	input.StorageKey, _ = asset.Fields[recording.FieldStorage].(string)
	input.Source, _ = item.Fields[recording.FieldSource].(string)
	input.WAVBytes = recordInteger(asset.Fields[recording.FieldWAVBytes])
	input.DurationMS = recordInteger(asset.Fields[recording.FieldLength])
	if input.AudioOwner == "" || asset.Fields[recording.FieldWAVFormat] != recording.PCMFormat ||
		input.DurationMS != recordInteger(item.Fields[recording.FieldLength]) {
		return recording.AnalysisInput{}, invalidAnalysis()
	}
	return input, nil
}

func (b analyzeBinding) job(ctx context.Context, request recording.AnalysisRequest, operation runtimeext.QueryOperation) (recording.AnalysisInput, runtimeext.Record, error) {
	recordingID := b.exec.Identity().RecordID
	item, err := recordingForJob(ctx, b.exec, operation)
	if err != nil {
		return recording.AnalysisInput{}, runtimeext.Record{}, err
	}
	if item.ID == "" {
		return recording.AnalysisInput{Status: recording.Deleting}, runtimeext.Record{}, nil
	}
	job, err := getAnalysisRecord(ctx, b.exec, recording.JobObject, request.JobID, operation)
	if err != nil {
		return recording.AnalysisInput{}, runtimeext.Record{}, err
	}
	value, _ := job.Fields[recording.FieldStatus].(string)
	status, valid := recording.ParseStatus(value)
	if !valid || job.Fields[recording.FieldRecording] != recordingID || item.Fields[recording.FieldStatus] != value ||
		recordInteger(item.Fields[recording.FieldAttempts]) != recordInteger(job.Fields[recording.FieldAttempts]) {
		return recording.AnalysisInput{}, runtimeext.Record{}, invalidAnalysis()
	}
	owner, _ := job.Fields[recording.FieldAudioOwner].(string)
	return recording.AnalysisInput{RecordingID: recordingID, AudioOwner: owner, Status: status, Attempts: recordInteger(job.Fields[recording.FieldAttempts]), DurationMS: recordInteger(item.Fields[recording.FieldLength])}, item, nil
}

func getAnalysisRecord(ctx context.Context, exec runtimeext.ActionExecution, object, id string, operation runtimeext.QueryOperation) (runtimeext.Record, error) {
	if id == "" {
		return runtimeext.Record{}, invalidAnalysis()
	}
	found, err := exec.QueryRecords(ctx, runtimeext.RecordQuery{Operation: operation, ObjectKey: object, RecordID: id})
	if err != nil {
		return runtimeext.Record{}, err
	}
	if len(found.Records) != 1 || found.Records[0].ID != id {
		return runtimeext.Record{}, invalidAnalysis()
	}
	row := found.Records[0]
	if object == recording.ObjectKey && row.Fields[recording.FieldStatus] == string(recording.Deleting) {
		return runtimeext.Record{}, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeRecordingDeleting, Message: "录音正在删除。"}
	}
	return row, nil
}

func (b analyzeBinding) Transcribe(ctx context.Context, request recording.AnalysisRequest, input recording.AnalysisInput) (recording.AnalysisStep, error) {
	return b.analyze(ctx, b.exec.Tenant().ID, request, input)
}

func (b analyzeBinding) FinishAnalysis(ctx context.Context, request recording.AnalysisRequest, outcome recording.AnalysisOutcome, step recording.AnalysisStep) (_ recording.AnalysisOutcome, err error) {
	actionSpanID := requestcontext.SpanID(ctx)
	executionID := b.exec.Identity().ExecutionID
	if outcome.Status == recording.Succeeded || outcome.Status == recording.Failed {
		// This span measures result preparation. Runtime commits after the
		// Handler returns, in the parent Action execution.
		writeContext, span := telemetry.StartUseCase(ctx, "recorder.analysis.prepare_result")
		defer func() { telemetry.EndUseCase(span, err, "") }()
		ctx = writeContext
	}
	current, item, err := b.job(ctx, request, runtimeext.QueryGetForUpdate)
	if err != nil {
		return outcome, err
	}
	if !current.Matches(request) {
		// A previously running window may finish after an owner has retried.
		// Its artifact is reusable but only the current attempt may publish.
		return recording.AnalysisOutcome{Status: current.Status}, nil
	}
	state := recording.AnalysisState{Status: outcome.Status, Attempt: request.Attempt, Worker: b.worker, UpdatedAt: time.Now()}
	var title string
	if outcome.Status == recording.Succeeded && item.Fields[recording.FieldSource] == recording.SourceMicrophone {
		title = step.Transcript.SuggestedTitle()
	}
	if err := updateAnalysisState(ctx, b.exec, current.RecordingID, request.JobID, state, outcome.FailureCode, title); err != nil {
		return outcome, err
	}
	if request.Begin {
		value, _ := item.Fields[recording.FieldAnalysisUpdatedAt].(string)
		if queuedAt, err := time.Parse(time.RFC3339Nano, value); err == nil {
			logging.FromContext(ctx).Info("recording_analysis_started",
				zap.String("recording_id", current.RecordingID), zap.String("job_id", request.JobID),
				zap.Int64("attempt", request.Attempt), zap.Int64("queue_ms", max(0, state.UpdatedAt.Sub(queuedAt).Milliseconds())),
			)
		}
	}
	if outcome.Status == recording.Succeeded {
		started := time.Now()
		err := b.writeTranscript(ctx, current.RecordingID, request.JobID, current.DurationMS, *step.Transcript, step.Timeline)
		if err == nil {
			outcome.WindowBoundsMS = step.WindowBoundsMS
			logging.FromContext(ctx).Info("recording_transcript_write_staged",
				zap.String("recording_id", current.RecordingID), zap.String("job_id", request.JobID),
				zap.String("action_execution_id", executionID), zap.String("action_span_id", actionSpanID),
				zap.Int64("attempt", request.Attempt), zap.Int("segment_count", len(step.Transcript.Segments)),
				zap.Int64("duration_ms", time.Since(started).Milliseconds()),
			)
		}
		return outcome, err
	}
	if outcome.Status == recording.Running {
		return outcome, queueAnalysisWindow(ctx, b.exec, current.RecordingID, recording.AnalysisRequest{
			JobID: request.JobID, Window: step.NextWindow, Attempt: request.Attempt, CacheGeneration: step.CacheGeneration, Repair: step.Repair,
		})
	}
	if outcome.Status == recording.Failed {
		failure := recording.PublicFailure(outcome.FailureCode)
		fields := []zap.Field{
			zap.String("recording_id", current.RecordingID), zap.String("job_id", request.JobID),
			zap.String("action_execution_id", executionID), zap.String("action_span_id", actionSpanID),
			zap.Int64("attempt", request.Attempt), zap.Int("requested_window", request.Window),
			zap.String("error_code", failure.Code), zap.String("error_message", failure.Message),
		}
		if step.FailedWindow != nil {
			fields = append(fields, zap.Int("window", *step.FailedWindow))
		}
		logging.FromContext(ctx).Info("recording_analysis_failure_staged", fields...)
	}
	return outcome, nil
}

func updateAnalysisState(ctx context.Context, exec runtimeext.ActionExecution, recordingID, jobID string, state recording.AnalysisState, failure, title string) error {
	// Each effect has its own field payload so adding recording fields
	// cannot accidentally change the canonical job record.
	var failureValue any
	if failure != "" {
		failureValue = failure
	}
	fields := map[string]any{
		recording.FieldStatus: string(state.Status), recording.FieldAttempts: state.Attempt, recording.FieldFailure: failureValue,
		recording.FieldAnalysisWorker: state.Worker, recording.FieldAnalysisUpdatedAt: runtimeInstant(state.UpdatedAt.UnixMilli()),
	}
	if title != "" {
		fields[recording.FieldTitle] = title
	}
	if _, err := exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: recordingID, Fields: fields,
	}); err != nil {
		return err
	}
	_, err := exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.JobObject, RecordID: jobID,
		Fields: map[string]any{recording.FieldStatus: string(state.Status), recording.FieldAttempts: state.Attempt, recording.FieldFailure: failureValue},
	})
	return err
}

func (b analyzeBinding) writeTranscript(ctx context.Context, recordingID, jobID string, durationMS int64, transcript recording.Transcript, timeline recording.CaptureTimeline) error {
	config := transcript.Configuration
	transcriptFields := map[string]any{
		recording.FieldRecording: recordingID, recording.FieldModelID: transcript.Model.ID, recording.FieldModelRevision: transcript.Model.Revision,
		recording.FieldInferenceMS: transcript.ProcessingMS, recording.FieldVADID: config.VAD.ID, recording.FieldVADRevision: config.VAD.Revision,
		recording.FieldSpeakerID: config.Speaker.ID, recording.FieldSpeakerRevision: config.Speaker.Revision,
		recording.FieldSpeakerClustering: config.SpeakerClustering, recording.FieldBatchSeconds: config.BatchSeconds,
	}
	if config.Punctuation.ID != "" {
		transcriptFields[recording.FieldPunctuationID] = config.Punctuation.ID
	}
	if config.Punctuation.Revision != "" {
		transcriptFields[recording.FieldPunctuationRevision] = config.Punctuation.Revision
	}
	created, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{Operation: runtimeext.MutationCreate, ObjectKey: recording.TranscriptObject, Fields: transcriptFields})
	if err != nil {
		return err
	}
	var segments []recording.VoiceprintSegment
	labels := make(map[string]bool)
	for _, segment := range transcript.Segments {
		fields := map[string]any{
			recording.FieldRecording: recordingID, recording.FieldTranscript: created.Record.ID,
			recording.FieldStartMS: segment.StartMS, recording.FieldEndMS: segment.EndMS, recording.FieldText: segment.Text, recording.FieldModelText: segment.Text,
		}
		if segment.Speaker != nil {
			fields[recording.FieldSpeakerLabel] = *segment.Speaker
			fields[recording.FieldOriginalSpeakerLabel] = *segment.Speaker
		}
		if segment.Confidence != nil {
			fields[recording.FieldConfidence] = *segment.Confidence
		}
		row, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{Operation: runtimeext.MutationCreate, ObjectKey: recording.TranscriptSegmentObject, Fields: fields})
		if err != nil {
			return err
		}
		label := ""
		if segment.Speaker != nil {
			label = *segment.Speaker
			labels[label] = true
		}
		segments = append(segments, recording.VoiceprintSegment{ID: row.Record.ID, Speaker: label, StartMS: segment.StartMS, EndMS: segment.EndMS})
	}
	speakers := make([]string, 0, len(labels))
	for label := range labels {
		speakers = append(speakers, label)
	}
	sort.Strings(speakers)
	ranges, err := activeOccasionRanges(ctx, b.exec, recordingID)
	if err != nil {
		return err
	}
	for _, label := range speakers {
		probes := recording.VoiceProbes(segments, label, durationMS, ranges, timeline)
		if err := b.createVoiceMatch(ctx, recordingID, jobID, label, probes); err != nil {
			return err
		}
	}
	return nil
}

func (b analyzeBinding) createVoiceMatch(ctx context.Context, recordingID, analysisJob, label string, probes []recording.VoiceProbe) error {
	fields := map[string]any{recording.FieldRecording: recordingID, recording.FieldSpeakerLabel: label}
	if len(probes) == 0 {
		fields[recording.FieldStatus], fields[recording.FieldFailure] = recording.VoiceUnknown, recording.VoiceNoCandidate
	}
	match, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.VoiceMatchObject, Fields: fields,
	})
	if err != nil || len(probes) == 0 {
		return err
	}
	request := recording.VoiceMatchJob{AnalysisJobID: analysisJob, MatchID: match.Record.ID, MatchUpdatedAt: match.Record.UpdatedAt, Probes: probes}
	return queueVoiceMatchJob(ctx, b.exec, recordingID, match.Record.ID, request)
}

func queueVoiceMatchJob(ctx context.Context, exec runtimeext.ActionExecution, recordingID, key string, request recording.VoiceMatchJob) error {
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	_, err = runtimeext.RunBusinessJob(ctx, exec, runtimeext.BusinessJobRequest{
		JobKey: key, ObjectKey: recording.ObjectKey, RecordID: recordingID,
		ActionKey: recording.ProcessVoiceMatch, Payload: payload,
	})
	return err
}

func invalidAnalysis() error {
	return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeInvalidInput, Message: "分析任务与录音状态不一致。"}
}

func recordInteger(value any) int64 {
	switch number := value.(type) {
	case int:
		return int64(number)
	case int64:
		return number
	case float64:
		return int64(number)
	case json.Number:
		value, _ := number.Int64()
		return value
	default:
		return 0
	}
}
