package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/logging"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type CaptureBoundary interface {
	PutCaptureChunk(context.Context, string, string, string, recording.CaptureChunk, io.Reader, *recording.CompleteCapture) error
	PreparedCaptureKeysAtCapacity(context.Context, string, string, string) ([]string, error)
	ReclaimCommittedCaptureDraft(context.Context, string, string, string) (bool, error)
	CaptureRecoveries(context.Context, string, string) (recording.CaptureRecoveryList, error)
	PrepareCaptureRecovery(context.Context, string, string, string, string) (recording.CompleteCapture, recording.Audio, error)
	CaptureDraftVersion(context.Context, string, string, string) (recording.CaptureDraftVersion, error)
	DiscardCapture(context.Context, string, string, string, string) error
	PrepareCapture(context.Context, string, string, string, recording.CompleteCapture) (recording.Audio, error)
	ClearCapture(string, string, string) error
}

const captureCheckpointMIME = "application/vnd.recorder.pcm-checkpoint"
const maxCaptureCheckpointBytes = 512 << 10

type captureScope struct {
	tenant string
	owner  string
	id     string
}

type captureSaveReceipt struct {
	recordingRow
	CaptureID string `json:"capture_id"`
	Samples   int64  `json:"samples"`
}

func MountCapture(mux *http.ServeMux, engine runtimeengine.Engine, media CaptureBoundary, tickets *middleware.CaptureTickets, preview PreviewChunkFunc) {
	mount := func(pattern string, endpoint func(http.ResponseWriter, *http.Request, captureScope)) {
		mux.Handle(pattern, middleware.RequirePermission(recording.SaveAudio, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := identity.RequestIdentityFromContext(r.Context())
			if !ok || principal.Principal.TenantID == "" || principal.Principal.UserID == "" {
				writeAudioError(w, r, http.StatusUnauthorized, recording.CodeSession, "请重新登录。")
				return
			}
			id := r.PathValue("capture")
			if id != "" && !idempotencyKey.MatchString(id) {
				writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "录音会话编号无效。")
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			endpoint(w, r, captureScope{tenant: principal.Principal.TenantID, owner: principal.Principal.UserID, id: id})
		})))
	}
	if preview != nil {
		mount("POST /api/recording-captures/{capture}/preview", previewChunk(preview))
	}
	if tickets != nil {
		streams := &captureStreams{active: make(map[captureScope]int)}
		mount("POST /api/recording-captures/{capture}/stream-ticket", issueCaptureTicket(tickets))
		mount("GET /api/recording-captures/{capture}/stream", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
			streams.receive(w, r, scope, engine, media)
		})
	}
	mount("GET /api/recording-captures", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		started := time.Now()
		result, err := media.CaptureRecoveries(r.Context(), scope.tenant, scope.owner)
		if err != nil {
			writeAudioDraftFailure(w, r, recording.SourceMicrophone, "list_recoveries", started, captureFailure(err))
			return
		}
		pending := result.Items[:0]
		for _, item := range result.Items {
			if item.Prepared {
				assetID, err := committedCaptureAsset(r.Context(), engine, item.StorageKey)
				if err != nil {
					writeRuntimeError(w, r, err)
					return
				}
				if assetID != "" {
					continue
				}
			}
			pending = append(pending, item)
		}
		result.Items = pending
		if result.Unavailable > 0 {
			logging.FromContext(r.Context()).Warn("recording_capture_recoveries_unavailable", zap.Int("unavailable", result.Unavailable))
		}
		httpresponse.WriteJSON(w, http.StatusOK, result)
	})
	mount("GET /api/recording-captures/{capture}", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		started := time.Now()
		version, err := media.CaptureDraftVersion(r.Context(), scope.tenant, scope.owner, scope.id)
		if err != nil {
			writeAudioDraftFailure(w, r, recording.SourceMicrophone, "review_discard", started, captureFailure(err))
			return
		}
		if version.Prepared {
			if err := resolveSavedCapture(r.Context(), engine, &version); err != nil {
				writeRuntimeError(w, r, err)
				return
			}
		}
		httpresponse.WriteJSON(w, http.StatusOK, version)
	})
	mount("POST /api/recording-captures/{capture}/recover", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		expected, ok := readAudioDraftDecision(w, r)
		if !ok {
			return
		}
		started := time.Now()
		complete, asset, err := media.PrepareCaptureRecovery(r.Context(), scope.tenant, scope.owner, scope.id, expected.Revision)
		if err != nil {
			writeAudioDraftFailure(w, r, recording.SourceMicrophone, "recover", started, captureFailure(err))
			return
		}
		commitCapture(w, r, scope, engine, media, complete, asset)
	})
	mount("POST /api/recording-captures/{capture}/discard", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		expected, ok := readAudioDraftDecision(w, r)
		if !ok {
			return
		}
		if !expected.Confirm {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "请确认丢弃这条服务端录音草稿。")
			return
		}
		started := time.Now()
		if err := media.DiscardCapture(r.Context(), scope.tenant, scope.owner, scope.id, expected.Revision); err != nil {
			writeAudioDraftFailure(w, r, recording.SourceMicrophone, "discard", started, captureFailure(err))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mount("PUT /api/recording-captures/{capture}/chunks/{sequence}", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		putCaptureChunk(w, r, scope, engine, media)
	})
	mount("POST /api/recording-captures/{capture}/complete", func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		completeCapture(w, r, scope, engine, media)
	})
}

