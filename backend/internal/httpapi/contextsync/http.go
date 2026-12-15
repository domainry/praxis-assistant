// Package contextsync implements ProjectHTTP routes for external-agent
// context sources and the synced context inbox.
package contextsync

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
	projectmiddleware "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type sourceDTO struct {
	ID           string `json:"id"`
	SourceKey    string `json:"source_key"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Status       string `json:"status"`
	Description  string `json:"description,omitempty"`
	LastSyncedAt *int64 `json:"last_synced_at,omitempty"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

type contextDTO struct {
	ID             string  `json:"id"`
	SourceID       string  `json:"source_id"`
	SourceName     string  `json:"source_name,omitempty"`
	IdempotencyKey string  `json:"idempotency_key"`
	Title          string  `json:"title"`
	Summary        string  `json:"summary"`
	Kind           string  `json:"kind"`
	Topic          string  `json:"topic,omitempty"`
	Priority       string  `json:"priority"`
	Status         string  `json:"status"`
	LinkedTodoID   *string `json:"linked_todo_id,omitempty"`
	ExpiresAt      *int64  `json:"expires_at,omitempty"`
	SyncedAt       int64   `json:"synced_at"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`
}

type todoSummaryDTO struct {
	ID              string  `json:"id"`
	Title           string  `json:"title"`
	Objective       string  `json:"objective,omitempty"`
	Status          string  `json:"status"`
	Priority        string  `json:"priority"`
	SourceContextID *string `json:"source_context_id,omitempty"`
	DueAt           *int64  `json:"due_at,omitempty"`
}

type pageResponse[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

type createSourceRequest struct {
	SourceKey   string `json:"source_key"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

type updateSourceRequest struct {
	Name        *string `json:"name"`
	Kind        *string `json:"kind"`
	Status      *string `json:"status"`
	Description *string `json:"description"`
}

type ingestContextRequest struct {
	SourceKey      string `json:"source_key"`
	IdempotencyKey string `json:"idempotency_key"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	Kind           string `json:"kind"`
	Topic          string `json:"topic"`
	Priority       string `json:"priority"`
	ExpiresAt      *int64 `json:"expires_at"`
}

type updateContextStatusRequest struct {
	Status string `json:"status"`
}

type convertContextRequest struct {
	Title     string `json:"title"`
	Objective string `json:"objective"`
	Priority  string `json:"priority"`
	DueAt     *int64 `json:"due_at"`
}

func Mount(mux *http.ServeMux, engine runtimeengine.Engine, opts ...any) {
	hub := newTenantStreamHub()
	var catalogFn ConnectorCatalogFunc
	for _, opt := range opts {
		if fn, ok := opt.(ConnectorCatalogFunc); ok {
			catalogFn = fn
		}
	}
	mux.Handle("GET /api/context-sources/connectors", projectmiddleware.RequirePermission(
		domainctx.PermissionSourceRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listConnectorCatalogHTTP(w, r, catalogFn) }),
	))
	mux.Handle("GET /api/context-sources", projectmiddleware.RequirePermission(
		domainctx.PermissionSourceRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listSources(w, r, engine) }),
	))
	mux.Handle("POST /api/context-sources", projectmiddleware.RequirePermission(
		domainctx.PermissionSourceCreate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { createSource(w, r, engine) }),
	))
	mux.Handle("PATCH /api/context-sources/{id}", projectmiddleware.RequirePermission(
		domainctx.PermissionSourceUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { updateSource(w, r, engine) }),
	))
	mux.Handle("POST /api/context-sources/{id}/verify", projectmiddleware.RequirePermission(
		domainctx.PermissionSourceRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { verifySourceHTTP(w, r, engine) }),
	))
	mux.Handle("POST /api/context-sources/{id}/sync-email", projectmiddleware.RequirePermission(
		domainctx.ActionIngestContext,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { syncEmailHTTP(w, r, engine, hub) }),
	))
	mux.Handle("POST /api/context-sources/{id}/sync-calendar", projectmiddleware.RequirePermission(
		domainctx.ActionIngestContext,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { syncCalendarHTTP(w, r, engine, hub) }),
	))

	mux.Handle("GET /api/contexts", projectmiddleware.RequirePermission(
		domainctx.PermissionItemRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listContexts(w, r, engine) }),
	))
	mux.Handle("GET /api/contexts/stream", projectmiddleware.RequirePermission(
		domainctx.PermissionItemRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { streamContextsHTTP(w, r, hub) }),
	))
	mux.Handle("POST /api/contexts/ingest", projectmiddleware.RequirePermission(
		domainctx.ActionIngestContext,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ingestContext(w, r, engine, hub) }),
	))
	mux.Handle("POST /api/contexts/{id}/status", projectmiddleware.RequirePermission(
		domainctx.ActionUpdateStatus,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { updateContextStatus(w, r, engine, hub) }),
	))
	mux.Handle("POST /api/contexts/{id}/convert-todo", projectmiddleware.RequirePermission(
		domainctx.ActionConvertToTodo,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { convertContextToTodo(w, r, engine, hub) }),
	))
	mux.Handle("POST /api/contexts/events/webhook", projectmiddleware.RequirePermission(
		domainctx.ActionIngestContext,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ingestWebhookEventHTTP(w, r, engine, hub) }),
	))
	mux.Handle("POST /api/contexts/sync/active", projectmiddleware.RequirePermission(
		domainctx.PermissionSourceRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { syncActiveSessionHTTP(w, r, engine, hub) }),
	))
}

