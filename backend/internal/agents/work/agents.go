// Package work registers the unified Personal Work & Memory Agent, its skills,
// and its workspace entrypoint spanning recordings, transcripts, person memories,
// synced contexts, and personal todos.
package work

import (
	agentsdk "github.com/domainry/domainry-agent-sdk"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

const (
	AgentKeyPersonalWork    = "praxis_work.personal_work_agent"
	SkillKeyTodoPlanner     = "praxis_work.todo_progression_planner"
	SkillKeyRecordingMemory = "praxis_work.recording_memory_advisor"
	EntrypointKeyMainWork   = "praxis_work.main_workspace"
)

func Skills() []agentsdk.SkillSchema {
	return []agentsdk.SkillSchema{
		{
			Key:         SkillKeyTodoPlanner,
			Version:     "1.0.0",
			Name:        "Personal Todo Progression Planner",
			Description: "Synthesizes synced work contexts, tasks from recordings, and personal todos to prioritize, unblock, and advance daily execution.",
			Instructions: "You are Praxis, a unified personal memory and work agent. " +
				"Synthesize active synced contexts, tasks from recordings, and current personal todos, highlight blockers and deadlines, " +
				"propose concrete next actions, and always ask for confirmation before high-impact external effects.",
			AllowedObjects: []string{
				domainctx.ObjectSource,
				domainctx.ObjectItem,
				domaintodo.ObjectTodo,
				domaintodo.ObjectProgressLog,
				domainrec.ActionItemObject,
				domainrec.CommitmentItemObject,
			},
			RunMode: "interactive",
		},
		{
			Key:         SkillKeyRecordingMemory,
			Version:     "1.0.0",
			Name:        "Cross-Recording Ask AI & Person Brief Advisor",
			Description: "Answers cross-recording questions with timestamped evidence and prepares 30-second pre-meeting briefs from contacts, person memories, and transcripts.",
			Instructions: "Use authoritative recordings, transcripts, recording summaries, contacts, and person memories to answer user questions. " +
				"Cite specific recording titles and timestamps whenever referencing what someone said. " +
				"When preparing a pre-meeting brief for a contact, summarize last discussed topics, open commitments/todos, and known communication preferences.",
			AllowedObjects: []string{
				domainrec.ObjectKey,
				domainrec.TranscriptObject,
				domainrec.RecordingSummaryObject,
				domainrec.ActionItemObject,
				domainrec.ContactObject,
				domainrec.PersonMemoryObject,
				domainrec.MemoryCandidateObject,
				domainrec.CommitmentItemObject,
				domainrec.OccasionObject,
				domaintodo.ObjectTodo,
			},
			RunMode: "interactive",
		},
	}
}

func All() []agentsdk.AgentSchema {
	return []agentsdk.AgentSchema{
		{
			Key:         AgentKeyPersonalWork,
			Version:     "1.0.0",
			Name:        "Praxis Personal Agent",
			Description: "Unified personal agent connecting real-world recordings, verified speaker memories, synced contexts, and todo progression.",
			Instructions: "Help the user recall cross-recording details with timestamps, prepare pre-meeting person briefs, and advance personal todos. " +
				"Keep recommendations concise, actionable, and grounded in authoritative Runtime records.",
			SkillKeys: []string{SkillKeyTodoPlanner, SkillKeyRecordingMemory},
			ExecutionLimits: agentsdk.AgentExecutionLimits{
				MaxSteps:       12,
				TimeoutSeconds: 120,
			},
		},
	}
}

func Entrypoints() []agentsdk.AgentEntrypointAssignment {
	return []agentsdk.AgentEntrypointAssignment{
		{
			ContractVersion: "v1",
			Key:             EntrypointKeyMainWork,
			AgentKey:        AgentKeyPersonalWork,
			RequiredPermissions: []string{
				domaintodo.PermissionTodoRead,
				domainctx.PermissionItemRead,
			},
			RoutePatterns: []string{"/", "/recordings", "/memories", "/contacts", "/todos", "/context"},
			ContextContract: agentsdk.GlobalAgentContextContract{
				ContractVersion:   "v1",
				AllowedHintFields: []string{"route", "recording_id", "contact_id", "todo_id", "context_id"},
				MaxSelectedRecord: 20,
				MaxContextBytes:   32768,
			},
			RoutingContract: agentsdk.AgentRoutingContract{
				ContractVersion:   "v1",
				AllowedRouteTypes: []string{"direct"},
			},
			Enabled: true,
		},
	}
}
