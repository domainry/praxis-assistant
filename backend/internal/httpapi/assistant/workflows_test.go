package assistant

import (
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
)

func TestExtractMemoryCandidatesRuleBased(t *testing.T) {
	segments := []runtimeengine.Record{
		{ID: "seg-1", Fields: map[string]any{"speaker_label": "Kenji Sato", "text": "我们确认每席位价格底线是 120 美元。", "start_ms": int64(12000), "end_ms": int64(18000)}},
		{ID: "seg-2", Fields: map[string]any{"speaker_label": "Tiger", "text": "周五前我把正式报价单发给你。", "start_ms": int64(20000), "end_ms": int64(25000)}},
		{ID: "seg-3", Fields: map[string]any{"speaker_label": "Kenji Sato", "text": "我个人习惯先看结论再看细节。", "start_ms": int64(30000), "end_ms": int64(34000)}},
	}
	got := extractMemoryCandidatesRuleBased(segments)
	if len(got) != 3 {
		t.Fatalf("expected 3 memory candidates, got %d: %+v", len(got), got)
	}
	if got[0].Category != "decision" || got[1].Category != "commitment" || got[2].Category != "preference" {
		t.Fatalf("unexpected categories: %+v", got)
	}
	if got[0].Status != "candidate" || got[0].SegmentID != "seg-1" {
		t.Fatalf("expected candidate status with segment provenance: %+v", got[0])
	}
}

func TestExecutionReceiptStoreIdempotencyAndIsolation(t *testing.T) {
	store := newExecutionReceiptStore()
	rec := ExecutionReceipt{
		ReceiptID: "rcpt-1", IdempotencyKey: "k-1", ActionKind: "create_todo",
		Title: "发送报价单", Status: "executed", ExecutedBy: "work_agent",
	}
	store.Save("t1::u1", rec)
	if got, ok := store.GetByIdempotency("t1::u1", "k-1"); !ok || got.ReceiptID != "rcpt-1" {
		t.Fatalf("expected idempotency hit for t1::u1, got %+v ok=%v", got, ok)
	}
	if _, ok := store.GetByIdempotency("t1::u2", "k-1"); ok {
		t.Fatalf("expected cross-user idempotency isolation")
	}
}