func listSources(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	limit, offset, pageNum := parsePage(r)
	filters := map[string]any{}
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" {
		filters[domainctx.FieldSourceStatus] = status
	}
	page, err := engine.List(r.Context(), domainctx.ObjectSource, runtimeengine.Query{
		Pagination:   runtimeengine.OffsetPage(pageNum, limit),
		Search:       strings.TrimSpace(r.URL.Query().Get("search")),
		SearchFields: []string{domainctx.FieldSourceKey, domainctx.FieldSourceName, domainctx.FieldSourceDesc},
		Filters:      filters,
		Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	items := make([]sourceDTO, 0, len(page.Items))
	for _, rec := range page.Items {
		items = append(items, recordToSourceDTO(rec))
	}
	total := len(items)
	if page.PageInfo.Offset != nil {
		total = page.PageInfo.Offset.Total
	}
	httpresponse.WriteJSON(w, http.StatusOK, pageResponse[sourceDTO]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func createSource(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	var req createSourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid request body", Cause: err})
		return
	}
	req.SourceKey = strings.TrimSpace(req.SourceKey)
	req.Name = strings.TrimSpace(req.Name)
	req.Kind = strings.TrimSpace(req.Kind)
	if req.Kind == "" {
		req.Kind = domainctx.SourceKindExternalAgent
	}
	if req.SourceKey == "" || req.Name == "" || !domainctx.IsValidSourceKind(req.Kind) {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "source_key, name, and valid kind are required"})
		return
	}
	rec, err := engine.Create(r.Context(), domainctx.ObjectSource, map[string]any{
		domainctx.FieldSourceKey:    req.SourceKey,
		domainctx.FieldSourceName:   req.Name,
		domainctx.FieldSourceKind:   req.Kind,
		domainctx.FieldSourceStatus: domainctx.SourceStatusActive,
		domainctx.FieldSourceDesc:   strings.TrimSpace(req.Description),
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, http.StatusCreated, recordToSourceDTO(rec))
}

func updateSource(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req updateSourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid request body", Cause: err})
		return
	}
	fields := map[string]any{}
	if req.Name != nil {
		fields[domainctx.FieldSourceName] = strings.TrimSpace(*req.Name)
	}
	if req.Kind != nil {
		if !domainctx.IsValidSourceKind(*req.Kind) {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid source kind"})
			return
		}
		fields[domainctx.FieldSourceKind] = *req.Kind
	}
	if req.Status != nil {
		if !domainctx.IsValidSourceStatus(*req.Status) {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid source status"})
			return
		}
		fields[domainctx.FieldSourceStatus] = *req.Status
	}
	if req.Description != nil {
		fields[domainctx.FieldSourceDesc] = strings.TrimSpace(*req.Description)
	}
	rec, err := engine.Update(r.Context(), domainctx.ObjectSource, id, fields)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, recordToSourceDTO(rec))
}