func committedCaptureAsset(ctx context.Context, engine runtimeengine.Engine, storageKey string) (string, error) {
	// Save creates the owned asset and recording in the same Runtime transaction.
	assets, err := engine.List(ctx, recording.AudioObject, runtimeengine.Query{
		Pagination:   runtimeengine.OffsetPage(1, 1),
		Filters:      map[string]any{recording.FieldStorage: storageKey},
		SelectFields: []string{recording.FieldStorage},
	})
	if err != nil || len(assets.Items) == 0 {
		return "", err
	}
	return assets.Items[0].ID, nil
}

func resolveSavedCapture(ctx context.Context, engine runtimeengine.Engine, version *recording.CaptureDraftVersion) error {
	assetID, err := committedCaptureAsset(ctx, engine, version.StorageKey)
	if err != nil || assetID == "" {
		return err
	}
	version.Saved = true
	requestIdentity, _ := identity.RequestIdentityFromContext(ctx)
	if !requestIdentity.Principal.HasPermission(recording.Read) {
		return nil
	}
	recordings, err := engine.List(ctx, recording.ObjectKey, runtimeengine.Query{
		Pagination:   runtimeengine.OffsetPage(1, 1),
		Filters:      map[string]any{recording.FieldAudio: assetID},
		SelectFields: []string{recording.FieldStatus},
	})
	if err != nil {
		return err
	}
	if len(recordings.Items) == 1 && recordings.Items[0].Fields[recording.FieldStatus] != string(recording.Deleting) {
		version.RecordingID = recordings.Items[0].ID
	}
	return nil
}

func reclaimCaptureSlot(ctx context.Context, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary) error {
	keys, err := media.PreparedCaptureKeysAtCapacity(ctx, scope.tenant, scope.owner, scope.id)
	if err != nil {
		return err
	}
	var cleanupFailure error
	for _, key := range keys {
		assetID, err := committedCaptureAsset(ctx, engine, key)
		if err != nil {
			return err
		}
		if assetID == "" {
			continue
		}
		reclaimed, err := media.ReclaimCommittedCaptureDraft(ctx, scope.tenant, scope.owner, key)
		if reclaimed {
			return nil
		}
		if err != nil {
			cleanupFailure = err
		}
	}
	return cleanupFailure
}

type audioDraftDecision struct {
	Revision string `json:"revision"`
	Confirm  bool   `json:"confirm,omitempty"`
}

func readAudioDraftDecision(w http.ResponseWriter, r *http.Request) (audioDraftDecision, bool) {
	var expected audioDraftDecision
	if err := decodeCaptureJSON(http.MaxBytesReader(w, r.Body, 256), &expected); err != nil || !recording.SHA256(expected.Revision) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "请重新读取并确认服务端草稿。")
		return audioDraftDecision{}, false
	}
	return expected, true
}

