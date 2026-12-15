// Package todo owns the pure domain model, state machine, invariants, and
// semantic identities for personal todos and their progression logs.
package todo

import (
	"errors"
	"strings"
)

const (
	ObjectTodo        = "todo_item"
	ObjectProgressLog = "todo_progress_log"

	FieldTitle             = "title"
	FieldObjective         = "objective"
	FieldStatus            = "status"
	FieldPriority          = "priority"
	FieldParentTodo        = "parent_todo"
	FieldSourceContext     = "source_context"
	FieldSourceRecording   = "source_recording"
	FieldSourceActionItem  = "source_action_item"
	FieldBlockerReason     = "blocker_reason"
	FieldDueAt             = "due_at"
	FieldCompletedAt       = "completed_at"
	FieldCompletionSummary = "completion_summary"

	FieldLogTodo       = "todo"
	FieldLogActorKind  = "actor_kind"
	FieldLogFromStatus = "from_status"
	FieldLogToStatus   = "to_status"
	FieldLogSummary    = "summary"
	FieldLogRecordedAt = "recorded_at"

	StatusInbox      = "inbox"
	StatusPlanned    = "planned"
	StatusInProgress = "in_progress"
	StatusBlocked    = "blocked"
	StatusDone       = "done"
	StatusCancelled  = "cancelled"

	PriorityUrgent = "urgent"
	PriorityHigh   = "high"
	PriorityNormal = "normal"
	PriorityLow    = "low"

	ActorUser      = "user"
	ActorWorkAgent = "work_agent"
	ActorTool      = "tool"
	ActorScheduler = "scheduler"

	PermissionTodoRead   = "todo_item.read"
	PermissionTodoCreate = "todo_item.create"
	PermissionTodoUpdate = "todo_item.update"
	PermissionTodoDelete = "todo_item.delete"
	PermissionLogRead    = "todo_progress_log.read"

	ActionCreateTodo  = "todo_item.create_personal"
	ActionAdvanceTodo = "todo_item.advance"
	ActionSweepOverdue = "todo_item.sweep_overdue"

	AuditTodoCreated  = "praxis_work.todo_item.created"
	AuditTodoAdvanced = "praxis_work.todo_item.advanced"
	AuditOverdueSwept = "praxis_work.todo_item.overdue_swept"

	ReportStatusSummary           = "todo.status_summary"
	PermissionReportStatusSummary = "report.todo.status_summary.read"

	NotificationEventBlocked = "praxis_work.todo.blocked"
	NotificationEventOverdue = "praxis_work.todo.overdue"
	HandlerRevision          = "v1"

	ErrCodeTodoNotFound      = "praxis_work.todo_item.not_found"
	ErrCodeTodoInvalid       = "praxis_work.todo_item.invalid"
	ErrCodeTransitionIllegal = "praxis_work.todo_item.transition_illegal"
	ErrCodeBlockerRequired   = "praxis_work.todo_item.blocker_reason_required"
)

var (
	ErrTodoNotFound      = errors.New("todo item not found")
	ErrTodoInvalid       = errors.New("todo item input is invalid")
	ErrTransitionIllegal = errors.New("todo status transition is not allowed")
	ErrBlockerRequired   = errors.New("blocker reason is required when marking a todo blocked")
)

type Todo struct {
	ID                string
	OwnerID           string
	Title             string
	Objective         string
	Status            string
	Priority          string
	ParentTodoID       string
	SourceContextID    string
	SourceRecordingID  string
	SourceActionItemID string
	BlockerReason      string
	DueAt             int64
	CompletedAt       int64
	CompletionSummary string
	CreatedAt         int64
	UpdatedAt         int64
}

type ProgressLog struct {
	ID         string
	TodoID     string
	ActorKind  string
	FromStatus string
	ToStatus   string
	Summary    string
	RecordedAt int64
}

type CreateDraft struct {
	Title           string
	Objective       string
	Status          string
	Priority        string
	ParentTodoID       string
	SourceContextID    string
	SourceRecordingID  string
	SourceActionItemID string
	DueAt              int64
}

type AdvanceRequest struct {
	ToStatus          string
	ActorKind         string
	Summary           string
	BlockerReason     string
	CompletionSummary string
	AtMs              int64
}

