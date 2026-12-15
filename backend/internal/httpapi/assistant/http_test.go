package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type stubEngine struct {
	records map[string][]runtimeengine.Record
	listErr error
}

func (s stubEngine) List(_ context.Context, objectKey string, query runtimeengine.Query) (runtimeengine.Page, error) {
	if s.listErr != nil {
		return runtimeengine.Page{}, s.listErr
	}
	var matched []runtimeengine.Record
	for _, rec := range s.records[objectKey] {
		filterMatch := true
		for k, v := range query.Filters {
			if asString(rec.Fields[k]) != asString(v) {
				filterMatch = false
				break
			}
		}
		if !filterMatch {
			continue
		}
		if query.Search == "" {
			matched = append(matched, rec)
			continue
		}
		for _, field := range query.SearchFields {
			if strings.Contains(asString(rec.Fields[field]), query.Search) {
				matched = append(matched, rec)
				break
			}
		}
	}
	return runtimeengine.Page{Items: matched}, nil
}

func (s stubEngine) ExecuteReadQuery(context.Context, string, runtimeengine.ReadQueryRequest) (runtimeengine.ReadQueryResult, error) {
	return runtimeengine.ReadQueryResult{}, nil
}

func (s stubEngine) Get(_ context.Context, objectKey, id string) (runtimeengine.Record, error) {
	for _, rec := range s.records[objectKey] {
		if rec.ID == id {
			return rec, nil
		}
	}
	return runtimeengine.Record{ID: id}, nil
}

func (s stubEngine) Create(context.Context, string, any) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (s stubEngine) Update(context.Context, string, string, any) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (s stubEngine) Delete(context.Context, string, string) error { return nil }
func (s stubEngine) InvokeAction(context.Context, runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	return runtimeengine.ActionResult{}, nil
}