func putCaptureChunk(w http.ResponseWriter, r *http.Request, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary) {
	started := time.Now()
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (contentType != "application/octet-stream" && contentType != captureCheckpointMIME) {
		writeAudioError(w, r, http.StatusUnsupportedMediaType, recording.CodeInvalidAudio, "录音分段需要原始 PCM 数据。")
		return
	}
	sequence, sequenceErr := strconv.ParseInt(r.PathValue("sequence"), 10, 64)
	offset, offsetErr := strconv.ParseInt(r.Header.Get("X-Audio-Sample-Offset"), 10, 64)
	samples, samplesErr := strconv.ParseInt(r.Header.Get("X-Audio-Sample-Count"), 10, 64)
	chunk := recording.CaptureChunk{Sequence: sequence, Offset: offset, Samples: samples, SHA256: r.Header.Get("X-Audio-SHA256")}
	if sequenceErr != nil || offsetErr != nil || samplesErr != nil || !chunk.Valid(recording.MaxCaptureDurationMS*recording.PCMSampleRate/1000) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "录音分段的序号、采样数或校验和无效。")
		return
	}
	size := samples * recording.PCMBytesPerSample
	var checkpoint *recording.CompleteCapture
	var audio io.Reader
	if contentType == captureCheckpointMIME {
		// The declared PCM sample count fixes the boundary before the JSON trailer.
		body := http.MaxBytesReader(w, r.Body, size+maxCaptureCheckpointBytes)
		pcm := make([]byte, size)
		checkpoint = &recording.CompleteCapture{}
		if _, err := io.ReadFull(body, pcm); err != nil || decodeCaptureJSON(body, checkpoint) != nil || checkpoint.RecordedAt <= 0 {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "录音分段或恢复信息无效。")
			return
		}
		checkpoint.Title = strings.TrimSpace(checkpoint.Title)
		audio = bytes.NewReader(pcm)
	} else {
		audio = http.MaxBytesReader(w, r.Body, size+1)
	}
	if checkpoint == nil && r.ContentLength >= 0 && r.ContentLength != size {
		writeAudioError(w, r, http.StatusUnprocessableEntity, recording.CodeInvalidAudio, "音频分段大小与采样数不一致。")
		return
	}
	if err := storeCaptureChunk(r.Context(), scope, engine, media, chunk, audio, checkpoint); err != nil {
		writeAudioDraftFailure(w, r, recording.SourceMicrophone, "upload_chunk", started, captureFailure(err))
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, chunk)
}

func storeCaptureChunk(ctx context.Context, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary,
	chunk recording.CaptureChunk, audio io.Reader, checkpoint *recording.CompleteCapture) error {
	if chunk.Sequence == 0 {
		if err := reclaimCaptureSlot(ctx, scope, engine, media); err != nil {
			return err
		}
	}
	return media.PutCaptureChunk(ctx, scope.tenant, scope.owner, scope.id, chunk, audio, checkpoint)
}

func completeCapture(w http.ResponseWriter, r *http.Request, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary) {
	var complete recording.CompleteCapture
	if err := decodeCaptureJSON(http.MaxBytesReader(w, r.Body, maxCaptureCheckpointBytes), &complete); err != nil {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "录音结束信息无效。")
		return
	}
	complete.Title = strings.TrimSpace(complete.Title)
	started := time.Now()
	asset, err := media.PrepareCapture(r.Context(), scope.tenant, scope.owner, scope.id, complete)
	if err != nil {
		failure := captureFailure(err)
		logAudioSaveFailure(r.Context(), recording.SourceMicrophone, "prepare", "", started, failure)
		httpresponse.WriteError(w, r, failure)
		return
	}
	commitCapture(w, r, scope, engine, media, complete, asset)
}

func decodeCaptureJSON(body io.Reader, target any) error {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		return errors.New("unexpected data after capture JSON")
	}
	return nil
}

func commitCapture(w http.ResponseWriter, r *http.Request, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary, complete recording.CompleteCapture, asset recording.Audio) {
	input := recording.PrepareRecording(complete.Title, recording.SourceMicrophone, complete.OccasionID, asset, complete.RecordedAt)
	saved, ok := completePreparedAudio(w, r, engine, "capture-"+scope.id, input, func() error {
		return media.ClearCapture(scope.tenant, scope.owner, scope.id)
	})
	if ok {
		httpresponse.WriteJSON(w, http.StatusCreated, captureSaveReceipt{
			recordingRow: saved, CaptureID: scope.id, Samples: complete.Samples,
		})
	}
}

func captureFailure(err error) httpresponse.Failure {
	var failure *recording.AudioFailure
	if !errors.As(err, &failure) {
		return httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: recording.CodeAudioStorage, Message: "暂时无法处理录音草稿，请重试。"}
	}
	status := http.StatusUnprocessableEntity
	switch failure.Code {
	case recording.CodeCaptureSequence, recording.CodeRecordingDeleting:
		status = http.StatusConflict
	case recording.CodeCaptureMissing:
		status = http.StatusNotFound
	case recording.CodeCaptureQuota:
		status = http.StatusTooManyRequests
	case recording.CodeInvalidInput:
		status = http.StatusBadRequest
	case recording.CodeAudioStorage:
		status = http.StatusServiceUnavailable
	}
	return httpresponse.Failure{Status: status, Code: failure.Code, Message: failure.Message}
}
