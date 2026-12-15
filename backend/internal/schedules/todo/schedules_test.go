package todo

import (
	"testing"

	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

func TestSchedulesUseUnifiedAdminRole(t *testing.T) {
	defs := All()
	if len(defs) != 1 {
		t.Fatalf("expected 1 schedule definition, got %d", len(defs))
	}
	if defs[0].Target.RunAsRole != "todo_scheduler_service" {
		t.Fatalf("expected RunAsRole todo_scheduler_service, got %q", defs[0].Target.RunAsRole)
	}
	if defs[0].Target.Operation != domaintodo.ActionSweepOverdue {
		t.Fatalf("unexpected operation %q", defs[0].Target.Operation)
	}
}