func TestAskCrossNoteReturnsTimestampCitations(t *testing.T) {
	engine := stubEngine{
		records: map[string][]runtimeengine.Record{
			domainrec.ObjectKey: {
				{ID: "rec-1", Fields: map[string]any{"title": "日本客户报价沟通"}},
			},
			domainrec.TranscriptSegmentObject: {
				{ID: "seg-1", Fields: map[string]any{"recording": "rec-1", "text": "价格底线是每席位 120 美元", "start_ms": int64(252000)}},
			},
			domaintodo.ObjectTodo: {
				{ID: "todo-1", Fields: map[string]any{"title": "发报价方案给 Kenji", "objective": "确认价格底线", "status": "in_progress", "source_recording": "rec-1"}},
			},
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/assistant/ask", bytes.NewBufferString(`{"question":"日本客户的价格底线是多少？"}`))
	rec := httptest.NewRecorder()
	ask(rec, req, engine, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp askResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.AnswerSource != "retrieval" {
		t.Fatalf("expected retrieval source without LLM, got %q", resp.AnswerSource)
	}
	if resp.MatchedCounts.Transcripts != 1 || resp.MatchedCounts.Todos != 1 {
		t.Fatalf("unexpected matched counts: %+v", resp.MatchedCounts)
	}
	if !strings.Contains(resp.Answer, "04:12") || !strings.Contains(resp.Answer, "120 美元") {
		t.Fatalf("expected timestamped answer, got %q", resp.Answer)
	}
	if len(resp.Citations) < 2 || resp.Citations[0].RecordingID != "rec-1" || resp.Citations[0].StartMS != 252000 {
		t.Fatalf("expected recording citation with start_ms 252000, got %+v", resp.Citations)
	}

	// Verify LLM synthesis path when answerFn is provided
	llmReq := httptest.NewRequest(http.MethodPost, "/api/assistant/ask", bytes.NewBufferString(`{"question":"日本客户的价格底线是多少？"}`))
	llmRec := httptest.NewRecorder()
	ask(llmRec, llmReq, engine, func(_ context.Context, _ string, evidence string) (string, error) {
		if !strings.Contains(evidence, "04:12") {
			t.Fatalf("expected timestamped evidence passed to LLM, got %q", evidence)
		}
		return "根据 [日本客户报价沟通 · 04:12]，价格底线为每席位 120 美元，且已有待办跟进中。", nil
	})
	var llmResp askResponse
	if err := json.Unmarshal(llmRec.Body.Bytes(), &llmResp); err != nil {
		t.Fatalf("decode llm response: %v", err)
	}
	if llmResp.AnswerSource != "llm" || !strings.Contains(llmResp.Answer, "每席位 120 美元") {
		t.Fatalf("expected llm synthesis response, got %+v", llmResp)
	}
}

func TestAskBlockedTodosWithoutKeywordInTitleM02(t *testing.T) {
	engine := stubEngine{
		records: map[string][]runtimeengine.Record{
			domaintodo.ObjectTodo: {
				{ID: "todo-blocked", Fields: map[string]any{"title": "周五前发送东京大客户正式报价单", "status": "blocked", "blocker_reason": "等待法务确认日本数据驻留附件条款"}},
				{ID: "todo-active", Fields: map[string]any{"title": "准备产品周会材料", "status": "in_progress"}},
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/assistant/ask", bytes.NewBufferString(`{"question":"我有哪些待办被阻塞了？"}`))
	rec := httptest.NewRecorder()
	ask(rec, req, engine, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp askResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.MatchedCounts.Todos != 1 || len(resp.Citations) != 1 || resp.Citations[0].ID != "todo-blocked" {
		t.Fatalf("expected only todo-blocked, got counts=%+v citations=%+v", resp.MatchedCounts, resp.Citations)
	}
}

func TestAskSeparatesContactProfileFromConfirmedMemoryM02(t *testing.T) {
	engine := stubEngine{
		records: map[string][]runtimeengine.Record{
			domainrec.ContactObject: {
				{ID: "c-kenji", Fields: map[string]any{"name": "Kenji Sato", "notes": "东京企业大客户 VP，关注 SLA 与合规", "status": "active"}},
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/assistant/ask", bytes.NewBufferString(`{"question":"Kenji SLA 报价进展"}`))
	rec := httptest.NewRecorder()
	ask(rec, req, engine, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp askResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.MatchedCounts.Memories != 0 {
		t.Fatalf("contact-only query must NOT report confirmed memories, got %d", resp.MatchedCounts.Memories)
	}
	if resp.MatchedCounts.Contacts != 1 || resp.Citations[0].Kind != "contact" {
		t.Fatalf("expected 1 contact citation, got counts=%+v citations=%+v", resp.MatchedCounts, resp.Citations)
	}
}

func TestAskAllSourcesFailedReturns503K06(t *testing.T) {
	engine := stubEngine{listErr: errors.New("db unavailable")}
	req := httptest.NewRequest(http.MethodPost, "/api/assistant/ask", bytes.NewBufferString(`{"question":"Kenji 报价"}`))
	rec := httptest.NewRecorder()
	ask(rec, req, engine, nil, nil, nil, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when all sources fail, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAskStreamFiltersSupersededTranscriptSegmentsK04(t *testing.T) {
	engine := stubEngine{
		records: map[string][]runtimeengine.Record{
			domainrec.ObjectKey: {
				{ID: "rec-1", Fields: map[string]any{"title": "日本客户报价沟通", "status": "succeeded"}},
			},
			domainrec.TranscriptSegmentObject: {
				{ID: "seg-old", Fields: map[string]any{"recording": "rec-1", "start_ms": int64(1000), "end_ms": int64(2000), "text": "旧版错误报价 999 美元", "superseded": true}},
				{ID: "seg-new", Fields: map[string]any{"recording": "rec-1", "start_ms": int64(1000), "end_ms": int64(2000), "text": "新版确认报价 120 美元", "superseded": false}},
			},
		},
	}
	turnCount := 0
	streamFn := func(_ context.Context, _ string, _ []map[string]any, _ []map[string]any, onDelta func(string)) (ChatTurnResult, error) {
		turnCount++
		if turnCount == 1 {
			return ChatTurnResult{
				ToolCalls: []ToolCall{{ID: "tc-1", Name: "search_recordings", Arguments: `{"query":"报价"}`}},
			}, nil
		}
		onDelta("已检索到新版报价。")
		return ChatTurnResult{Content: "已检索到新版报价。"}, nil
	}

	var events []map[string]any
	err := runAgenticAskStream(t.Context(), engine, streamFn, nil, nil, askRequest{Question: "报价是多少"}, func(ev map[string]any) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("runAgenticAskStream: %v", err)
	}
	var doneEvent map[string]any
	for _, ev := range events {
		if ev["type"] == "done" {
			doneEvent = ev
		}
	}
	if doneEvent == nil {
		t.Fatalf("expected done event, got %+v", events)
	}
	citations, _ := doneEvent["citations"].([]citationDTO)
	if len(citations) != 1 || citations[0].ID != "seg-new" {
		t.Fatalf("expected only non-superseded seg-new citation, got %+v", citations)
	}
}

func TestAskStreamAllSourcesFailedEmitsErrorNotDoneK06(t *testing.T) {
	engine := stubEngine{listErr: errors.New("sqlite locked")}
	turnCount := 0
	streamFn := func(_ context.Context, _ string, _ []map[string]any, _ []map[string]any, _ func(string)) (ChatTurnResult, error) {
		turnCount++
		if turnCount == 1 {
			return ChatTurnResult{
				ToolCalls: []ToolCall{{ID: "tc-1", Name: "search_recordings", Arguments: `{"query":"报价"}`}},
			}, nil
		}
		return ChatTurnResult{Content: "看似正常完成"}, nil
	}

	var events []map[string]any
	err := runAgenticAskStream(t.Context(), engine, streamFn, nil, nil, askRequest{Question: "报价是多少"}, func(ev map[string]any) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("unexpected error return: %v", err)
	}
	sawError := false
	sawDone := false
	for _, ev := range events {
		if ev["type"] == "error" {
			sawError = true
		}
		if ev["type"] == "done" {
			sawDone = true
		}
	}
	if !sawError || sawDone {
		t.Fatalf("expected error event and NO done event when all queried sources fail, got events=%+v", events)
	}
}
