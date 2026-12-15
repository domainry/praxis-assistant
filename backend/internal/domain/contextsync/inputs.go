package contextsync

type IngestContextInput struct {
	SourceKey      string `json:"source_key"`
	IdempotencyKey string `json:"event_key"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	Kind           string `json:"kind,omitempty"`
	Topic          string `json:"topic,omitempty"`
	Priority       string `json:"priority,omitempty"`
	ExpiresAt      int64  `json:"expires_at,omitempty"`
}

type UpdateContextStatusInput struct {
	ContextID string `json:"context_id"`
	Status    string `json:"status"`
}

type ConvertContextToTodoInput struct {
	ContextID string `json:"context_id"`
	Title     string `json:"title,omitempty"`
	Objective string `json:"objective,omitempty"`
	Priority  string `json:"priority,omitempty"`
	DueAt     int64  `json:"due_at,omitempty"`
}
