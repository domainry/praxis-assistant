// Package todo implements ProjectHTTP routes for personal todos and their
// progression logs.
package todo

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identitysdk "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
	projectmiddleware "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type todoDTO struct {
	ID                string  `json:"id"`
	Title             string  `json:"title"`
	Objective         string  `json:"objective,omitempty"`
	Status            string  `json:"status"`
	Priority          string  `json:"priority"`
	ParentTodoID       *string `json:"parent_todo_id,omitempty"`
	SourceContextID    *string `json:"source_context_id,omitempty"`
	SourceRecordingID  *string `json:"source_recording_id,omitempty"`
	SourceActionItemID *string `json:"source_action_item_id,omitempty"`
	SourceInvalidated  bool    `json:"source_invalidated,omitempty"`
	BlockerReason      string  `json:"blocker_reason,omitempty"`
	DueAt             *int64  `json:"due_at,omitempty"`
	CompletedAt       *int64  `json:"completed_at,omitempty"`
	CompletionSummary string  `json:"completion_summary,omitempty"`
	CreatedAt         int64   `json:"created_at"`
	UpdatedAt         int64   `json:"updated_at"`
}

type progressLogDTO struct {
	ID         string `json:"id"`
	TodoID     string `json:"todo_id"`
	ActorKind  string `json:"actor_kind"`
	FromStatus string `json:"from_status"`
	ToStatus   string `json:"to_status"`
	Summary    string `json:"summary"`
	RecordedAt int64  `json:"recorded_at"`
}

type pageResponse[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

type createTodoRequest struct {
	Title           string `json:"title"`
	Objective       string `json:"objective"`
	Status          string `json:"status"`
	Priority        string `json:"priority"`
	ParentTodoID       string `json:"parent_todo_id"`
	SourceContextID    string `json:"source_context_id"`
	SourceRecordingID  string `json:"source_recording_id"`
	SourceActionItemID string `json:"source_action_item_id"`
	DueAt              *int64 `json:"due_at"`
}

type nullableInt64 struct {
	Set   bool
	Value *int64
}

func (n *nullableInt64) UnmarshalJSON(data []byte) error {
	n.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		n.Value = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	n.Value = &v
	return nil
}

type updateTodoRequest struct {
	Title         *string       `json:"title"`
	Objective     *string       `json:"objective"`
	Priority      *string       `json:"priority"`
	DueAt         nullableInt64 `json:"due_at"`
	BlockerReason *string       `json:"blocker_reason"`
}

type advanceTodoRequest struct {
	ToStatus          string `json:"to_status"`
	ActorKind         string `json:"actor_kind"`
	Summary           string `json:"summary"`
	BlockerReason     string `json:"blocker_reason"`
	CompletionSummary string `json:"completion_summary"`
}

type BlobStore interface {
	PutObject(ctx context.Context, key string, data []byte, contentType string) error
	GetObject(ctx context.Context, key string) ([]byte, error)
}

func Mount(mux *http.ServeMux, engine runtimeengine.Engine, blobs ...BlobStore) {
	var blob BlobStore
	if len(blobs) > 0 {
		blob = blobs[0]
	}
	mux.Handle("GET /api/todos", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listTodos(w, r, engine) }),
	))
	mux.Handle("GET /api/todos/summary", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { summarizeTodos(w, r, engine) }),
	))
	mux.Handle("POST /api/todos", projectmiddleware.RequirePermission(
		domaintodo.ActionCreateTodo,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { createTodo(w, r, engine) }),
	))
	mux.Handle("PATCH /api/todos/{id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { updateTodo(w, r, engine) }),
	))
	mux.Handle("POST /api/todos/{id}/advance", projectmiddleware.RequirePermission(
		domaintodo.ActionAdvanceTodo,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { advanceTodo(w, r, engine) }),
	))
	mux.Handle("GET /api/todos/{id}/progress-logs", projectmiddleware.RequirePermission(
		domaintodo.PermissionLogRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listProgressLogs(w, r, engine) }),
	))
	mux.Handle("POST /api/todos/sweep-overdue", projectmiddleware.RequirePermission(
		domaintodo.ActionSweepOverdue,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sweepOverdue(w, r, engine) }),
	))
	inboxReceipts := newInboxReadStore(blob)
	mux.Handle("GET /api/notifications/inbox", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listNotificationInbox(w, r, engine, inboxReceipts) }),
	))
	mux.Handle("POST /api/notifications/inbox/read", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { markNotificationInboxRead(w, r, inboxReceipts) }),
	))
}

