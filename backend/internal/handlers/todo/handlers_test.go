package todo

import (
	"context"
	"errors"
	"testing"

	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type fakeAdvanceCaps struct {
	todo     domaintodo.Todo
	logs     []domaintodo.ProgressLog
	notified int
}

func (f *fakeAdvanceCaps) GetTodoForUpdate(_ context.Context, id string) (domaintodo.Todo, bool, error) {
	if f.todo.ID != id {
		return domaintodo.Todo{}, false, nil
	}
	return f.todo, true, nil
}
func (f *fakeAdvanceCaps) SaveTodo(_ context.Context, item domaintodo.Todo) (domaintodo.Todo, error) {
	f.todo = item
	return item, nil
}
func (f *fakeAdvanceCaps) AppendProgressLog(_ context.Context, entry domaintodo.ProgressLog) (domaintodo.ProgressLog, error) {
	entry.ID = "log-1"
	f.logs = append(f.logs, entry)
	return entry, nil
}
func (f *fakeAdvanceCaps) EmitBlockedNotification(_ context.Context, _ domaintodo.Todo) error {
	f.notified++
	return nil
}

func TestAdvanceTodoEmitsBlockedNotification(t *testing.T) {
	caps := &fakeAdvanceCaps{
		todo: domaintodo.Todo{ID: "todo-1", Title: "Finalize agenda", Status: domaintodo.StatusInProgress, Priority: domaintodo.PriorityHigh},
	}

	if _, err := AdvanceTodo(context.Background(), caps, AdvanceTodoInput{
		TodoID:   "todo-1",
		ToStatus: domaintodo.StatusBlocked,
		Summary:  "Blocked",
	}); !errors.Is(err, domaintodo.ErrBlockerRequired) {
		t.Fatalf("expected blocker reason required, got %v", err)
	}

	out, err := AdvanceTodo(context.Background(), caps, AdvanceTodoInput{
		TodoID:        "todo-1",
		ToStatus:      domaintodo.StatusBlocked,
		ActorKind:     domaintodo.ActorWorkAgent,
		Summary:       "Waiting on speaker confirmation",
		BlockerReason: "Speaker has not replied",
	})
	if err != nil {
		t.Fatalf("expected advance to succeed, got %v", err)
	}
	if out.Todo.Status != domaintodo.StatusBlocked || caps.notified != 1 || len(caps.logs) != 1 {
		t.Fatalf("unexpected advance result: %+v notified=%d logs=%d", out, caps.notified, len(caps.logs))
	}
}
