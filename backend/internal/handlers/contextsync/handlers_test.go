package contextsync

import (
	"context"
	"errors"
	"testing"

	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type fakeIngestCaps struct {
	sources  map[string]domainctx.Source
	byKey    map[string]domainctx.Item
	touched  int
	created  int
}

func (f *fakeIngestCaps) FindSourceByKey(_ context.Context, key string) (domainctx.Source, bool, error) {
	s, ok := f.sources[key]
	return s, ok, nil
}
func (f *fakeIngestCaps) FindContextByIdempotencyKey(_ context.Context, key string) (domainctx.Item, bool, error) {
	item, ok := f.byKey[key]
	return item, ok, nil
}
func (f *fakeIngestCaps) CreateContext(_ context.Context, item domainctx.Item) (domainctx.Item, error) {
	f.created++
	item.ID = "ctx-created-1"
	f.byKey[item.IdempotencyKey] = item
	return item, nil
}
func (f *fakeIngestCaps) TouchSourceSyncedAt(_ context.Context, source domainctx.Source) error {
	f.touched++
	f.sources[source.SourceKey] = source
	return nil
}

func TestIngestContextIdempotencyAndConflict(t *testing.T) {
	caps := &fakeIngestCaps{
		sources: map[string]domainctx.Source{
			"agent-1": {ID: "src-1", SourceKey: "agent-1", Name: "Research Agent", Status: domainctx.SourceStatusActive},
		},
		byKey: map[string]domainctx.Item{},
	}

	first, err := IngestContext(context.Background(), caps, IngestContextInput{
		SourceKey:      "agent-1",
		IdempotencyKey: "k-1",
		Title:          "Prepare Q4 review",
		Summary:        "Needs metrics summary",
		Kind:           domainctx.KindLead,
		Priority:       domainctx.PriorityHigh,
	})
	if err != nil || first.Replayed || caps.created != 1 || caps.touched != 1 {
		t.Fatalf("unexpected first ingest: out=%+v err=%v created=%d touched=%d", first, err, caps.created, caps.touched)
	}

	replay, err := IngestContext(context.Background(), caps, IngestContextInput{
		SourceKey:      "agent-1",
		IdempotencyKey: "k-1",
		Title:          "Prepare Q4 review",
		Summary:        "Needs metrics summary",
		Kind:           domainctx.KindLead,
		Priority:       domainctx.PriorityHigh,
	})
	if err != nil || !replay.Replayed || caps.created != 1 {
		t.Fatalf("expected idempotent replay: out=%+v err=%v", replay, err)
	}

	_, err = IngestContext(context.Background(), caps, IngestContextInput{
		SourceKey:      "agent-1",
		IdempotencyKey: "k-1",
		Title:          "Changed title",
		Summary:        "Needs metrics summary",
		Kind:           domainctx.KindLead,
		Priority:       domainctx.PriorityHigh,
	})
	if !errors.Is(err, domainctx.ErrIdempotencyConflict) {
		t.Fatalf("expected idempotency conflict, got %v", err)
	}
}

type fakeConvertCaps struct {
	item domainctx.Item
	logs []domaintodo.ProgressLog
}

func (f *fakeConvertCaps) GetContextForUpdate(_ context.Context, id string) (domainctx.Item, bool, error) {
	if f.item.ID != id {
		return domainctx.Item{}, false, nil
	}
	return f.item, true, nil
}
func (f *fakeConvertCaps) CreateTodo(_ context.Context, item domaintodo.Todo) (domaintodo.Todo, error) {
	item.ID = "todo-99"
	return item, nil
}
func (f *fakeConvertCaps) AppendProgressLog(_ context.Context, entry domaintodo.ProgressLog) error {
	f.logs = append(f.logs, entry)
	return nil
}
func (f *fakeConvertCaps) SaveContext(_ context.Context, item domainctx.Item) (domainctx.Item, error) {
	f.item = item
	return item, nil
}

func TestConvertContextToTodoAtomic(t *testing.T) {
	caps := &fakeConvertCaps{
		item: domainctx.Item{
			ID:       "ctx-1",
			Title:    "Confirm hotel booking",
			Summary:  "Travel agent flagged unconfirmed reservation",
			Priority: domainctx.PriorityUrgent,
			Status:   domainctx.StatusActive,
		},
	}
	out, err := ConvertContextToTodo(context.Background(), caps, ConvertContextToTodoInput{ContextID: "ctx-1"})
	if err != nil {
		t.Fatalf("expected convert to succeed, got %v", err)
	}
	if out.Todo.ID != "todo-99" || out.Context.Status != domainctx.StatusProcessed || out.Context.LinkedTodoID != "todo-99" || len(caps.logs) != 1 {
		t.Fatalf("unexpected convert output: %+v logs=%d", out, len(caps.logs))
	}
}
