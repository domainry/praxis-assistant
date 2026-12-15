package recording

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domain "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type highlightDTO struct {
	ID        string `json:"id"`
	AtMS      int64  `json:"at_ms"`
	Note      string `json:"note"`
	CreatedAt int64  `json:"created_at"`
}

type createHighlightRequest struct {
	AtMS int64  `json:"at_ms"`
	Note string `json:"note"`
}

func mountHighlights(mux *http.ServeMux, engine runtimeengine.Engine) {
	mux.Handle("GET /api/recordings/{id}/highlights", middleware.RequirePermission(
		domain.HighlightRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listHighlights(w, r, engine) }),
	))
	mux.Handle("POST /api/recordings/{id}/highlights", middleware.RequirePermission(
		domain.HighlightCreate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { createHighlight(w, r, engine) }),
	))
	mux.Handle("DELETE /api/recordings/{id}/highlights/{highlightID}", middleware.RequirePermission(
		domain.HighlightDelete,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { deleteHighlight(w, r, engine) }),
	))
}

func listHighlights(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	recordingID := strings.TrimSpace(r.PathValue("id"))
	if recordingID == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "recorder.highlight_invalid", Message: "recording id is required"})
		return
	}
	page, err := engine.List(r.Context(), domain.HighlightObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 100),
		Filters:    map[string]any{domain.FieldRecording: recordingID},
		Sorts:      []runtimeengine.Sort{{Field: domain.FieldHighlightAtMS, Direction: "asc"}},
	})
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "recorder.highlight_list_failed", Message: "failed to list highlights", Cause: err})
		return
	}
	items := make([]highlightDTO, 0, len(page.Items))
	for _, rec := range page.Items {
		items = append(items, recordToHighlightDTO(rec))
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func createHighlight(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	recordingID := strings.TrimSpace(r.PathValue("id"))
	var req createHighlightRequest
	if recordingID == "" || json.NewDecoder(r.Body).Decode(&req) != nil || req.AtMS < 0 {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "recorder.highlight_invalid", Message: "invalid highlight payload"})
		return
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 200 {
		note = string([]rune(note)[:200])
	}
	created, err := engine.Create(r.Context(), domain.HighlightObject, map[string]any{
		domain.FieldRecording:     recordingID,
		domain.FieldHighlightAtMS: req.AtMS,
		domain.FieldHighlightNote: note,
	})
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "recorder.highlight_create_failed", Message: "failed to save highlight", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusCreated, recordToHighlightDTO(created))
}

func deleteHighlight(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	highlightID := strings.TrimSpace(r.PathValue("highlightID"))
	if highlightID == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "recorder.highlight_invalid", Message: "highlight id is required"})
		return
	}
	if err := engine.Delete(r.Context(), domain.HighlightObject, highlightID); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "recorder.highlight_delete_failed", Message: "failed to delete highlight", Cause: err})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func recordToHighlightDTO(rec runtimeengine.Record) highlightDTO {
	var atMS int64
	switch v := rec.Fields[domain.FieldHighlightAtMS].(type) {
	case int64:
		atMS = v
	case int:
		atMS = int64(v)
	case float64:
		atMS = int64(v)
	}
	note, _ := rec.Fields[domain.FieldHighlightNote].(string)
	return highlightDTO{
		ID:   rec.ID,
		AtMS: atMS,
		Note: note,
	}
}
