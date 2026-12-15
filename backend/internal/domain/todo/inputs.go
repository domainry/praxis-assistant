package todo

type CreateTodoInput struct {
	Title              string `json:"title"`
	Objective          string `json:"objective,omitempty"`
	Status             string `json:"status,omitempty"`
	Priority           string `json:"priority,omitempty"`
	ParentTodoID       string `json:"parent_todo_id,omitempty"`
	SourceContextID    string `json:"source_context_id,omitempty"`
	SourceRecordingID  string `json:"source_recording_id,omitempty"`
	SourceActionItemID string `json:"source_action_item_id,omitempty"`
	DueAt              int64  `json:"due_at,omitempty"`
	ActorKind          string `json:"actor_kind,omitempty"`
}

type AdvanceTodoInput struct {
	TodoID            string `json:"todo_id"`
	ToStatus          string `json:"to_status"`
	ActorKind         string `json:"actor_kind,omitempty"`
	Summary           string `json:"summary,omitempty"`
	BlockerReason     string `json:"blocker_reason,omitempty"`
	CompletionSummary string `json:"completion_summary,omitempty"`
}

type SweepOverdueInput struct {
	AsOfMs int64 `json:"as_of_ms,omitempty"`
}