func listTodos(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	limit, offset, pageNum := parsePage(r)
	filters := map[string]any{}
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" {
		filters[domaintodo.FieldStatus] = status
	}
	if priority := strings.TrimSpace(r.URL.Query().Get("priority")); priority != "" {
		filters[domaintodo.FieldPriority] = priority
	}
	page, err := engine.List(r.Context(), domaintodo.ObjectTodo, runtimeengine.Query{
		Pagination:   runtimeengine.OffsetPage(pageNum, limit),
		Search:       strings.TrimSpace(r.URL.Query().Get("search")),
		SearchFields: []string{domaintodo.FieldTitle, domaintodo.FieldObjective, domaintodo.FieldBlockerReason},
		Filters:      filters,
		Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	items := make([]todoDTO, 0, len(page.Items))
	recActiveCache := map[string]bool{}
	for _, rec := range page.Items {
		dto := recordToTodoDTO(rec)
		if dto.SourceRecordingID != nil && *dto.SourceRecordingID != "" {
			rid := *dto.SourceRecordingID
			active, checked := recActiveCache[rid]
			if !checked {
				if rRec, gErr := engine.Get(r.Context(), domainrec.ObjectKey, rid); gErr == nil {
					st, _ := rRec.Fields["status"].(string)
					active = st != "deleting" && st != "deleted"
				}
				recActiveCache[rid] = active
			}
			if !active {
				dto.SourceInvalidated = true
			}
		}
		items = append(items, dto)
	}
	total := len(items)
	if page.PageInfo.Offset != nil {
		total = page.PageInfo.Offset.Total
	}
	httpresponse.WriteJSON(w, http.StatusOK, pageResponse[todoDTO]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func createTodo(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	var req createTodoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: "invalid request body", Cause: err})
		return
	}
	var dueAt int64
	if req.DueAt != nil {
		dueAt = *req.DueAt
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey:      domaintodo.ActionCreateTodo,
		ObjectKey:      domaintodo.ObjectTodo,
		IdempotencyKey: actionIdempotencyKey(r, "todo-create"),
		Input: domaintodo.CreateTodoInput{
			Title:              req.Title,
			Objective:          req.Objective,
			Status:             req.Status,
			Priority:           req.Priority,
			ParentTodoID:       req.ParentTodoID,
			SourceContextID:    req.SourceContextID,
			SourceRecordingID:  req.SourceRecordingID,
			SourceActionItemID: req.SourceActionItemID,
			DueAt:              dueAt,
			ActorKind:          domaintodo.ActorUser,
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	todoMap, _ := result.Output["todo"].(map[string]any)
	httpresponse.WriteJSON(w, http.StatusCreated, mapToTodoDTO(todoMap))
}

func updateTodo(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req updateTodoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: "invalid request body", Cause: err})
		return
	}
	fields := map[string]any{}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: "title cannot be empty"})
			return
		}
		fields[domaintodo.FieldTitle] = title
	}
	if req.Objective != nil {
		fields[domaintodo.FieldObjective] = strings.TrimSpace(*req.Objective)
	}
	if req.Priority != nil {
		if !domaintodo.IsValidPriority(*req.Priority) {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: "invalid priority"})
			return
		}
		fields[domaintodo.FieldPriority] = *req.Priority
	}
	if req.DueAt.Set {
		if req.DueAt.Value == nil {
			fields[domaintodo.FieldDueAt] = int64(0)
		} else {
			fields[domaintodo.FieldDueAt] = *req.DueAt.Value
		}
	}
	if req.BlockerReason != nil {
		fields[domaintodo.FieldBlockerReason] = strings.TrimSpace(*req.BlockerReason)
	}
	rec, err := engine.Update(r.Context(), domaintodo.ObjectTodo, id, fields)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, recordToTodoDTO(rec))
}

