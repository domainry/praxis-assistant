package todo

import (
	"errors"
	"testing"
)

func TestNewTodoValidation(t *testing.T) {
	item, err := NewTodo(CreateDraft{
		Title:    "Prepare weekly review",
		Priority: PriorityHigh,
		DueAt:    1765800000000,
	})
	if err != nil {
		t.Fatalf("expected valid todo, got %v", err)
	}
	if item.Status != StatusInbox {
		t.Fatalf("expected default inbox status, got %s", item.Status)
	}
	if _, err := NewTodo(CreateDraft{Title: "   "}); !errors.Is(err, ErrTodoInvalid) {
		t.Fatalf("expected empty title to fail, got %v", err)
	}
	if _, err := NewTodo(CreateDraft{Title: "Already done", Status: StatusDone}); !errors.Is(err, ErrTodoInvalid) {
		t.Fatalf("expected terminal initial status to fail, got %v", err)
	}
}

func TestTodoAdvanceLifecycle(t *testing.T) {
	item := Todo{ID: "todo-1", Title: "Ship release", Status: StatusPlanned, Priority: PriorityHigh}

	if _, _, err := item.Advance(AdvanceRequest{
		ToStatus: StatusBlocked,
		Summary:  "Waiting for vendor",
		AtMs:     1765710000000,
	}); !errors.Is(err, ErrBlockerRequired) {
		t.Fatalf("expected blocker reason requirement, got %v", err)
	}

	blocked, log1, err := item.Advance(AdvanceRequest{
		ToStatus:      StatusBlocked,
		ActorKind:     ActorWorkAgent,
		Summary:       "Blocked on vendor sign-off",
		BlockerReason: "Vendor contract signature pending",
		AtMs:          1765710000000,
	})
	if err != nil {
		t.Fatalf("expected block transition to succeed, got %v", err)
	}
	if blocked.Status != StatusBlocked || blocked.BlockerReason == "" || log1.FromStatus != StatusPlanned || log1.ToStatus != StatusBlocked {
		t.Fatalf("unexpected blocked transition: todo=%+v log=%+v", blocked, log1)
	}

	done, log2, err := blocked.Advance(AdvanceRequest{
		ToStatus:          StatusDone,
		ActorKind:         ActorUser,
		Summary:           "Signed and published",
		CompletionSummary: "Contract signed and release completed",
		AtMs:              1765720000000,
	})
	if err != nil {
		t.Fatalf("expected done transition to succeed, got %v", err)
	}
	if done.Status != StatusDone || done.CompletedAt != 1765720000000 || done.BlockerReason != "" || log2.ToStatus != StatusDone {
		t.Fatalf("unexpected done state: todo=%+v log=%+v", done, log2)
	}

	if _, _, err := done.Advance(AdvanceRequest{
		ToStatus: StatusDone,
		Summary:  "Duplicate done",
		AtMs:     1765720001000,
	}); !errors.Is(err, ErrTransitionIllegal) {
		t.Fatalf("expected self transition to fail, got %v", err)
	}
}