func IsValidStatus(status string) bool {
	switch status {
	case StatusInbox, StatusPlanned, StatusInProgress, StatusBlocked, StatusDone, StatusCancelled:
		return true
	default:
		return false
	}
}

func IsValidPriority(priority string) bool {
	switch priority {
	case PriorityUrgent, PriorityHigh, PriorityNormal, PriorityLow:
		return true
	default:
		return false
	}
}

func IsValidActorKind(actorKind string) bool {
	switch actorKind {
	case ActorUser, ActorWorkAgent, ActorTool, ActorScheduler:
		return true
	default:
		return false
	}
}

func (d CreateDraft) HasValidTitleAndDue() bool {
	return d.Title != "" && d.DueAt >= 0
}

func (d CreateDraft) HasValidInitialStatus() bool {
	return d.Status == StatusInbox || d.Status == StatusPlanned || d.Status == StatusInProgress
}

func (d CreateDraft) HasValidPriority() bool {
	return IsValidPriority(d.Priority)
}

func NewTodo(draft CreateDraft) (Todo, error) {
	draft.Title = strings.TrimSpace(draft.Title)
	draft.Objective = strings.TrimSpace(draft.Objective)
	if draft.Status == "" {
		draft.Status = StatusInbox
	}
	if draft.Priority == "" {
		draft.Priority = PriorityNormal
	}
	if !draft.HasValidTitleAndDue() || !draft.HasValidInitialStatus() || !draft.HasValidPriority() {
		return Todo{}, ErrTodoInvalid
	}
	return Todo{
		Title:           draft.Title,
		Objective:       draft.Objective,
		Status:          draft.Status,
		Priority:        draft.Priority,
		ParentTodoID:       strings.TrimSpace(draft.ParentTodoID),
		SourceContextID:    strings.TrimSpace(draft.SourceContextID),
		SourceRecordingID:  strings.TrimSpace(draft.SourceRecordingID),
		SourceActionItemID: strings.TrimSpace(draft.SourceActionItemID),
		DueAt:              draft.DueAt,
	}, nil
}

func IsValidInitialStatus(status string) bool {
	return status == StatusInbox || status == StatusPlanned || status == StatusInProgress
}

func (t Todo) IsTerminal() bool {
	return t.Status == StatusDone || t.Status == StatusCancelled
}

func (t Todo) CanTransitionTo(target string) bool {
	if !IsValidStatus(target) || t.Status == target {
		return false
	}
	if t.IsTerminal() {
		return target == StatusPlanned || target == StatusInProgress
	}
	return true
}

func (t Todo) Advance(req AdvanceRequest) (Todo, ProgressLog, error) {
	summary := strings.TrimSpace(req.Summary)
	if req.ActorKind == "" {
		req.ActorKind = ActorUser
	}
	if summary == "" || req.AtMs <= 0 || !IsValidActorKind(req.ActorKind) {
		return Todo{}, ProgressLog{}, ErrTodoInvalid
	}
	if !t.CanTransitionTo(req.ToStatus) {
		return Todo{}, ProgressLog{}, ErrTransitionIllegal
	}
	blocker := strings.TrimSpace(req.BlockerReason)
	if req.ToStatus == StatusBlocked && blocker == "" {
		return Todo{}, ProgressLog{}, ErrBlockerRequired
	}
	fromStatus := t.Status
	t.Status = req.ToStatus
	if req.ToStatus == StatusBlocked {
		t.BlockerReason = blocker
	} else {
		t.BlockerReason = ""
	}
	if req.ToStatus == StatusDone {
		t.CompletedAt = req.AtMs
		completionSummary := strings.TrimSpace(req.CompletionSummary)
		if completionSummary == "" {
			completionSummary = summary
		}
		t.CompletionSummary = completionSummary
	} else if fromStatus == StatusDone {
		t.CompletedAt = 0
		t.CompletionSummary = ""
	}
	logEntry := ProgressLog{
		TodoID:     t.ID,
		ActorKind:  req.ActorKind,
		FromStatus: fromStatus,
		ToStatus:   req.ToStatus,
		Summary:    summary,
		RecordedAt: req.AtMs,
	}
	return t, logEntry, nil
}