func optionalParam(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func listContexts(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	limit, offset, pageNum := parsePage(r)
	result, err := engine.ExecuteReadQuery(r.Context(), domainctx.ReadQueryListContexts, runtimeengine.ReadQueryRequest{
		Parameters: map[string]any{
			"status":    optionalParam(r.URL.Query().Get("status")),
			"source_id": optionalParam(r.URL.Query().Get("source_id")),
			"kind":      optionalParam(r.URL.Query().Get("kind")),
			"search":    optionalParam(r.URL.Query().Get("search")),
		},
		Pagination: runtimeengine.OffsetPage(pageNum, limit),
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	items := make([]contextDTO, 0, len(result.Rows))
	for _, row := range result.Rows {
		items = append(items, rowToContextDTO(row))
	}
	total := len(items)
	if result.PageInfo.Offset != nil {
		total = result.PageInfo.Offset.Total
	}
	httpresponse.WriteJSON(w, http.StatusOK, pageResponse[contextDTO]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func ingestContext(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	var req ingestContextRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid request body", Cause: err})
		return
	}
	var expiresAt int64
	if req.ExpiresAt != nil {
		expiresAt = *req.ExpiresAt
	}
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	if idempotencyKey == "" {
		idempotencyKey = "ctx-ingest-" + rand.Text()
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey:      domainctx.ActionIngestContext,
		ObjectKey:      domainctx.ObjectItem,
		IdempotencyKey: idempotencyKey,
		Input: domainctx.IngestContextInput{
			SourceKey:      req.SourceKey,
			IdempotencyKey: idempotencyKey,
			Title:          req.Title,
			Summary:        req.Summary,
			Kind:           req.Kind,
			Topic:          req.Topic,
			Priority:       req.Priority,
			ExpiresAt:      expiresAt,
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	itemMap, _ := result.Output["item"].(map[string]any)
	dto := mapToContextDTO(itemMap)
	if hub != nil {
		if scopeKey, ok := scopeKeyFromRequest(r); ok {
			hub.Publish(scopeKey, "context.ingested", map[string]any{"id": dto.ID, "title": dto.Title, "status": dto.Status})
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, dto)
}

func updateContextStatus(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req updateContextStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid request body", Cause: err})
		return
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey:      domainctx.ActionUpdateStatus,
		ObjectKey:      domainctx.ObjectItem,
		RecordID:       id,
		IdempotencyKey: actionIdempotencyKey(r, "ctx-status"),
		Input: domainctx.UpdateContextStatusInput{
			ContextID: id,
			Status:    req.Status,
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	itemMap, _ := result.Output["item"].(map[string]any)
	dto := mapToContextDTO(itemMap)
	if hub != nil {
		if scopeKey, ok := scopeKeyFromRequest(r); ok {
			hub.Publish(scopeKey, "context.updated", map[string]any{"id": dto.ID, "status": dto.Status})
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, dto)
}

func convertContextToTodo(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req convertContextRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "invalid request body", Cause: err})
		return
	}
	var dueAt int64
	if req.DueAt != nil {
		dueAt = *req.DueAt
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey:      domainctx.ActionConvertToTodo,
		ObjectKey:      domainctx.ObjectItem,
		RecordID:       id,
		IdempotencyKey: actionIdempotencyKey(r, "ctx-convert"),
		Input: domainctx.ConvertContextToTodoInput{
			ContextID: id,
			Title:     req.Title,
			Objective: req.Objective,
			Priority:  req.Priority,
			DueAt:     dueAt,
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	ctxMap, _ := result.Output["context"].(map[string]any)
	todoMap, _ := result.Output["todo"].(map[string]any)
	ctxDTO := mapToContextDTO(ctxMap)
	if hub != nil {
		if scopeKey, ok := scopeKeyFromRequest(r); ok {
			hub.Publish(scopeKey, "context.converted", map[string]any{"id": ctxDTO.ID, "status": ctxDTO.Status})
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"context": ctxDTO,
		"todo":    mapToTodoSummaryDTO(todoMap),
	})
}

func actionIdempotencyKey(r *http.Request, prefix string) string {
	if key := strings.TrimSpace(r.Header.Get("Idempotency-Key")); key != "" {
		return key
	}
	return prefix + "-" + rand.Text()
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

func recordToSourceDTO(rec runtimeengine.Record) sourceDTO {
	dto := sourceDTO{
		ID:          rec.ID,
		SourceKey:   asString(rec.Fields[domainctx.FieldSourceKey]),
		Name:        asString(rec.Fields[domainctx.FieldSourceName]),
		Kind:        asString(rec.Fields[domainctx.FieldSourceKind]),
		Status:      asString(rec.Fields[domainctx.FieldSourceStatus]),
		Description: asString(rec.Fields[domainctx.FieldSourceDesc]),
		CreatedAt:   parseEpochMs(rec.CreatedAt),
		UpdatedAt:   parseEpochMs(rec.UpdatedAt),
	}
	if synced := asInt64(rec.Fields[domainctx.FieldLastSyncedAt]); synced > 0 {
		dto.LastSyncedAt = &synced
	}
	return dto
}

func rowToContextDTO(row map[string]any) contextDTO {
	dto := contextDTO{
		ID:             asString(row["id"]),
		SourceID:       asString(row["source_id"]),
		SourceName:     asString(row["source_name"]),
		IdempotencyKey: asString(row["idempotency_key"]),
		Title:          asString(row["title"]),
		Summary:        asString(row["summary"]),
		Kind:           asString(row["kind"]),
		Topic:          asString(row["topic"]),
		Priority:       asString(row["priority"]),
		Status:         asString(row["status"]),
		SyncedAt:       asInt64(row["synced_at"]),
		CreatedAt:      parseEpochMs(asString(row["created_at"])),
		UpdatedAt:      parseEpochMs(asString(row["updated_at"])),
	}
	if linked := asString(row["linked_todo_id"]); linked != "" {
		dto.LinkedTodoID = &linked
	}
	if exp := asInt64(row["expires_at"]); exp > 0 {
		dto.ExpiresAt = &exp
	}
	return dto
}

func mapToContextDTO(m map[string]any) contextDTO {
	if m == nil {
		return contextDTO{}
	}
	dto := contextDTO{
		ID:             asString(m["ID"]),
		SourceID:       asString(m["SourceID"]),
		SourceName:     asString(m["SourceName"]),
		IdempotencyKey: asString(m["IdempotencyKey"]),
		Title:          asString(m["Title"]),
		Summary:        asString(m["Summary"]),
		Kind:           asString(m["Kind"]),
		Topic:          asString(m["Topic"]),
		Priority:       asString(m["Priority"]),
		Status:         asString(m["Status"]),
		SyncedAt:       asInt64(m["SyncedAt"]),
		CreatedAt:      asInt64(m["CreatedAt"]),
		UpdatedAt:      asInt64(m["UpdatedAt"]),
	}
	if linked := asString(m["LinkedTodoID"]); linked != "" {
		dto.LinkedTodoID = &linked
	}
	if exp := asInt64(m["ExpiresAt"]); exp > 0 {
		dto.ExpiresAt = &exp
	}
	return dto
}

func mapToTodoSummaryDTO(m map[string]any) todoSummaryDTO {
	if m == nil {
		return todoSummaryDTO{}
	}
	dto := todoSummaryDTO{
		ID:        asString(m["ID"]),
		Title:     asString(m["Title"]),
		Objective: asString(m["Objective"]),
		Status:    asString(m["Status"]),
		Priority:  asString(m["Priority"]),
	}
	if ctxID := asString(m["SourceContextID"]); ctxID != "" {
		dto.SourceContextID = &ctxID
	}
	if due := asInt64(m["DueAt"]); due > 0 {
		dto.DueAt = &due
	}
	return dto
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

var _ = domaintodo.ObjectTodo
