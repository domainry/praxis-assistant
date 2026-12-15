package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type statefulEngine struct {
	runtimeengine.Engine
	mu      sync.Mutex
	seq     int
	records map[string][]runtimeengine.Record
}

func newStatefulEngine(seed map[string][]runtimeengine.Record) *statefulEngine {
	cp := map[string][]runtimeengine.Record{}
	for k, v := range seed {
		cp[k] = append([]runtimeengine.Record(nil), v...)
	}
	return &statefulEngine{records: cp}
}

func (e *statefulEngine) List(_ context.Context, objectKey string, query runtimeengine.Query) (runtimeengine.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []runtimeengine.Record
	for _, rec := range e.records[objectKey] {
		matched := true
		for fk, fv := range query.Filters {
			if fmt.Sprint(rec.Fields[fk]) != fmt.Sprint(fv) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, rec)
		}
	}
	return runtimeengine.Page{Items: out}, nil
}

func (e *statefulEngine) Get(_ context.Context, objectKey string, recordID string) (runtimeengine.Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, rec := range e.records[objectKey] {
		if rec.ID == recordID {
			return rec, nil
		}
	}
	return runtimeengine.Record{}, fmt.Errorf("not found: %s/%s", objectKey, recordID)
}

func (e *statefulEngine) Create(_ context.Context, objectKey string, payload any) (runtimeengine.Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seq++
	cp := map[string]any{}
	if fields, ok := payload.(map[string]any); ok {
		for k, v := range fields {
			cp[k] = v
		}
	}
	rec := runtimeengine.Record{ID: fmt.Sprintf("%s_%d", objectKey, e.seq), Fields: cp}
	e.records[objectKey] = append(e.records[objectKey], rec)
	return rec, nil
}

func (e *statefulEngine) Update(_ context.Context, objectKey string, recordID string, payload any) (runtimeengine.Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	items := e.records[objectKey]
	fields, _ := payload.(map[string]any)
	for i := range items {
		if items[i].ID == recordID {
			for k, v := range fields {
				items[i].Fields[k] = v
			}
			e.records[objectKey] = items
			return items[i], nil
		}
	}
	return runtimeengine.Record{}, fmt.Errorf("not found: %s/%s", objectKey, recordID)
}

func (e *statefulEngine) InvokeAction(_ context.Context, _ runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	return runtimeengine.ActionResult{Output: map[string]any{"id": "pm_confirmed_1"}}, nil
}

func TestExtractPersistMemoriesAndCommitmentsIdempotent(t *testing.T) {
	engine := newStatefulEngine(map[string][]runtimeengine.Record{
		domainrec.ObjectKey: {
			{ID: "rec-1", Fields: map[string]any{"title": "Kenji 季度评审", "status": "succeeded", "duration_ms": int64(60000)}},
		},
		domainrec.ContactObject: {
			{ID: "c-kenji", Fields: map[string]any{"name": "Kenji Sato", "notes": "偏好先看结论", "status": "active"}},
		},
		"speaker_assignment": {
			{ID: "sp-1", Fields: map[string]any{"recording": "rec-1", "speaker_label": "说话人 1", "contact": "c-kenji"}},
		},
		domainrec.TranscriptSegmentObject: {
			{ID: "seg-1", Fields: map[string]any{"recording": "rec-1", "speaker_label": "说话人 1", "start_ms": int64(10000), "end_ms": int64(15000), "text": "我周五前把正式报价单和 SLA 附件发给你确认。", "superseded": false}},
			{ID: "seg-old", Fields: map[string]any{"recording": "rec-1", "speaker_label": "说话人 1", "start_ms": int64(10000), "end_ms": int64(15000), "text": "我周五前把旧版报价单发给你。", "superseded": true}},
		},
	})

	cands1, commits1, err := extractAndPersistRecordingMemories(t.Context(), engine, nil, "rec-1")
	if err != nil {
		t.Fatalf("extract 1: %v", err)
	}
	if len(cands1) != 1 || len(commits1) != 1 {
		t.Fatalf("expected 1 candidate & 1 commitment (ignoring superseded), got cands=%d commits=%d", len(cands1), len(commits1))
	}
	if cands1[0].ContactID != "c-kenji" || commits1[0].ContactID != "c-kenji" {
		t.Fatalf("expected speaker_assignment to link c-kenji, got cand=%+v commit=%+v", cands1[0], commits1[0])
	}

	// Second run must deduplicate cleanly (still 1 record in store!)
	cands2, commits2, err := extractAndPersistRecordingMemories(t.Context(), engine, nil, "rec-1")
	if err != nil {
		t.Fatalf("extract 2: %v", err)
	}
	if len(cands2) != 1 || cands2[0].ID != cands1[0].ID || len(commits2) != 1 || commits2[0].ID != commits1[0].ID {
		t.Fatalf("expected idempotent deduplication, got cands2=%+v commits2=%+v", cands2, commits2)
	}

	// Verify 30-second Pre-Meeting Brief aggregates real data
	req := httptest.NewRequest(http.MethodGet, "/api/people/c-kenji/brief", nil)
	req.SetPathValue("id", "c-kenji")
	rec := httptest.NewRecorder()
	getPersonBriefHTTP(rec, req, engine)
	if rec.Code != http.StatusOK {
		t.Fatalf("brief status=%d body=%s", rec.Code, rec.Body.String())
	}
	var brief map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &brief); err != nil {
		t.Fatalf("decode brief: %v", err)
	}
	openCommits, _ := brief["open_commitments"].([]any)
	pendingCands, _ := brief["pending_candidates"].([]any)
	recentRecs, _ := brief["recent_recordings"].([]any)
	if len(openCommits) != 1 || len(pendingCands) != 1 || len(recentRecs) != 1 {
		t.Fatalf("unexpected brief aggregation: openCommits=%d pendingCands=%d recentRecs=%d", len(openCommits), len(pendingCands), len(recentRecs))
	}

	// Verify convert commitment to todo + mark fulfilled
	convReq := httptest.NewRequest(http.MethodPost, "/api/commitments/"+commits1[0].ID+"/convert-to-todo", nil)
	convReq.SetPathValue("id", commits1[0].ID)
	convRec := httptest.NewRecorder()
	convertCommitmentToTodoHTTP(convRec, convReq, engine)
	if convRec.Code != http.StatusCreated {
		t.Fatalf("convert status=%d body=%s", convRec.Code, convRec.Body.String())
	}
	if len(engine.records[domaintodo.ObjectTodo]) != 1 {
		t.Fatalf("expected 1 todo created from commitment")
	}

	updReq := httptest.NewRequest(http.MethodPatch, "/api/commitments/"+commits1[0].ID, bytes.NewBufferString(`{"status":"fulfilled"}`))
	updReq.SetPathValue("id", commits1[0].ID)
	updRec := httptest.NewRecorder()
	updateCommitmentHTTP(updRec, updReq, engine)
	if updRec.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", updRec.Code, updRec.Body.String())
	}
}
