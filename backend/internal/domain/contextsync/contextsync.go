// Package contextsync owns the pure domain model, state transitions,
// invariants, and semantic identities for external-agent context sources and
// synced work context items.
package contextsync

import (
	"errors"
	"strings"
)

const (
	ObjectSource = "context_source"
	ObjectItem   = "context_item"

	FieldSourceKey    = "source_key"
	FieldSourceName   = "name"
	FieldSourceKind   = "kind"
	FieldSourceStatus = "status"
	FieldSourceDesc   = "description"
	FieldLastSyncedAt = "last_synced_at"

	FieldItemSource         = "source"
	FieldItemIdempotencyKey = "idempotency_key"
	FieldItemTitle          = "title"
	FieldItemSummary        = "summary"
	FieldItemKind           = "kind"
	FieldItemTopic          = "topic"
	FieldItemPriority       = "priority"
	FieldItemStatus         = "status"
	FieldItemLinkedTodo     = "linked_todo"
	FieldItemExpiresAt      = "expires_at"
	FieldItemSyncedAt       = "synced_at"

	SourceKindExternalAgent = "external_agent"
	SourceKindManual        = "manual"
	SourceKindAutomation    = "automation"

	SourceStatusActive = "active"
	SourceStatusPaused = "paused"

	KindProgress = "progress"
	KindBlocker  = "blocker"
	KindLead     = "lead"
	KindDecision = "decision"
	KindSignal   = "signal"

	PriorityUrgent = "urgent"
	PriorityHigh   = "high"
	PriorityNormal = "normal"
	PriorityLow    = "low"

	StatusActive    = "active"
	StatusProcessed = "processed"
	StatusArchived  = "archived"

	PermissionSourceRead   = "context_source.read"
	PermissionSourceCreate = "context_source.create"
	PermissionSourceUpdate = "context_source.update"

	PermissionItemRead   = "context_item.read"
	PermissionItemCreate = "context_item.create"
	PermissionItemUpdate = "context_item.update"

	ActionIngestContext = "context_item.ingest"
	ActionUpdateStatus  = "context_item.update_status"
	ActionConvertToTodo = "context_item.convert_to_todo"

	AuditIngestContext = "praxis_work.context_item.ingested"
	AuditUpdateStatus  = "praxis_work.context_item.status_updated"
	AuditConvertToTodo = "praxis_work.context_item.converted_to_todo"

	ReadQueryListContexts = "context_item.inbox_list"
	HandlerRevision       = "v1"

	ErrCodeSourceInactive     = "praxis_work.context_source.inactive"
	ErrCodeSourceNotFound     = "praxis_work.context_source.not_found"
	ErrCodeContextNotFound    = "praxis_work.context_item.not_found"
	ErrCodeContextInvalid     = "praxis_work.context_item.invalid"
	ErrCodeIdempotencyConflict = "praxis_work.context_item.idempotency_conflict"
	ErrCodeTransitionIllegal  = "praxis_work.context_item.transition_illegal"
)

var (
	ErrSourceNotFound      = errors.New("context source not found")
	ErrSourceInactive      = errors.New("context source is paused")
	ErrContextNotFound     = errors.New("context item not found")
	ErrContextInvalid      = errors.New("context item input is invalid")
	ErrIdempotencyConflict = errors.New("idempotency key already used with different context content")
	ErrTransitionIllegal   = errors.New("context status transition is not allowed")
)

type Source struct {
	ID           string
	SourceKey    string
	Name         string
	Kind         string
	Status       string
	Description  string
	LastSyncedAt int64
	CreatedAt    int64
	UpdatedAt    int64
}

func (s Source) IsActive() bool {
	return s.Status == SourceStatusActive
}

func (s Source) TouchSynced(atMs int64) Source {
	if atMs > s.LastSyncedAt {
		s.LastSyncedAt = atMs
	}
	return s
}

