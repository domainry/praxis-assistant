// Package todo implements application use cases for personal todo creation,
// status progression, and scheduled overdue sweeps.
package todo

import (
	"context"
	"strings"
	"time"

	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type CreateTodoInput = domaintodo.CreateTodoInput

type CreateTodoOutput struct {
	Todo domaintodo.Todo `json:"todo"`
}

type CreateTodoCapabilities interface {
	FindTodoBySourceActionItem(ctx context.Context, actionItemID string) (domaintodo.Todo, bool, error)
	CreateTodo(ctx context.Context, todo domaintodo.Todo) (domaintodo.Todo, error)
	AppendProgressLog(ctx context.Context, entry domaintodo.ProgressLog) error
}

func CreateTodo(ctx context.Context, caps CreateTodoCapabilities, input CreateTodoInput) (CreateTodoOutput, error) {
	if actionItemID := strings.TrimSpace(input.SourceActionItemID); actionItemID != "" {
		existing, found, err := caps.FindTodoBySourceActionItem(ctx, actionItemID)
		if err != nil {
			return CreateTodoOutput{}, err
		}
		if found {
			return CreateTodoOutput{Todo: existing}, nil
		}
	}
	draft, err := domaintodo.NewTodo(domaintodo.CreateDraft{
		Title:           input.Title,
		Objective:       input.Objective,
		Status:          input.Status,
		Priority:        input.Priority,
		ParentTodoID:       input.ParentTodoID,
		SourceContextID:    input.SourceContextID,
		SourceRecordingID:  input.SourceRecordingID,
		SourceActionItemID: input.SourceActionItemID,
		DueAt:              input.DueAt,
	})
	if err != nil {
		return CreateTodoOutput{}, err
	}
	created, err := caps.CreateTodo(ctx, draft)
	if err != nil {
		return CreateTodoOutput{}, err
	}
	actorKind := strings.TrimSpace(input.ActorKind)
	if actorKind == "" {
		actorKind = domaintodo.ActorUser
	}
	if !domaintodo.IsValidActorKind(actorKind) {
		return CreateTodoOutput{}, domaintodo.ErrTodoInvalid
	}
	if err := caps.AppendProgressLog(ctx, domaintodo.ProgressLog{
		TodoID:     created.ID,
		ActorKind:  actorKind,
		FromStatus: domaintodo.StatusInbox,
		ToStatus:   created.Status,
		Summary:    "Created todo: " + created.Title,
		RecordedAt: time.Now().UTC().UnixMilli(),
	}); err != nil {
		return CreateTodoOutput{}, err
	}
	return CreateTodoOutput{Todo: created}, nil
}

type AdvanceTodoInput = domaintodo.AdvanceTodoInput

type AdvanceTodoOutput struct {
	Todo domaintodo.Todo        `json:"todo"`
	Log  domaintodo.ProgressLog `json:"log"`
}

type AdvanceTodoCapabilities interface {
	GetTodoForUpdate(ctx context.Context, id string) (domaintodo.Todo, bool, error)
	SaveTodo(ctx context.Context, todo domaintodo.Todo) (domaintodo.Todo, error)
	AppendProgressLog(ctx context.Context, entry domaintodo.ProgressLog) (domaintodo.ProgressLog, error)
	EmitBlockedNotification(ctx context.Context, todo domaintodo.Todo) error
}

func AdvanceTodo(ctx context.Context, caps AdvanceTodoCapabilities, input AdvanceTodoInput) (AdvanceTodoOutput, error) {
	current, found, err := caps.GetTodoForUpdate(ctx, strings.TrimSpace(input.TodoID))
	if err != nil {
		return AdvanceTodoOutput{}, err
	}
	if !found {
		return AdvanceTodoOutput{}, domaintodo.ErrTodoNotFound
	}
	updated, logEntry, err := current.Advance(domaintodo.AdvanceRequest{
		ToStatus:          strings.TrimSpace(input.ToStatus),
		ActorKind:         strings.TrimSpace(input.ActorKind),
		Summary:           input.Summary,
		BlockerReason:     input.BlockerReason,
		CompletionSummary: input.CompletionSummary,
		AtMs:              time.Now().UTC().UnixMilli(),
	})
	if err != nil {
		return AdvanceTodoOutput{}, err
	}
	saved, err := caps.SaveTodo(ctx, updated)
	if err != nil {
		return AdvanceTodoOutput{}, err
	}
	savedLog, err := caps.AppendProgressLog(ctx, logEntry)
	if err != nil {
		return AdvanceTodoOutput{}, err
	}
	if saved.Status == domaintodo.StatusBlocked {
		if err := caps.EmitBlockedNotification(ctx, saved); err != nil {
			return AdvanceTodoOutput{}, err
		}
	}
	return AdvanceTodoOutput{Todo: saved, Log: savedLog}, nil
}

type SweepOverdueInput = domaintodo.SweepOverdueInput

type SweepOverdueOutput struct {
	OverdueCount int      `json:"overdue_count"`
	NotifiedIDs  []string `json:"notified_ids"`
}

type SweepOverdueCapabilities interface {
	ListActiveOverdueTodos(ctx context.Context, asOfMs int64) ([]domaintodo.Todo, error)
	EmitOverdueNotification(ctx context.Context, todo domaintodo.Todo) error
}

func SweepOverdue(ctx context.Context, caps SweepOverdueCapabilities, input SweepOverdueInput) (SweepOverdueOutput, error) {
	asOfMs := input.AsOfMs
	if asOfMs <= 0 {
		asOfMs = time.Now().UTC().UnixMilli()
	}
	overdue, err := caps.ListActiveOverdueTodos(ctx, asOfMs)
	if err != nil {
		return SweepOverdueOutput{}, err
	}
	notified := make([]string, 0, len(overdue))
	for _, item := range overdue {
		if err := caps.EmitOverdueNotification(ctx, item); err != nil {
			return SweepOverdueOutput{}, err
		}
		notified = append(notified, item.ID)
	}
	return SweepOverdueOutput{OverdueCount: len(overdue), NotifiedIDs: notified}, nil
}
