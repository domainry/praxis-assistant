package recording

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type PreviewChunkFunc func(context.Context, string, string, string, int64) (recording.PreviewResult, error)

type PreviewHistoryBoundary interface {
	PreviewHistory(tenant, owner, key string, first, last int64) (recording.PreviewHistory, error)
}

func previewChunk(preview PreviewChunkFunc) func(http.ResponseWriter, *http.Request, captureScope) {
	// The local model processes one request at a time. Skip speculative work
	// instead of queuing it behind earlier previews or delaying finalization.
	slot := make(chan struct{}, 1)
	return func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		principal, ok := identity.RequestIdentityFromContext(r.Context())
		if !ok || !principal.Principal.HasPermission(recording.Read) {
			writeAudioError(w, r, http.StatusForbidden, recording.CodeSession, "当前账号无法查看录音。")
			return
		}
		var body struct {
			Block *int64 `json:"block"`
		}
		if decodeCaptureJSON(http.MaxBytesReader(w, r.Body, 128), &body) != nil || body.Block == nil || *body.Block < 0 || *body.Block >= recording.MaxCaptureDurationMS/recording.PreviewBlockMS {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "录音分段编号无效。")
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			writeAudioError(w, r, http.StatusServiceUnavailable, recording.CodeInferenceBusy, "预览繁忙，录音会继续保存。")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		result, err := preview(ctx, scope.tenant, scope.owner, scope.id, *body.Block)
		if err != nil {
			var failure *recording.AudioFailure
			if errors.As(err, &failure) {
				httpresponse.WriteError(w, r, captureFailure(err))
				return
			}
			message := recording.InferenceFailureNotice(err)
			writeAudioError(w, r, http.StatusServiceUnavailable, message.Code, message.Message)
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, result)
	}
}

// Use the same authorized recording and audio asset as playback. An
// unavailable optional preview must never hide the final transcript.
func attachPreviewHistory(r *http.Request, engine runtimeengine.Engine, media PreviewHistoryBoundary, item runtimeengine.Record, page *transcriptPage) {
	if media == nil || item.Fields[recording.FieldSource] != recording.SourceMicrophone || len(page.Items) == 0 {
		return
	}
	principal, ok := identity.RequestIdentityFromContext(r.Context())
	assetID, _ := item.Fields[recording.FieldAudio].(string)
	if !ok || assetID == "" || principal.Principal.TenantID == "" || principal.Principal.UserID == "" {
		return
	}
	asset, err := engine.Get(r.Context(), recording.AudioObject, assetID)
	if err != nil {
		page.PreviewUnavailable = true
		return
	}
	key, _ := asset.Fields[recording.FieldStorage].(string)
	if !recording.SHA256(key) {
		page.PreviewUnavailable = true
		return
	}
	first, last := page.Items[0].StartMS, page.Items[0].EndMS
	for _, row := range page.Items {
		first = min(row.StartMS, first)
		last = max(row.EndMS, last)
	}
	history, err := media.PreviewHistory(principal.Principal.TenantID, principal.Principal.UserID, key, first/recording.PreviewBlockMS, (last-1)/recording.PreviewBlockMS)
	if err != nil {
		page.PreviewUnavailable = true
		return
	}
	for i := range page.Items {
		row := &page.Items[i]
		text := row.Text
		if row.ModelText != nil {
			text = *row.ModelText
		}
		row.Preview = history.Changes(row.StartMS, row.EndMS, text)
	}
}
