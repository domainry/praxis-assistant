package recording

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type OverlapReviewFunc func(context.Context, string, recording.AnalysisInput, int64) (recording.OverlapReview, error)

func MountOverlapReview(mux *http.ServeMux, engine runtimeengine.Engine, review OverlapReviewFunc) {
	mux.Handle("POST /api/recordings/{id}/overlap-review", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reviewOverlap(w, r, engine, review)
	})))
}

func reviewOverlap(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, review OverlapReviewFunc) {
	var body struct {
		AtMS *int64 `json:"at_ms"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		body.AtMS == nil || *body.AtMS < 0 || *body.AtMS > recording.MaxCaptureDurationMS {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeOverlapReviewInvalid, "播放位置无效。")
		return
	}
	id := r.PathValue("id")
	asset, allowed := accessibleAudio(w, r, engine, id)
	if !allowed {
		return
	}
	if *body.AtMS > asset.durationMS {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeOverlapReviewInvalid, "播放位置超出了录音范围。")
		return
	}
	result, err := review(r.Context(), asset.tenant, recording.AnalysisInput{
		RecordingID: id, Source: asset.source, AudioOwner: asset.owner,
		StorageKey: asset.key, WAVBytes: asset.wavBytes, DurationMS: asset.durationMS,
	}, *body.AtMS)
	if err != nil {
		failure := recording.InferenceFailureNotice(err)
		status := http.StatusServiceUnavailable
		switch failure.Code {
		case recording.CodeOverlapReviewInvalid, recording.CodeInvalidAudio:
			status = http.StatusUnprocessableEntity
		case recording.CodeInvalidTranscript, recording.CodeInferenceFailed:
			status = http.StatusBadGateway
		}
		writeAudioError(w, r, status, failure.Code, failure.Message)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpresponse.WriteJSON(w, http.StatusOK, result)
}
