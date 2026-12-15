package contextsync

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
)

type webhookStubEngine struct {
	runtimeengine.Engine
	sources    []runtimeengine.Record
	lastAction runtimeengine.ActionRequest
}

func (e *webhookStubEngine) List(_ context.Context, objectKey string, _ runtimeengine.Query) (runtimeengine.Page, error) {
	if objectKey == domainctx.ObjectSource {
		return runtimeengine.Page{Items: e.sources}, nil
	}
	return runtimeengine.Page{}, nil
}

func (e *webhookStubEngine) Create(_ context.Context, objectKey string, payload any) (runtimeengine.Record, error) {
	fields, _ := payload.(map[string]any)
	rec := runtimeengine.Record{ID: "src_auto_1", Fields: fields}
	if objectKey == domainctx.ObjectSource {
		e.sources = append(e.sources, rec)
	}
	return rec, nil
}

func (e *webhookStubEngine) Update(_ context.Context, _ string, id string, payload any) (runtimeengine.Record, error) {
	fields, _ := payload.(map[string]any)
	return runtimeengine.Record{ID: id, Fields: fields}, nil
}

func (e *webhookStubEngine) InvokeAction(_ context.Context, req runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	e.lastAction = req
	return runtimeengine.ActionResult{Output: map[string]any{"id": "ctx_evt_1", "created": true}}, nil
}

func TestWebhookEventBridgeEmailAndCalendarCancelIdempotent(t *testing.T) {
	engine := &webhookStubEngine{}
	hub := newTenantStreamHub()

	// 1. Gmail webhook event with raw RFC822 payload
	body := `{"provider":"gmail","event_id":"msg-9001","event_type":"email.received","raw_rfc822":"From: kenji@tokyo.co.jp\nSubject: SLA 补充条款确认\n\n法务已通过日本数据驻留条款，请今天发正式报价单。"}`
	req := httptest.NewRequest(http.MethodPost, "/api/contexts/events/webhook", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	ingestWebhookEventHTTP(rec, req, engine, hub)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	if engine.lastAction.ActionKey != domainctx.ActionIngestContext {
		t.Fatalf("expected context_item.ingest action, got %s", engine.lastAction.ActionKey)
	}
	in := engine.lastAction.Input.(domainctx.IngestContextInput)
	if in.IdempotencyKey != "evt:gmail:msg-9001" {
		t.Fatalf("unexpected idempotency_key: %v", in.IdempotencyKey)
	}
	if !strings.Contains(in.Title, "SLA 补充条款确认") {
		t.Fatalf("expected parsed RFC822 subject, got %v", in.Title)
	}

	// 2. Calendar cancellation event via raw ICS
	icsBody := `{"provider":"google_calendar","event_type":"calendar.cancelled","raw_ics":"BEGIN:VEVENT\nUID:cal-42\nSTATUS:CANCELLED\nSUMMARY:东京客户周会\nDESCRIPTION:改期到下周二\nEND:VEVENT"}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/contexts/events/webhook", bytes.NewBufferString(icsBody))
	rec2 := httptest.NewRecorder()
	ingestWebhookEventHTTP(rec2, req2, engine, hub)
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for calendar cancel, got %d: %s", rec2.Code, rec2.Body.String())
	}
	in2 := engine.lastAction.Input.(domainctx.IngestContextInput)
	if !strings.Contains(in2.Title, "【已取消】东京客户周会") {
		t.Fatalf("expected cancelled prefix, got %v", in2.Title)
	}

	// 3. Active-session on-demand sync reports zero per-user timers
	syncReq := httptest.NewRequest(http.MethodPost, "/api/contexts/sync/active", bytes.NewBufferString(`{}`))
	syncRec := httptest.NewRecorder()
	syncActiveSessionHTTP(syncRec, syncReq, engine, hub)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", syncRec.Code)
	}
	var syncOut map[string]any
	_ = json.Unmarshal(syncRec.Body.Bytes(), &syncOut)
	if syncOut["per_user_timers"] != float64(0) {
		t.Fatalf("expected per_user_timers=0, got %+v", syncOut)
	}
}
