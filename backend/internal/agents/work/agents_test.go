package work

import (
	"slices"
	"testing"

	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

func TestUnifiedAgentAndSkillsRegistration(t *testing.T) {
	skills := Skills()
	if len(skills) < 2 {
		t.Fatalf("expected at least 2 skills (todo planner + note memory advisor), got %d", len(skills))
	}
	var hasNoteSkill bool
	for _, s := range skills {
		if s.Key == SkillKeyRecordingMemory {
			hasNoteSkill = true
			if !slices.Contains(s.AllowedObjects, domainrec.ObjectKey) || !slices.Contains(s.AllowedObjects, domainrec.PersonMemoryObject) {
				t.Fatalf("note memory skill must allow recording and person_memory objects: %v", s.AllowedObjects)
			}
		}
		if s.Key == SkillKeyTodoPlanner {
			if !slices.Contains(s.AllowedObjects, domaintodo.ObjectTodo) || !slices.Contains(s.AllowedObjects, domainrec.ActionItemObject) {
				t.Fatalf("todo planner skill must allow todo_item and action_item: %v", s.AllowedObjects)
			}
		}
	}
	if !hasNoteSkill {
		t.Fatalf("missing %s skill", SkillKeyRecordingMemory)
	}
	agents := All()
	if len(agents) != 1 || len(agents[0].SkillKeys) != 2 {
		t.Fatalf("expected unified agent with 2 skill keys, got %+v", agents)
	}
	entrypoints := Entrypoints()
	if len(entrypoints) != 1 || !slices.Contains(entrypoints[0].ContextContract.AllowedHintFields, "recording_id") {
		t.Fatalf("expected entrypoint with recording_id hint field, got %+v", entrypoints)
	}
}
