package assistant

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/domainry/domainry-foundation/httpresponse"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
	"verdent.ai/verdent-recorder/backend/backend/internal/knowledge"
	projectmiddleware "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

func registerEnterpriseKnowledgeRoutes(mux *http.ServeMux) {
	kStore, err := knowledge.NewStore(os.Getenv("PRAXIS_KNOWLEDGE_DB"))
	if err != nil {
		return
	}

	mux.Handle("POST /api/knowledge/v1/spaces", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body knowledge.KnowledgeSpace
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
				return
			}
			body.TenantID = tenant
			if body.Kind == knowledge.SpaceKindPersonal && body.OwnerUserID == "" {
				body.OwnerUserID = user
			}
			saved, err := kStore.CreateSpace(body)
			if err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, knowledge.ErrConflict) {
					status = http.StatusConflict
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.space_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusCreated, saved)
		}),
	))

	mux.Handle("POST /api/knowledge/v1/sources", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body knowledge.KnowledgeSource
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
				return
			}
			body.TenantID = tenant
			if body.Kind == knowledge.SourceKindPersonal && body.OwnerUserID == "" {
				body.OwnerUserID = user
			}
			saved, err := kStore.CreateSource(body)
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.source_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusCreated, saved)
		}),
	))

	mux.Handle("POST /api/knowledge/v1/sources/{source_id}/permissions", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, _, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body struct {
				UserID     string `json:"user_id"`
				Permission string `json:"permission"`
				Revoke     bool   `json:"revoke,omitempty"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
				return
			}
			var err error
			if body.Revoke {
				err = kStore.RevokeSourcePermission(tenant, r.PathValue("source_id"), body.UserID, body.Permission)
			} else {
				err = kStore.GrantSourcePermission(tenant, r.PathValue("source_id"), body.UserID, body.Permission)
			}
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.permission_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		}),
	))

	mux.Handle("POST /api/knowledge/v1/sources/{source_id}/push-credentials", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, _, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			credID, token, err := kStore.IssuePushCredential(tenant, r.PathValue("source_id"))
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.push_cred_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusCreated, map[string]any{"credential_id": credID, "token": token})
		}),
	))

	mux.Handle("DELETE /api/knowledge/v1/push-credentials/{cred_id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, _, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			if err := kStore.RevokePushCredential(tenant, r.PathValue("cred_id")); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "knowledge.revoke_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"revoked": r.PathValue("cred_id")})
		}),
	))

	// K03: External Enterprise API Push (upsert or delete, authenticated by issued push token)
	mux.HandleFunc("POST /v1/knowledge/push", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		var body struct {
			Action        string `json:"action"` // upsert (default) | delete
			ExternalDocID string `json:"external_doc_id"`
			Title         string `json:"title"`
			Content       string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
			return
		}
		if strings.EqualFold(strings.TrimSpace(body.Action), "delete") {
			if err := kStore.DeleteDocumentByToken(token, body.ExternalDocID); err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, knowledge.ErrUnauthenticated) {
					status = http.StatusUnauthorized
				} else if errors.Is(err, knowledge.ErrNotFound) {
					status = http.StatusNotFound
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.push_delete_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"deleted": body.ExternalDocID})
			return
		}
		doc, err := kStore.PushDocumentByToken(token, body.ExternalDocID, body.Title, body.Content)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, knowledge.ErrUnauthenticated) {
				status = http.StatusUnauthorized
			}
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.push_error", Message: err.Error()})
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, doc)
	})

	mux.HandleFunc("DELETE /v1/knowledge/push/{external_doc_id}", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		extID := strings.TrimSpace(r.PathValue("external_doc_id"))
		if err := kStore.DeleteDocumentByToken(token, extID); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, knowledge.ErrUnauthenticated) {
				status = http.StatusUnauthorized
			} else if errors.Is(err, knowledge.ErrNotFound) {
				status = http.StatusNotFound
			}
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.push_delete_error", Message: err.Error()})
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"deleted": extID})
	})

	// K04: Permission-enforced search & document retrieval
	mux.Handle("GET /api/knowledge/v1/search", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			hits, err := kStore.SearchDocuments(tenant, user, r.URL.Query().Get("q"))
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "knowledge.search_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": hits, "total": len(hits)})
		}),
	))

	mux.Handle("GET /api/knowledge/v1/documents/{doc_id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			doc, err := kStore.GetDocumentForUser(tenant, user, r.PathValue("doc_id"))
			if err != nil {
				status := http.StatusNotFound
				if errors.Is(err, knowledge.ErrForbidden) {
					status = http.StatusForbidden
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.read_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, doc)
		}),
	))

	// K05: Controlled write with optimistic version & idempotent receipt
	mux.Handle("PUT /api/knowledge/v1/documents/{doc_id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body struct {
				CommandID       string `json:"command_id"`
				Title           string `json:"title"`
				Content         string `json:"content"`
				ExpectedVersion int64  `json:"expected_version"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
				return
			}
			rcpt, err := kStore.UpdateDocumentWithReceipt(tenant, user, body.CommandID, r.PathValue("doc_id"), body.Title, body.Content, body.ExpectedVersion)
			if err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, knowledge.ErrForbidden) {
					status = http.StatusForbidden
				} else if errors.Is(err, knowledge.ErrConflict) {
					status = http.StatusConflict
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.write_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, rcpt)
		}),
	))

	// K04: Controlled download with real-time permission recheck (revoked users immediately get 403)
	mux.Handle("GET /api/knowledge/v1/documents/{doc_id}/download", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			doc, err := kStore.GetDocumentForUser(tenant, user, r.PathValue("doc_id"))
			if err != nil {
				status := http.StatusNotFound
				if errors.Is(err, knowledge.ErrForbidden) {
					status = http.StatusForbidden
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.download_forbidden", Message: err.Error()})
				return
			}
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="`+doc.ID+`.md"`)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("# " + doc.Title + "\n\n" + doc.Content))
		}),
	))

	// K05: Archive document
	mux.Handle("POST /api/knowledge/v1/documents/{doc_id}/archive", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			if err := kStore.ArchiveDocument(tenant, user, r.PathValue("doc_id")); err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, knowledge.ErrForbidden) {
					status = http.StatusForbidden
				} else if errors.Is(err, knowledge.ErrNotFound) {
					status = http.StatusNotFound
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.archive_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"archived": r.PathValue("doc_id")})
		}),
	))

	// K05: Create & review document edit suggestions
	mux.Handle("POST /api/knowledge/v1/documents/{doc_id}/suggestions", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body struct {
				PatchText string `json:"patch_text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
				return
			}
			sug, err := kStore.CreateSuggestion(tenant, user, r.PathValue("doc_id"), body.PatchText)
			if err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, knowledge.ErrForbidden) {
					status = http.StatusForbidden
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.suggestion_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusCreated, sug)
		}),
	))

	mux.Handle("POST /api/knowledge/v1/suggestions/{sug_id}/review", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body struct {
				Decision string `json:"decision"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "knowledge.invalid_json", Message: "invalid json"})
				return
			}
			sug, err := kStore.ReviewSuggestion(tenant, user, r.PathValue("sug_id"), body.Decision)
			if err != nil {
				status := http.StatusBadRequest
				if errors.Is(err, knowledge.ErrForbidden) {
					status = http.StatusForbidden
				}
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "knowledge.suggestion_review_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, sug)
		}),
	))

	// K01 + K02: Source scan status & remote Feishu/Filez sync trigger
	mux.Handle("GET /api/knowledge/v1/sources/{source_id}/scan-status", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, _, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			st, err := kStore.GetSourceScanStatus(tenant, r.PathValue("source_id"))
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "knowledge.scan_status_error", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, st)
		}),
	))

	mux.Handle("POST /api/knowledge/v1/sources/{source_id}/sync", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, _, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			var body struct {
				Endpoint     string `json:"endpoint"`
				ChunkSize    int    `json:"chunk_size"`
				ChunkOverlap int    `json:"chunk_overlap"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			endpoint := strings.TrimSpace(body.Endpoint)
			if endpoint == "" {
				endpoint = strings.TrimSpace(os.Getenv("PRAXIS_KNOWLEDGE_SYNC_ENDPOINT"))
			}
			var conn knowledge.RemoteSourceConnector
			if endpoint != "" {
				conn = &knowledge.HTTPRemoteSourceConnector{Endpoint: endpoint, Token: strings.TrimSpace(os.Getenv("PRAXIS_KNOWLEDGE_SYNC_TOKEN"))}
			}
			st, err := kStore.SyncRemoteSource(r.Context(), tenant, r.PathValue("source_id"), body.ChunkSize, body.ChunkOverlap, conn)
			if err != nil {
				httpresponse.WriteJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "scan_status": st})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, st)
		}),
	))

	// P05: Employee-side signed package distribution list (mounted under /api/plugins-client/v1/, NOT under /api/knowledge/v1/)
	mux.Handle("GET /api/plugins-client/v1/distribution/packages", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, user, ok := callerScope(r.Context())
			if !ok {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
				return
			}
			client := &PackageDistributionClient{
				BaseURL:      strings.TrimSpace(os.Getenv("PRAXIS_PLUGINS_URL")),
				ServiceToken: strings.TrimSpace(os.Getenv("PRAXIS_PLUGINS_SERVICE_TOKEN")),
				SigningKey:   strings.TrimSpace(os.Getenv("PRAXIS_PLUGINS_SIGNING_KEY")),
			}
			items, err := client.ListAuthorizedPackages(r.Context(), tenant, user)
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadGateway, Code: "praxis.distribution.list_failed", Message: err.Error()})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
		}),
	))
}
