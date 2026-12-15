// Package contextsync implements application use cases for external-agent
// context ingestion, status triage, and atomic conversion into personal todos.
package contextsync

import (
	"context"
	"strings"
	"time"

	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type IngestContextInput = domainctx.IngestContextInput

type IngestContextOutput struct {
	Item     domainctx.Item `json:"item"`
	Replayed bool           `json:"replayed"`
}

type IngestContextCapabilities interface {
	FindSourceByKey(ctx context.Context, sourceKey string) (domainctx.Source, bool, error)
	FindContextByIdempotencyKey(ctx context.Context, key string) (domainctx.Item, bool, error)
	CreateContext(ctx context.Context, item domainctx.Item) (domainctx.Item, error)
	TouchSourceSyncedAt(ctx context.Context, source domainctx.Source) error
}

func IngestContext(ctx context.Context, caps IngestContextCapabilities, input IngestContextInput) (IngestContextOutput, error) {
	sourceKey := strings.TrimSpace(input.SourceKey)
	if sourceKey == "" {
		return IngestContextOutput{}, domainctx.ErrContextInvalid
	}
	source, found, err := caps.FindSourceByKey(ctx, sourceKey)
	if err != nil {
		return IngestContextOutput{}, err
	}
	if !found {
		return IngestContextOutput{}, domainctx.ErrSourceNotFound
	}
	if !source.IsActive() {
		return IngestContextOutput{}, domainctx.ErrSourceInactive
	}
	nowMs := time.Now().UTC().UnixMilli()
	candidate, err := domainctx.NewIngestedItem(domainctx.IngestDraft{
		SourceID:       source.ID,
		IdempotencyKey: input.IdempotencyKey,
		Title:          input.Title,
		Summary:        input.Summary,
		Kind:           input.Kind,
		Topic:          input.Topic,
		Priority:       input.Priority,
		ExpiresAt:      input.ExpiresAt,
		SyncedAt:       nowMs,
	})
	if err != nil {
		return IngestContextOutput{}, err
	}
	existing, exists, err := caps.FindContextByIdempotencyKey(ctx, candidate.IdempotencyKey)
	if err != nil {
		return IngestContextOutput{}, err
	}
	if exists {
		if !existing.MatchesReplay(candidate) {
			return IngestContextOutput{}, domainctx.ErrIdempotencyConflict
		}
		existing.SourceName = source.Name
		return IngestContextOutput{Item: existing, Replayed: true}, nil
	}
	created, err := caps.CreateContext(ctx, candidate)
	if err != nil {
		return IngestContextOutput{}, err
	}
	if err := caps.TouchSourceSyncedAt(ctx, source.TouchSynced(nowMs)); err != nil {
		return IngestContextOutput{}, err
	}
	created.SourceName = source.Name
	return IngestContextOutput{Item: created, Replayed: false}, nil
}

type UpdateContextStatusInput = domainctx.UpdateContextStatusInput

type UpdateContextStatusOutput struct {
	Item domainctx.Item `json:"item"`
}

type UpdateContextStatusCapabilities interface {
	GetContextForUpdate(ctx context.Context, id string) (domainctx.Item, bool, error)
	SaveContext(ctx context.Context, item domainctx.Item) (domainctx.Item, error)
}

func UpdateContextStatus(ctx context.Context, caps UpdateContextStatusCapabilities, input UpdateContextStatusInput) (UpdateContextStatusOutput, error) {
	item, found, err := caps.GetContextForUpdate(ctx, strings.TrimSpace(input.ContextID))
	if err != nil {
		return UpdateContextStatusOutput{}, err
	}
	if !found {
		return UpdateContextStatusOutput{}, domainctx.ErrContextNotFound
	}
	updated, err := item.Transition(strings.TrimSpace(input.Status))
	if err != nil {
		return UpdateContextStatusOutput{}, err
	}
	saved, err := caps.SaveContext(ctx, updated)
	if err != nil {
		return UpdateContextStatusOutput{}, err
	}
	return UpdateContextStatusOutput{Item: saved}, nil
}

type ConvertContextToTodoInput = domainctx.ConvertContextToTodoInput

type ConvertContextToTodoOutput struct {
	Context domainctx.Item  `json:"context"`
	Todo    domaintodo.Todo `json:"todo"`
}

type ConvertContextToTodoCapabilities interface {
	GetContextForUpdate(ctx context.Context, id string) (domainctx.Item, bool, error)
	CreateTodo(ctx context.Context, todo domaintodo.Todo) (domaintodo.Todo, error)
	AppendProgressLog(ctx context.Context, entry domaintodo.ProgressLog) error
	SaveContext(ctx context.Context, item domainctx.Item) (domainctx.Item, error)
}

func ConvertContextToTodo(ctx context.Context, caps ConvertContextToTodoCapabilities, input ConvertContextToTodoInput) (ConvertContextToTodoOutput, error) {
	item, found, err := caps.GetContextForUpdate(ctx, strings.TrimSpace(input.ContextID))
	if err != nil {
		return ConvertContextToTodoOutput{}, err
	}
	if !found {
		return ConvertContextToTodoOutput{}, domainctx.ErrContextNotFound
	}
	if !item.CanConvertToTodo() {
		return ConvertContextToTodoOutput{}, domainctx.ErrTransitionIllegal
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = item.Title
	}
	objective := strings.TrimSpace(input.Objective)
	if objective == "" {
		objective = item.Summary
	}
	priority := strings.TrimSpace(input.Priority)
	if priority == "" {
		priority = item.Priority
	}
	draft, err := domaintodo.NewTodo(domaintodo.CreateDraft{
		Title:           title,
		Objective:       objective,
		Status:          domaintodo.StatusPlanned,
		Priority:        priority,
		SourceContextID: item.ID,
		DueAt:           input.DueAt,
	})
	if err != nil {
		return ConvertContextToTodoOutput{}, err
	}
	createdTodo, err := caps.CreateTodo(ctx, draft)
	if err != nil {
		return ConvertContextToTodoOutput{}, err
	}
	if err := caps.AppendProgressLog(ctx, domaintodo.ProgressLog{
		TodoID:     createdTodo.ID,
		ActorKind:  domaintodo.ActorUser,
		FromStatus: domaintodo.StatusInbox,
		ToStatus:   createdTodo.Status,
		Summary:    "Converted from synced context: " + item.Title,
		RecordedAt: time.Now().UTC().UnixMilli(),
	}); err != nil {
		return ConvertContextToTodoOutput{}, err
	}
	marked, err := item.MarkConverted(createdTodo.ID)
	if err != nil {
		return ConvertContextToTodoOutput{}, err
	}
	savedContext, err := caps.SaveContext(ctx, marked)
	if err != nil {
		return ConvertContextToTodoOutput{}, err
	}
	return ConvertContextToTodoOutput{Context: savedContext, Todo: createdTodo}, nil
}
