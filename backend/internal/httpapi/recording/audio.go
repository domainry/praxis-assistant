package recording

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/logging"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type AudioBoundary interface {
	SourceLimit() int64
	DurationLimit() int64
	CaptureDurationLimit() int64
	Open(tenant, owner, key string) (io.ReadSeekCloser, time.Time, error)
	CaptureTimeline(tenant, owner, key string) (recording.CaptureTimeline, error)
	VoiceprintSampleAudio(tenant string, input recording.AnalysisInput, probe recording.VoiceProbe) ([]byte, error)
}

var idempotencyKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`)

func MountAudio(mux *http.ServeMux, engine runtimeengine.Engine, media AudioBoundary) {
	mux.Handle("GET /api/recordings/limits", middleware.RequirePermission(recording.SaveAudio, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpresponse.WriteJSON(w, http.StatusOK, struct {
			Bytes          int64 `json:"bytes"`
			Seconds        int64 `json:"seconds"`
			CaptureSeconds int64 `json:"capture_seconds"`
			FileChunkBytes int64 `json:"file_chunk_bytes"`
		}{Bytes: media.SourceLimit(), Seconds: media.DurationLimit(), CaptureSeconds: media.CaptureDurationLimit(), FileChunkBytes: recording.FileUploadChunkBytes})
	})))
	mux.Handle("GET /api/recordings/{id}/audio", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		playAudio(w, r, engine, media)
	})))
	mux.Handle("GET /api/voiceprints/{id}/audio", middleware.RequirePermission(recording.ContactRead,
		middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			playVoiceprintSample(w, r, engine, media)
		}))))
	mux.Handle("GET /api/recordings/{id}/capture-timeline", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readCaptureTimeline(w, r, engine, media)
	})))
}

func completePreparedAudio(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, key string, input recording.NewRecording, clearDraft func() error) (recordingRow, bool) {
	key, ok := scopedActionKey(w, r, key)
	if !ok {
		return recordingRow{}, false
	}
	ctx := r.Context()
	started := time.Now()
	saved, err := commitAudio(ctx, engine, key, input)
	if err != nil {
		logAudioSaveFailure(ctx, input.Source, "commit", "", started, httpresponse.Failure{
			Status: runtimeengine.HTTPStatus(err), Code: runtimeengine.ErrorCode(err),
			Message: "无法确认录音已写入数据库。",
		})
		writeRuntimeError(w, r, err)
		return recordingRow{}, false
	}

	// The standard WAV and its replay receipt already exist. Keep returning the
	// saved recording when removing the temporary chunks fails.
	started = time.Now()
	if err := clearDraft(); err != nil {
		logAudioSaveFailure(ctx, input.Source, "cleanup", saved.ID, started, httpresponse.Failure{
			Code: recording.CodeAudioStorage, Message: "录音已保存，暂时无法清理临时音频分段。",
		})
	}
	return saved, true
}

func logAudioSaveFailure(ctx context.Context, source, stage, id string, started time.Time, failure httpresponse.Failure) {
	fields := audioFailureFields(source, stage, started, failure)
	if id != "" {
		fields = append(fields, zap.String("recording_id", id))
	}
	logging.FromContext(ctx).Warn("recording_audio_save_stage_failed", fields...)
}

func audioFailureFields(source, stage string, started time.Time, failure httpresponse.Failure) []zap.Field {
	fields := []zap.Field{
		zap.String("source", source), zap.String("stage", stage),
		zap.String("error_code", failure.Code), zap.String("error_message", failure.Message),
		zap.Int64("duration_ms", time.Since(started).Milliseconds()),
	}
	if failure.Status != 0 {
		fields = append(fields, zap.Int("status", failure.Status))
	}
	return fields
}

func writeAudioDraftFailure(w http.ResponseWriter, r *http.Request, source, stage string, started time.Time, failure httpresponse.Failure) {
	level := zap.InfoLevel
	if failure.Status >= http.StatusInternalServerError {
		level = zap.WarnLevel
	}
	logging.FromContext(r.Context()).Log(level, "recording_audio_draft_stage_failed", audioFailureFields(source, stage, started, failure)...)
	httpresponse.WriteError(w, r, failure)
}

func commitAudio(ctx context.Context, engine runtimeengine.Engine, key string, input recording.NewRecording) (recordingRow, error) {
	started := time.Now()
	result, err := engine.InvokeAction(ctx, runtimeengine.ActionRequest{
		ActionKey: recording.SaveAudio, ObjectKey: recording.ObjectKey, IdempotencyKey: key,
		Input: input,
	})
	if err != nil {
		return recordingRow{}, err
	}
	id, _ := result.Output[recording.RecordingID].(string)
	savedAt := integer(result.Output[recording.FieldSavedAt])
	if id == "" || savedAt <= 0 {
		return recordingRow{}, &runtimeengine.Error{
			Kind: runtimeengine.ErrorInternal, Code: recording.CodeAudioStorage, Message: "无法读取已保存录音的编号。",
		}
	}
	logging.FromContext(ctx).Info("recording_saved",
		zap.String("recording_id", id), zap.String("source", input.Source),
		zap.String("action_invocation_id", result.InvocationID),
		zap.Int64("duration_ms", time.Since(started).Milliseconds()),
	)
	return recordingRow{ID: id, Title: input.Title, Source: input.Source, OccasionID: input.OccasionID, Status: recording.Queued, DurationMS: input.Audio.DurationMS, SavedAt: savedAt, RecordedAt: input.RecordedAt}, nil
}

func playAudio(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, media AudioBoundary) {
	asset, ok := accessibleAudio(w, r, engine, r.PathValue("id"))
	if !ok {
		return
	}
	file, modified, err := media.Open(asset.tenant, asset.owner, asset.key)
	if err != nil {
		writeAudioError(w, r, http.StatusNotFound, recording.CodeAudioStorage, "此录音的音频不存在。")
		return
	}
	defer file.Close()
	serveWave(w, r, "recording.wav", modified, file)
}

func playVoiceprintSample(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, media AudioBoundary) {
	sample, ok := readRegisteredVoiceprint(w, r, engine)
	if !ok {
		return
	}
	if sample.RecordingID == "" {
		writeAudioError(w, r, http.StatusNotFound, recording.CodeAudioStorage, "原录音已删除，声纹仅用于比对。")
		return
	}
	asset, ok := accessibleAudio(w, r, engine, sample.RecordingID)
	if !ok {
		return
	}
	input := recording.AnalysisInput{
		RecordingID: sample.RecordingID, Source: asset.source, AudioOwner: asset.owner, StorageKey: asset.key,
		WAVBytes: asset.wavBytes, DurationMS: asset.durationMS,
	}
	probe := recording.VoiceProbe{SegmentID: sample.SegmentID, StartMS: sample.StartMS, EndMS: sample.EndMS}
	clip, err := media.VoiceprintSampleAudio(asset.tenant, input, probe)
	if err != nil {
		writeAudioError(w, r, http.StatusNotFound, recording.CodeAudioStorage, "此声纹样本的音频不可用。")
		return
	}
	serveWave(w, r, "voiceprint.wav", time.Time{}, bytes.NewReader(clip))
}

func serveWave(w http.ResponseWriter, r *http.Request, name string, modified time.Time, file io.ReadSeeker) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", recording.AudioMIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, modified, file)
}

func readCaptureTimeline(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, media AudioBoundary) {
	asset, ok := accessibleAudio(w, r, engine, r.PathValue("id"))
	if !ok {
		return
	}
	timeline := recording.CaptureTimeline{}
	if asset.source == recording.SourceMicrophone {
		var err error
		timeline, err = media.CaptureTimeline(asset.tenant, asset.owner, asset.key)
		if err != nil {
			writeAudioError(w, r, http.StatusServiceUnavailable, recording.CodeAudioStorage, "暂时无法读取录音的采集时间线。")
			return
		}
	}
	if timeline.Gaps == nil {
		timeline.Gaps = []recording.CaptureGap{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpresponse.WriteJSON(w, http.StatusOK, timeline)
}

type audioAccess struct {
	tenant, owner, key, source string
	wavBytes, durationMS       int64
}

func accessibleAudio(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, recordingID string) (audioAccess, bool) {
	principal, ok := identity.RequestIdentityFromContext(r.Context())
	if !ok || principal.Principal.TenantID == "" || principal.Principal.UserID == "" {
		writeAudioError(w, r, http.StatusUnauthorized, recording.CodeSession, "请重新登录。")
		return audioAccess{}, false
	}
	item, err := engine.Get(r.Context(), recording.ObjectKey, recordingID)
	if err != nil {
		writeRuntimeError(w, r, err)
		return audioAccess{}, false
	}
	if item.Fields[recording.FieldStatus] == string(recording.Deleting) {
		writeAudioError(w, r, http.StatusConflict, recording.CodeRecordingDeleting, "录音正在删除。")
		return audioAccess{}, false
	}
	assetID, _ := item.Fields[recording.FieldAudio].(string)
	if assetID == "" {
		writeAudioError(w, r, http.StatusNotFound, recording.CodeAudioStorage, "此录音的音频不存在。")
		return audioAccess{}, false
	}
	asset, err := engine.Get(r.Context(), recording.AudioObject, assetID)
	if err != nil {
		writeRuntimeError(w, r, err)
		return audioAccess{}, false
	}
	key, _ := asset.Fields[recording.FieldStorage].(string)
	if asset.Fields[recording.FieldWAVFormat] != recording.PCMFormat || !recording.SHA256(key) {
		writeAudioError(w, r, http.StatusNotFound, recording.CodeAudioStorage, "此录音的标准音频不可用。")
		return audioAccess{}, false
	}
	source, _ := item.Fields[recording.FieldSource].(string)
	return audioAccess{
		tenant: principal.Principal.TenantID, owner: principal.Principal.UserID, key: key, source: source,
		wavBytes: integer(asset.Fields[recording.FieldWAVBytes]), durationMS: integer(asset.Fields[recording.FieldLength]),
	}, true
}

func writeRuntimeError(w http.ResponseWriter, r *http.Request, err error) {
	failure := httpresponse.Failure{Status: runtimeengine.HTTPStatus(err), Code: runtimeengine.ErrorCode(err), Cause: err}
	if typed, ok := runtimeengine.AsError(err); ok {
		failure.Message, failure.Params = typed.Message, typed.Parameters
	}
	httpresponse.WriteError(w, r, failure)
}

func writeAudioError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: code, Message: message})
}
