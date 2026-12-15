package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domain "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type highlightEngineStub struct {
	items []runtimeengine.Record
}

func (s *highlightEngineStub) List(context.Context, string, runtimeengine.Query) (runtimeengine.Page, error) {
	return runtimeengine.Page{Items: s.items}, nil
}
func (s *highlightEngineStub) ExecuteReadQuery(context.Context, string, runtimeengine.ReadQueryRequest) (runtimeengine.ReadQueryResult, error) {
	return runtimeengine.ReadQueryResult{}, nil
}
func (s *highlightEngineStub) Get(context.Context, string, string) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (s *highlightEngineStub) Create(_ context.Context, _ string, payload any) (runtimeengine.Record, error) {
	fields := payload.(map[string]any)
	rec := runtimeengine.Record{ID: "hl-1", Fields: fields}
	s.items = append(s.items, rec)
	return rec, nil
}
func (s *highlightEngineStub) Update(context.Context, string, string, any) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (s *highlightEngineStub) Delete(_ context.Context, _ string, id string) error {
	filtered := s.items[:0]
	for _, it := range s.items {
		if it.ID != id {
			filtered = append(filtered, it)
		}
	}
	s.items = filtered
	return nil
}
func (s *highlightEngineStub) InvokeAction(context.Context, runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	return runtimeengine.ActionResult{}, nil
}

func TestHighlightCloudCRUD(t *testing.T) {
	engine := &highlightEngineStub{}
	req := httptest.NewRequest(http.MethodPost, "/api/recordings/rec-1/highlights", bytes.NewBufferString(`{"at_ms":42000,"note":"关键决策"}`))
	req.SetPathValue("id", "rec-1")
	w := httptest.NewRecorder()
	createHighlight(w, req, engine)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", w.Code)
	}
	var created highlightDTO
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.ID != "hl-1" || created.AtMS != 42000 || created.Note != "关键决策" {
		t.Fatalf("unexpected created dto: %+v", created)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/recordings/rec-1/highlights", nil)
	listReq.SetPathValue("id", "rec-1")
	lw := httptest.NewRecorder()
	listHighlights(lw, listReq, engine)
	if lw.Code != http.StatusOK || !bytes.Contains(lw.Body.Bytes(), []byte(`"at_ms":42000`)) {
		t.Fatalf("unexpected list response: %d %s", lw.Code, lw.Body.String())
	}
	if engine.items[0].Fields[domain.FieldRecording] != "rec-1" {
		t.Fatalf("expected recording relation rec-1")
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/recordings/rec-1/highlights/hl-1", nil)
	delReq.SetPathValue("id", "rec-1")
	delReq.SetPathValue("highlightID", "hl-1")
	dw := httptest.NewRecorder()
	deleteHighlight(dw, delReq, engine)
	if dw.Code != http.StatusNoContent || len(engine.items) != 0 {
		t.Fatalf("expected deleted, got code=%d remaining=%d", dw.Code, len(engine.items))
	}
}