type Item struct {
	ID             string
	SourceID       string
	SourceName     string
	IdempotencyKey string
	Title          string
	Summary        string
	Kind           string
	Topic          string
	Priority       string
	Status         string
	LinkedTodoID   string
	ExpiresAt      int64
	SyncedAt       int64
	CreatedAt      int64
	UpdatedAt      int64
}

type IngestDraft struct {
	SourceID       string
	IdempotencyKey string
	Title          string
	Summary        string
	Kind           string
	Topic          string
	Priority       string
	ExpiresAt      int64
	SyncedAt       int64
}

func IsValidKind(kind string) bool {
	switch kind {
	case KindProgress, KindBlocker, KindLead, KindDecision, KindSignal:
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

func IsValidSourceKind(kind string) bool {
	switch kind {
	case SourceKindExternalAgent, SourceKindManual, SourceKindAutomation:
		return true
	default:
		return false
	}
}

func IsValidSourceStatus(status string) bool {
	return status == SourceStatusActive || status == SourceStatusPaused
}

func NewIngestedItem(draft IngestDraft) (Item, error) {
	draft.IdempotencyKey = strings.TrimSpace(draft.IdempotencyKey)
	draft.Title = strings.TrimSpace(draft.Title)
	draft.Summary = strings.TrimSpace(draft.Summary)
	draft.Topic = strings.TrimSpace(draft.Topic)
	if draft.Kind == "" {
		draft.Kind = KindSignal
	}
	if draft.Priority == "" {
		draft.Priority = PriorityNormal
	}
	if !draft.HasRequiredFields() || !draft.HasValidTaxonomy() {
		return Item{}, ErrContextInvalid
	}
	if draft.ExpiresAt < 0 || draft.SyncedAt <= 0 {
		return Item{}, ErrContextInvalid
	}
	return Item{
		SourceID:       draft.SourceID,
		IdempotencyKey: draft.IdempotencyKey,
		Title:          draft.Title,
		Summary:        draft.Summary,
		Kind:           draft.Kind,
		Topic:          draft.Topic,
		Priority:       draft.Priority,
		Status:         StatusActive,
		ExpiresAt:      draft.ExpiresAt,
		SyncedAt:       draft.SyncedAt,
	}, nil
}

func (d IngestDraft) HasRequiredFields() bool {
	return d.SourceID != "" && d.IdempotencyKey != "" && d.Title != ""
}

func (d IngestDraft) HasValidTaxonomy() bool {
	return d.Summary != "" && IsValidKind(d.Kind) && IsValidPriority(d.Priority)
}

func (i Item) MatchesReplay(candidate Item) bool {
	return i.SourceID == candidate.SourceID && i.HasSameCoreContent(candidate) && i.HasSameClassification(candidate)
}

func (i Item) HasSameCoreContent(other Item) bool {
	return i.Title == other.Title && i.Summary == other.Summary && i.Topic == other.Topic
}

func (i Item) HasSameClassification(other Item) bool {
	return i.Kind == other.Kind && i.Priority == other.Priority
}

func (i Item) CanTransitionTo(targetStatus string) bool {
	if i.Status == StatusActive {
		return targetStatus == StatusProcessed || targetStatus == StatusArchived
	}
	if i.Status == StatusProcessed {
		return targetStatus == StatusArchived
	}
	return false
}

func (i Item) Transition(targetStatus string) (Item, error) {
	if !i.CanTransitionTo(targetStatus) {
		return Item{}, ErrTransitionIllegal
	}
	i.Status = targetStatus
	return i, nil
}

func (i Item) CanConvertToTodo() bool {
	return i.Status != StatusArchived && i.LinkedTodoID == ""
}

func (i Item) MarkConverted(todoID string) (Item, error) {
	if !i.CanConvertToTodo() || strings.TrimSpace(todoID) == "" {
		return Item{}, ErrTransitionIllegal
	}
	i.Status = StatusProcessed
	i.LinkedTodoID = strings.TrimSpace(todoID)
	return i, nil
}
