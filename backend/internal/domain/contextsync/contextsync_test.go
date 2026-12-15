package contextsync

import (
	"errors"
	"testing"
)

func TestNewIngestedItemAndReplayMatch(t *testing.T) {
	item, err := NewIngestedItem(IngestDraft{
		SourceID:       "src-1",
		IdempotencyKey: "sync-100",
		Title:          "Follow up on Q4 budget sign-off",
		Summary:        "Finance asked for updated milestone dates before Friday.",
		Kind:           KindLead,
		Topic:          "budget",
		Priority:       PriorityHigh,
		SyncedAt:       1765710000000,
	})
	if err != nil {
		t.Fatalf("expected valid item, got %v", err)
	}
	if item.Status != StatusActive {
		t.Fatalf("expected active status, got %s", item.Status)
	}

	replay, err := NewIngestedItem(IngestDraft{
		SourceID:       "src-1",
		IdempotencyKey: "sync-100",
		Title:          "Follow up on Q4 budget sign-off",
		Summary:        "Finance asked for updated milestone dates before Friday.",
		Kind:           KindLead,
		Topic:          "budget",
		Priority:       PriorityHigh,
		SyncedAt:       1765710005000,
	})
	if err != nil {
		t.Fatalf("expected valid replay, got %v", err)
	}
	if !item.MatchesReplay(replay) {
		t.Fatalf("expected identical content to match replay")
	}

	mutated := replay
	mutated.Title = "Different title"
	if item.MatchesReplay(mutated) {
		t.Fatalf("expected changed title to fail replay match")
	}
}

func TestItemTransitionsAndConversion(t *testing.T) {
	item := Item{ID: "ctx-1", Status: StatusActive}
	converted, err := item.MarkConverted("todo-1")
	if err != nil {
		t.Fatalf("expected conversion to succeed, got %v", err)
	}
	if converted.Status != StatusProcessed || converted.LinkedTodoID != "todo-1" {
		t.Fatalf("unexpected converted state: %+v", converted)
	}
	if _, err := converted.MarkConverted("todo-2"); !errors.Is(err, ErrTransitionIllegal) {
		t.Fatalf("expected duplicate conversion to fail, got %v", err)
	}
	archived, err := converted.Transition(StatusArchived)
	if err != nil || archived.Status != StatusArchived {
		t.Fatalf("expected processed -> archived to succeed, got %+v err=%v", archived, err)
	}
	if _, err := archived.Transition(StatusActive); !errors.Is(err, ErrTransitionIllegal) {
		t.Fatalf("expected archived -> active to fail, got %v", err)
	}
}