func advanceTodo(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req advanceTodoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: "invalid request body", Cause: err})
		return
	}
	actorKind := strings.TrimSpace(req.ActorKind)
	if actorKind == "" {
		actorKind = domaintodo.ActorUser
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey:      domaintodo.ActionAdvanceTodo,
		ObjectKey:      domaintodo.ObjectTodo,
		RecordID:       id,
		IdempotencyKey: actionIdempotencyKey(r, "todo-advance"),
		Input: domaintodo.AdvanceTodoInput{
			TodoID:            id,
			ToStatus:          req.ToStatus,
			ActorKind:         actorKind,
			Summary:           req.Summary,
			BlockerReason:     req.BlockerReason,
			CompletionSummary: req.CompletionSummary,
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	todoMap, _ := result.Output["todo"].(map[string]any)
	logMap, _ := result.Output["log"].(map[string]any)
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"todo": mapToTodoDTO(todoMap),
		"log":  mapToProgressLogDTO(logMap),
	})
}

func listProgressLogs(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	todoID := strings.TrimSpace(r.PathValue("id"))
	limit, offset, pageNum := parsePage(r)
	page, err := engine.List(r.Context(), domaintodo.ObjectProgressLog, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(pageNum, limit),
		Filters:    map[string]any{domaintodo.FieldLogTodo: todoID},
		Sorts:      []runtimeengine.Sort{{Field: domaintodo.FieldLogRecordedAt, Direction: "desc"}},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	items := make([]progressLogDTO, 0, len(page.Items))
	for _, rec := range page.Items {
		items = append(items, progressLogDTO{
			ID:         rec.ID,
			TodoID:     asString(rec.Fields[domaintodo.FieldLogTodo]),
			ActorKind:  asString(rec.Fields[domaintodo.FieldLogActorKind]),
			FromStatus: asString(rec.Fields[domaintodo.FieldLogFromStatus]),
			ToStatus:   asString(rec.Fields[domaintodo.FieldLogToStatus]),
			Summary:    asString(rec.Fields[domaintodo.FieldLogSummary]),
			RecordedAt: asInt64(rec.Fields[domaintodo.FieldLogRecordedAt]),
		})
	}
	total := len(items)
	if page.PageInfo.Offset != nil {
		total = page.PageInfo.Offset.Total
	}
	httpresponse.WriteJSON(w, http.StatusOK, pageResponse[progressLogDTO]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func sweepOverdue(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey:      domaintodo.ActionSweepOverdue,
		ObjectKey:      domaintodo.ObjectTodo,
		IdempotencyKey: actionIdempotencyKey(r, "todo-sweep"),
		Input: domaintodo.SweepOverdueInput{
			AsOfMs: time.Now().UTC().UnixMilli(),
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, result.Output)
}

func summarizeTodos(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	counts := map[string]int{
		domaintodo.StatusInbox:      0,
		domaintodo.StatusPlanned:    0,
		domaintodo.StatusInProgress: 0,
		domaintodo.StatusBlocked:    0,
		domaintodo.StatusDone:       0,
		domaintodo.StatusCancelled:  0,
	}
	total := 0
	overdueCount := 0
	nowMs := time.Now().UTC().UnixMilli()
	const pageSize = 100
	for pageNum := 1; pageNum <= 20; pageNum++ {
		page, err := engine.List(r.Context(), domaintodo.ObjectTodo, runtimeengine.Query{
			Pagination: runtimeengine.OffsetPage(pageNum, pageSize),
			Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		if err != nil {
			writeEngineError(w, r, err)
			return
		}
		for _, rec := range page.Items {
			st := asString(rec.Fields[domaintodo.FieldStatus])
			counts[st]++
			total++
			dueAt := asInt64(rec.Fields[domaintodo.FieldDueAt])
			if st != domaintodo.StatusDone && st != domaintodo.StatusCancelled && dueAt > 0 && dueAt <= nowMs {
				overdueCount++
			}
		}
		if len(page.Items) < pageSize {
			break
		}
	}
	orderedStatuses := []string{
		domaintodo.StatusInbox,
		domaintodo.StatusPlanned,
		domaintodo.StatusInProgress,
		domaintodo.StatusBlocked,
		domaintodo.StatusDone,
		domaintodo.StatusCancelled,
	}
	breakdown := make([]map[string]any, 0, len(orderedStatuses))
	for _, st := range orderedStatuses {
		breakdown = append(breakdown, map[string]any{"status": st, "count": counts[st]})
	}
	activeCount := counts[domaintodo.StatusInbox] + counts[domaintodo.StatusPlanned] + counts[domaintodo.StatusInProgress] + counts[domaintodo.StatusBlocked]
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"total":         total,
		"active_count":  activeCount,
		"blocked_count": counts[domaintodo.StatusBlocked],
		"overdue_count": overdueCount,
		"by_status":     breakdown,
	})
}

func actionIdempotencyKey(r *http.Request, prefix string) string {
	if key := strings.TrimSpace(r.Header.Get("Idempotency-Key")); key != "" {
		return key
	}
	return prefix + "-" + rand.Text()
}

type inboxNotificationDTO struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Severity   string `json:"severity"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	UpdatedAt  int64  `json:"updated_at"`
	Read       bool   `json:"read"`
}

type inboxReadStore struct {
	mu      sync.RWMutex
	blob    BlobStore
	loaded  map[string]bool
	readIDs map[string]map[string]int64
}

func newInboxReadStore(blob BlobStore) *inboxReadStore {
	return &inboxReadStore{
		blob:    blob,
		loaded:  map[string]bool{},
		readIDs: map[string]map[string]int64{},
	}
}

func inboxScopeKey(r *http.Request) string {
	if reqID, ok := identitysdk.RequestIdentityFromContext(r.Context()); ok {
		return reqID.Principal.TenantID + "::" + reqID.Principal.UserID
	}
	return ""
}

func receiptObjectKey(scope string) string {
	parts := strings.SplitN(scope, "::", 2)
	if len(parts) == 2 {
		return fmt.Sprintf("notifications/%s/%s/read_receipts.json", parts[0], parts[1])
	}
	return "notifications/default/read_receipts.json"
}

func (s *inboxReadStore) ensureLoaded(ctx context.Context, scope string) {
	if scope == "" || s.blob == nil {
		return
	}
	s.mu.RLock()
	already := s.loaded[scope]
	s.mu.RUnlock()
	if already {
		return
	}
	raw, err := s.blob.GetObject(ctx, receiptObjectKey(scope))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded[scope] {
		return
	}
	s.loaded[scope] = true
	if err != nil || len(raw) == 0 {
		return
	}
	var persisted map[string]int64
	if json.Unmarshal(raw, &persisted) == nil && persisted != nil {
		if s.readIDs[scope] == nil {
			s.readIDs[scope] = persisted
		} else {
			for k, v := range persisted {
				if existing, ok := s.readIDs[scope][k]; !ok || v > existing {
					s.readIDs[scope][k] = v
				}
			}
		}
	}
}

func (s *inboxReadStore) MarkRead(ctx context.Context, scope string, ids []string) error {
	if scope == "" {
		return nil
	}
	s.ensureLoaded(ctx, scope)
	now := time.Now().UTC().UnixMilli()
	s.mu.Lock()
	if s.readIDs[scope] == nil {
		s.readIDs[scope] = map[string]int64{}
	}
	for _, id := range ids {
		if id != "" {
			s.readIDs[scope][id] = now
		}
	}
	snapshot := make(map[string]int64, len(s.readIDs[scope]))
	for k, v := range s.readIDs[scope] {
		snapshot[k] = v
	}
	s.mu.Unlock()
	if s.blob != nil {
		if encoded, err := json.Marshal(snapshot); err == nil {
			return s.blob.PutObject(ctx, receiptObjectKey(scope), encoded, "application/json")
		}
	}
	return nil
}

func (s *inboxReadStore) IsRead(ctx context.Context, scope, id string, updatedAt int64) bool {
	if scope == "" {
		return false
	}
	s.ensureLoaded(ctx, scope)
	s.mu.RLock()
	readAt, ok := s.readIDs[scope][id]
	s.mu.RUnlock()
	if !ok {
		return false
	}
	return updatedAt <= 0 || readAt >= updatedAt
}

func markNotificationInboxRead(w http.ResponseWriter, r *http.Request, receipts *inboxReadStore) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: "invalid read request"})
		return
	}
	if err := receipts.MarkRead(r.Context(), inboxScopeKey(r), req.IDs); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "praxis.notifications.persist_failed", Message: "failed to persist read receipts", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"marked": len(req.IDs)})
}

func listNotificationInbox(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, receipts *inboxReadStore) {
	nowMs := time.Now().UTC().UnixMilli()
	scope := inboxScopeKey(r)
	items := make([]inboxNotificationDTO, 0, 16)

	// Paginate through ALL todos (no 50-item truncation cap!)
	for pageNum := 1; pageNum <= 10; pageNum++ {
		page, err := engine.List(r.Context(), domaintodo.ObjectTodo, runtimeengine.Query{
			Pagination: runtimeengine.OffsetPage(pageNum, 100),
			Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		if err != nil {
			break
		}
		for _, rec := range page.Items {
			status := asString(rec.Fields[domaintodo.FieldStatus])
			title := asString(rec.Fields[domaintodo.FieldTitle])
			updatedAt := parseEpochMs(rec.UpdatedAt)
			if status == domaintodo.StatusBlocked {
				reason := asString(rec.Fields[domaintodo.FieldBlockerReason])
				if reason == "" {
					reason = "等待处理阻塞原因"
				}
				nid := "blocked-" + rec.ID
				items = append(items, inboxNotificationDTO{
					ID:         nid,
					Kind:       "todo_blocked",
					Severity:   "warning",
					Title:      "待办已阻塞：" + title,
					Body:       reason,
					TargetType: "todo",
					TargetID:   rec.ID,
					UpdatedAt:  updatedAt,
					Read:       receipts.IsRead(r.Context(), scope, nid, updatedAt),
				})
				continue
			}
			dueAt := asInt64(rec.Fields[domaintodo.FieldDueAt])
			if dueAt > 0 && dueAt < nowMs && status != domaintodo.StatusDone && status != domaintodo.StatusCancelled {
				nid := "overdue-" + rec.ID
				items = append(items, inboxNotificationDTO{
					ID:         nid,
					Kind:       "todo_overdue",
					Severity:   "warning",
					Title:      "待办已逾期：" + title,
					Body:       "已超过截止时间，请及时推进或调整排期。",
					TargetType: "todo",
					TargetID:   rec.ID,
					UpdatedAt:  updatedAt,
					Read:       receipts.IsRead(r.Context(), scope, nid, updatedAt),
				})
			}
		}
		if len(page.Items) < 100 {
			break
		}
	}

	// Paginate through ALL active external signals (no 20-item truncation cap!)
	for pageNum := 1; pageNum <= 10; pageNum++ {
		page, err := engine.List(r.Context(), domainctx.ObjectItem, runtimeengine.Query{
			Pagination: runtimeengine.OffsetPage(pageNum, 100),
			Filters:    map[string]any{domainctx.FieldItemStatus: domainctx.StatusActive},
			Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		if err != nil {
			break
		}
		for _, rec := range page.Items {
			kind := asString(rec.Fields[domainctx.FieldItemKind])
			priority := asString(rec.Fields[domainctx.FieldItemPriority])
			if kind != domainctx.KindBlocker && kind != domainctx.KindDecision && priority != "urgent" && priority != "high" {
				continue
			}
			nid := "signal-" + rec.ID
			sigUpdatedAt := parseEpochMs(rec.UpdatedAt)
			items = append(items, inboxNotificationDTO{
				ID:         nid,
				Kind:       "external_signal",
				Severity:   "info",
				Title:      "外部信号待处理：" + asString(rec.Fields[domainctx.FieldItemTitle]),
				Body:       asString(rec.Fields[domainctx.FieldItemSummary]),
				TargetType: "context",
				TargetID:   rec.ID,
				UpdatedAt:  sigUpdatedAt,
				Read:       receipts.IsRead(r.Context(), scope, nid, sigUpdatedAt),
			})
		}
		if len(page.Items) < 100 {
			break
		}
	}

	unreadCount := 0
	for _, it := range items {
		if !it.Read {
			unreadCount++
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"items":        items,
		"unread_count": unreadCount,
		"total":        len(items),
	})
}

func parsePage(r *http.Request) (limit, offset, page int) {
	limit = 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 && parsed <= 100 {
			limit = parsed
		}
	}
	offset = 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			offset = parsed
		}
	}
	page = (offset / limit) + 1
	return limit, offset, page
}

func recordToTodoDTO(rec runtimeengine.Record) todoDTO {
	dto := todoDTO{
		ID:                rec.ID,
		Title:             asString(rec.Fields[domaintodo.FieldTitle]),
		Objective:         asString(rec.Fields[domaintodo.FieldObjective]),
		Status:            asString(rec.Fields[domaintodo.FieldStatus]),
		Priority:          asString(rec.Fields[domaintodo.FieldPriority]),
		BlockerReason:     asString(rec.Fields[domaintodo.FieldBlockerReason]),
		CompletionSummary: asString(rec.Fields[domaintodo.FieldCompletionSummary]),
		CreatedAt:         parseEpochMs(rec.CreatedAt),
		UpdatedAt:         parseEpochMs(rec.UpdatedAt),
	}
	if p := asString(rec.Fields[domaintodo.FieldParentTodo]); p != "" {
		dto.ParentTodoID = &p
	}
	if s := asString(rec.Fields[domaintodo.FieldSourceContext]); s != "" {
		dto.SourceContextID = &s
	}
	if sr := asString(rec.Fields[domaintodo.FieldSourceRecording]); sr != "" {
		dto.SourceRecordingID = &sr
	}
	if sa := asString(rec.Fields[domaintodo.FieldSourceActionItem]); sa != "" {
		dto.SourceActionItemID = &sa
	}
	if due := asInt64(rec.Fields[domaintodo.FieldDueAt]); due > 0 {
		dto.DueAt = &due
	}
	if done := asInt64(rec.Fields[domaintodo.FieldCompletedAt]); done > 0 {
		dto.CompletedAt = &done
	}
	return dto
}

func mapToTodoDTO(m map[string]any) todoDTO {
	if m == nil {
		return todoDTO{}
	}
	dto := todoDTO{
		ID:                asString(m["ID"]),
		Title:             asString(m["Title"]),
		Objective:         asString(m["Objective"]),
		Status:            asString(m["Status"]),
		Priority:          asString(m["Priority"]),
		BlockerReason:     asString(m["BlockerReason"]),
		CompletionSummary: asString(m["CompletionSummary"]),
		CreatedAt:         asInt64(m["CreatedAt"]),
		UpdatedAt:         asInt64(m["UpdatedAt"]),
	}
	if p := asString(m["ParentTodoID"]); p != "" {
		dto.ParentTodoID = &p
	}
	if s := asString(m["SourceContextID"]); s != "" {
		dto.SourceContextID = &s
	}
	if sr := asString(m["SourceRecordingID"]); sr != "" {
		dto.SourceRecordingID = &sr
	}
	if sa := asString(m["SourceActionItemID"]); sa != "" {
		dto.SourceActionItemID = &sa
	}
	if due := asInt64(m["DueAt"]); due > 0 {
		dto.DueAt = &due
	}
	if done := asInt64(m["CompletedAt"]); done > 0 {
		dto.CompletedAt = &done
	}
	return dto
}

func mapToProgressLogDTO(m map[string]any) progressLogDTO {
	if m == nil {
		return progressLogDTO{}
	}
	return progressLogDTO{
		ID:         asString(m["ID"]),
		TodoID:     asString(m["TodoID"]),
		ActorKind:  asString(m["ActorKind"]),
		FromStatus: asString(m["FromStatus"]),
		ToStatus:   asString(m["ToStatus"]),
		Summary:    asString(m["Summary"]),
		RecordedAt: asInt64(m["RecordedAt"]),
	}
}

func writeEngineError(w http.ResponseWriter, r *http.Request, err error) {
	if engErr, ok := runtimeengine.AsError(err); ok {
		status := http.StatusInternalServerError
		switch engErr.Kind {
		case runtimeengine.ErrorBadRequest:
			status = http.StatusBadRequest
		case runtimeengine.ErrorUnauthenticated:
			status = http.StatusUnauthorized
		case runtimeengine.ErrorForbidden:
			status = http.StatusForbidden
		case runtimeengine.ErrorNotFound:
			status = http.StatusNotFound
		case runtimeengine.ErrorConflict:
			status = http.StatusConflict
		case runtimeengine.ErrorRateLimited:
			status = http.StatusTooManyRequests
		case runtimeengine.ErrorUnavailable:
			status = http.StatusServiceUnavailable
		}
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  status,
			Code:    engErr.Code,
			Message: engErr.Message,
			Params:  engErr.Parameters,
			Cause:   err,
		})
		return
	}
	httpresponse.WriteError(w, r, httpresponse.Failure{
		Status:  http.StatusInternalServerError,
		Code:    "praxis_work.internal",
		Message: "internal error",
		Cause:   err,
	})
}

func parseEpochMs(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if ms, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return ms
	}
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed.UTC().UnixMilli()
	}
	return 0
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}
