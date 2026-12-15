package recording

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type transcriptOriginRow struct {
	ID           string `json:"id"`
	StartMS      int64  `json:"start_ms"`
	EndMS        int64  `json:"end_ms"`
	Text         string `json:"text"`
	OriginalText string `json:"original_text,omitempty"`
	Speaker      string `json:"speaker_local_id,omitempty"`
	ModelSpeaker string `json:"model_speaker_local_id,omitempty"`
	Derived      bool   `json:"derived,omitempty"`
}

func mountTranscriptLayout(mux *http.ServeMux, engine runtimeengine.Engine) {
	mux.Handle("PUT /api/recordings/{id}/transcript/layout", middleware.RequirePermission(recording.EditTranscriptLayout, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input recording.TranscriptLayoutEdit
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeTranscriptLayoutInvalid, "转录合并或拆分信息无效。")
			return
		}
		request := recording.TranscriptLayoutRequest{RecordingID: r.PathValue("id"), Edit: input}
		invokeIdentifiedAction(w, r, engine, recording.EditTranscriptLayout, recording.ObjectKey, "", request, http.StatusOK, recording.CodeTranscriptLayoutInvalid)
	})))
	mux.Handle("GET /api/recordings/{id}/transcript/{segment}/origins", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		segment := r.PathValue("segment")
		if !recording.ValidReference(segment) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeTranscriptLayoutInvalid, "转录片段编号无效。")
			return
		}
		readRecordingCollection(w, r, engine, recording.ObjectKey, recording.TranscriptOriginsQuery,
			map[string]any{recording.FieldRecording: r.PathValue("id"), recording.FieldSegment: segment}, projectTranscriptOrigin)
	})))
}

func projectTranscriptOrigin(row map[string]any) transcriptOriginRow {
	id, _ := row[recording.FieldID].(string)
	text, _ := row[recording.FieldText].(string)
	original, _ := row[recording.FieldModelText].(string)
	if original == text {
		original = ""
	}
	speaker, _ := row[recording.FieldSpeakerLabel].(string)
	modelSpeaker, _ := row[recording.FieldOriginalSpeakerLabel].(string)
	derived, _ := row[recording.FieldDerived].(bool)
	return transcriptOriginRow{
		ID: id, StartMS: integer(row[recording.FieldStartMS]), EndMS: integer(row[recording.FieldEndMS]),
		Text: text, OriginalText: original, Speaker: speaker, ModelSpeaker: modelSpeaker, Derived: derived,
	}
}
