// Package assistant implements the unified cross-recording Ask AI HTTP endpoint
// grounded in authoritative Runtime recordings, transcripts, summaries,
// person memories, contacts, synced contexts, and personal todos.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
	projectmiddleware "verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type attachmentInput struct {
	DocumentID   string `json:"document_id,omitempty"`
	Name         string `json:"name"`
	Kind         string `json:"kind,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	Content      string `json:"content,omitempty"`
	ImageDataURL string `json:"image_data_url,omitempty"`
	TotalChars   int    `json:"total_chars,omitempty"`
	ChunkCount   int    `json:"chunk_count,omitempty"`
	Indexed      bool   `json:"indexed,omitempty"`
	Outline      string `json:"outline,omitempty"`
}

type askRequest struct {
	Question    string            `json:"question"`
	RecordingID string            `json:"recording_id,omitempty"`
	ContactID   string            `json:"contact_id,omitempty"`
	Model       string            `json:"model,omitempty"`
	History     []historyMessage  `json:"history,omitempty"`
	Attachments []attachmentInput `json:"attachments,omitempty"`
}

type citationDTO struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Excerpt     string `json:"excerpt"`
	RecordingID string `json:"recording_id,omitempty"`
	SegmentID   string `json:"segment_id,omitempty"`
	StartMS     int64  `json:"start_ms,omitempty"`
	EndMS       int64  `json:"end_ms,omitempty"`
	Status      string `json:"status,omitempty"`
	FactState   string `json:"fact_state,omitempty"` // confirmed | draft | note | active
}

type matchedCounts struct {
	Transcripts int `json:"transcripts"`
	Summaries   int `json:"summaries"`
	Memories    int `json:"memories"`
	Contacts    int `json:"contacts"`
	Todos       int `json:"todos"`
	Contexts    int `json:"contexts"`
}

type AnswerFunc func(ctx context.Context, question string, evidence string) (string, error)

type askResponse struct {
	Question        string            `json:"question"`
	Answer          string            `json:"answer"`
	AnswerSource    string            `json:"answer_source"`
	Citations       []citationDTO     `json:"citations"`
	MatchedCounts   matchedCounts     `json:"matched_counts"`
	SourceStatuses  map[string]string `json:"source_statuses,omitempty"`
	DegradedSources []string          `json:"degraded_sources,omitempty"`
	ToolsUsed       []string          `json:"tools_used,omitempty"`
}

func Mount(mux *http.ServeMux, engine runtimeengine.Engine, answerFn AnswerFunc, opts ...any) {
	var activeChatFn ChatTurnFunc
	var activeStreamFn StreamChatTurnFunc
	var activeTranscribeFn TranscribeAudioFunc
	var activeBlobStore ObjectBlobStore
	for _, opt := range opts {
		switch fn := opt.(type) {
		case ChatTurnFunc:
			activeChatFn = fn
		case StreamChatTurnFunc:
			activeStreamFn = fn
		case TranscribeAudioFunc:
			activeTranscribeFn = fn
		case ObjectBlobStore:
			activeBlobStore = fn
		}
	}
	docStore := newAssistantDocStore(activeBlobStore)
	mcpStore := newMCPPluginStore(activeBlobStore)
	chatStore := newChatHistoryStore(activeBlobStore)
	receipts := newExecutionReceiptStore()
	mux.Handle("GET /api/assistant/sessions/{id}/turns-index", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handleGetTurnsIndex(w, r, chatStore)
		}),
	))
	mux.Handle("GET /api/assistant/sessions/{id}/messages", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handleGetSessionMessages(w, r, chatStore)
		}),
	))
	mux.Handle("POST /api/assistant/sessions/{id}/turns", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handleUpsertSessionTurn(w, r, chatStore)
		}),
	))
	mux.Handle("DELETE /api/assistant/sessions/{id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handleClearSession(w, r, chatStore)
		}),
	))
	mux.Handle("POST /api/assistant/ask", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ask(w, r, engine, answerFn, docStore, mcpStore, activeChatFn)
		}),
	))
	mux.Handle("POST /api/assistant/ask/stream", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			askStream(w, r, engine, activeStreamFn, docStore, mcpStore)
		}),
	))
	mux.Handle("GET /api/plugins/mcp", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listMCPPluginsHTTP(w, r, mcpStore) }),
	))
	mux.Handle("POST /api/plugins/mcp/connect", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { connectMCPPluginHTTP(w, r, mcpStore) }),
	))
	mux.Handle("PATCH /api/plugins/mcp/{id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { updateMCPPluginHTTP(w, r, mcpStore) }),
	))
	mux.Handle("POST /api/plugins/mcp/{id}/refresh", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { refreshMCPPluginHTTP(w, r, mcpStore) }),
	))
	mux.Handle("DELETE /api/plugins/mcp/{id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { deleteMCPPluginHTTP(w, r, mcpStore) }),
	))
	mux.Handle("GET /api/plugins/catalog", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(getEnterpriseApprovedPluginsHTTP),
	))
	mux.Handle("GET /api/plugins/governance/approved", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(getEnterpriseApprovedPluginsHTTP),
	))
	mux.Handle("POST /api/plugins/governance/requests", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(submitPluginAccessRequestHTTP),
	))
	registerEnterpriseKnowledgeRoutes(mux)
	mux.Handle("POST /api/assistant/daily-plan", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { dailyPlanHTTP(w, r, engine, activeChatFn) }),
	))
	mux.Handle("POST /api/assistant/actions/execute", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { executePlannedActionHTTP(w, r, engine, receipts) }),
	))
	mux.Handle("GET /api/assistant/actions", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listExecutionReceiptsHTTP(w, r, receipts) }),
	))
	mux.Handle("POST /api/assistant/recordings/{id}/extract-memories", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { extractRecordingMemoriesHTTP(w, r, engine, activeChatFn) }),
	))
	mux.Handle("GET /api/memories/candidates", projectmiddleware.RequirePermission(
		domainrec.ReadPersonMemory,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listMemoryCandidatesHTTP(w, r, engine) }),
	))
	mux.Handle("POST /api/memories/candidates/{id}/accept", projectmiddleware.RequirePermission(
		domainrec.CreatePersonMemory,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { acceptMemoryCandidateHTTP(w, r, engine) }),
	))
	mux.Handle("POST /api/memories/candidates/{id}/dismiss", projectmiddleware.RequirePermission(
		domainrec.ReadPersonMemory,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { dismissMemoryCandidateHTTP(w, r, engine) }),
	))
	mux.Handle("GET /api/commitments", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { listCommitmentsHTTP(w, r, engine) }),
	))
	mux.Handle("POST /api/commitments", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { createCommitmentHTTP(w, r, engine) }),
	))
	mux.Handle("PATCH /api/commitments/{id}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { updateCommitmentHTTP(w, r, engine) }),
	))
	mux.Handle("POST /api/commitments/{id}/convert-to-todo", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoUpdate,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { convertCommitmentToTodoHTTP(w, r, engine) }),
	))
	mux.Handle("GET /api/people/{id}/brief", projectmiddleware.RequirePermission(
		domainrec.ReadPersonMemory,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { getPersonBriefHTTP(w, r, engine) }),
	))
	mux.Handle("POST /api/assistant/attachments/parse", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { parseAttachmentHTTP(w, r, activeTranscribeFn) }),
	))
	mux.Handle("POST /api/assistant/transcribe", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { transcribeVoiceHTTP(w, r, activeTranscribeFn) }),
	))
	mux.Handle("POST /api/assistant/uploads/init", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { initUploadHTTP(w, r, docStore) }),
	))
	mux.Handle("PUT /api/assistant/uploads/{upload_id}/chunks/{index}", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { putUploadChunkHTTP(w, r, docStore) }),
	))
	mux.Handle("POST /api/assistant/uploads/{upload_id}/complete", projectmiddleware.RequirePermission(
		domaintodo.PermissionTodoRead,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { completeUploadHTTP(w, r, docStore, activeTranscribeFn) }),
	))
}

func askStream(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, streamFn StreamChatTurnFunc, docStore *assistantDocStore, mcpStore *mcpPluginStore) {
	var req askRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.invalid_request",
			Message: "invalid ask request body",
			Cause:   err,
		})
		return
	}
	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.question_required",
			Message: "question is required",
		})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)

	emit := func(event map[string]any) {
		raw, err := json.Marshal(event)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}

	if streamFn == nil {
		emit(map[string]any{"type": "error", "message": "当前未配置流式大模型，请检查录音整理模型配置。"})
		return
	}

	if err := runAgenticAskStream(r.Context(), engine, streamFn, docStore, mcpStore, req, emit); err != nil && r.Context().Err() == nil {
		emit(map[string]any{"type": "error", "message": "模型响应失败，请稍后重试。"})
	}
}

func classifySourceError(err error) string {
	if err == nil {
		return "ok"
	}
	var engErr *runtimeengine.Error
	if errors.As(err, &engErr) && (engErr.Kind == runtimeengine.ErrorForbidden || engErr.Kind == runtimeengine.ErrorUnauthenticated) {
		return "forbidden"
	}
	return "error"
}

func isBlockedTodosIntent(q string) bool {
	lower := strings.ToLower(q)
	return (strings.Contains(q, "阻塞") || strings.Contains(q, "卡住") || strings.Contains(q, "卡点") || strings.Contains(lower, "blocked")) &&
		(strings.Contains(q, "待办") || strings.Contains(q, "推进") || strings.Contains(q, "任务") || strings.Contains(lower, "todo") || strings.Contains(q, "哪些"))
}

func isOverdueTodosIntent(q string) bool {
	lower := strings.ToLower(q)
	return strings.Contains(q, "逾期") || strings.Contains(q, "过期") || strings.Contains(q, "超期") || strings.Contains(lower, "overdue")
}

func ask(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, answerFn AnswerFunc, opts ...any) {
	var chatFn ChatTurnFunc
	var docStore *assistantDocStore
	var mcpStore *mcpPluginStore
	for _, opt := range opts {
		switch v := opt.(type) {
		case ChatTurnFunc:
			chatFn = v
		case *assistantDocStore:
			docStore = v
		case *mcpPluginStore:
			mcpStore = v
		}
	}
	var req askRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.invalid_request",
			Message: "invalid ask request body",
			Cause:   err,
		})
		return
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.question_required",
			Message: "question is required",
		})
		return
	}
	req.Question = question

	ctx := r.Context()
	// Model-first agentic tool-calling path: send prompt directly to LLM, let LLM decide intent & tool calls
	if chatFn != nil {
		if resp, handled, err := runAgenticAsk(ctx, engine, chatFn, docStore, mcpStore, req); handled {
			if err != nil {
				httpresponse.WriteError(w, r, httpresponse.Failure{
					Status:  http.StatusServiceUnavailable,
					Code:    "praxis.assistant.sources_unavailable",
					Message: err.Error(),
					Cause:   err,
				})
				return
			}
			httpresponse.WriteJSON(w, http.StatusOK, resp)
			return
		}
	}

	searchTerms := extractSearchTerms(question)
	if len(searchTerms) == 0 {
		httpresponse.WriteJSON(w, http.StatusOK, askResponse{
			Question:     question,
			Answer:       "你好！我是 Praxis 个人记忆与工作助手。你可以直接问我：\n• 「我有哪些待办被阻塞了？」\n• 「Kenji 的报价和 SLA 进展如何？」\n• 「上次录音里答应过谁什么事？」",
			AnswerSource: "retrieval",
			Citations:    []citationDTO{},
		})
		return
	}
	citations := make([]citationDTO, 0, 24)
	seen := map[string]bool{}
	var counts matchedCounts
	sourceStatuses := map[string]string{}
	degradedSources := make([]string, 0)
	recordingTitles := map[string]string{}

	recordSource := func(name string, err error) {
		st := classifySourceError(err)
		sourceStatuses[name] = st
		if st != "ok" {
			degradedSources = append(degradedSources, name+":"+st)
		}
	}

	appendCitation := func(c citationDTO) bool {
		key := c.Kind + ":" + c.ID
		if seen[key] {
			return false
		}
		seen[key] = true
		citations = append(citations, c)
		return true
	}

	resolveRecordingTitle := func(recordingID string) string {
		if recordingID == "" {
			return "未命名录音"
		}
		if title, ok := recordingTitles[recordingID]; ok {
			return title
		}
		rec, err := engine.Get(ctx, domainrec.ObjectKey, recordingID)
		if err == nil {
			title := asString(rec.Fields["title"])
			if title != "" {
				recordingTitles[recordingID] = title
				return title
			}
		}
		recordingTitles[recordingID] = "录音记录"
		return "录音记录"
	}

	// Fast-path structured intent: blocked todos (M02 / K02)
	if isBlockedTodosIntent(question) && req.RecordingID == "" && req.ContactID == "" {
		page, err := engine.List(ctx, domaintodo.ObjectTodo, runtimeengine.Query{
			Pagination: runtimeengine.OffsetPage(1, 20),
			Filters:    map[string]any{domaintodo.FieldStatus: domaintodo.StatusBlocked},
			Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordSource("todos", err)
		if err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusServiceUnavailable,
				Code:    "praxis.assistant.sources_unavailable",
				Message: "待办数据源查询失败，请稍后重试。",
				Cause:   err,
			})
			return
		}
		for _, item := range page.Items {
			reason := asString(item.Fields[domaintodo.FieldBlockerReason])
			obj := asString(item.Fields[domaintodo.FieldObjective])
			excerpt := reason
			if excerpt == "" {
				excerpt = obj
			} else if obj != "" {
				excerpt = "阻塞原因：" + reason + "（" + obj + "）"
			}
			if appendCitation(citationDTO{
				Kind:        "todo",
				ID:          item.ID,
				Title:       asString(item.Fields[domaintodo.FieldTitle]),
				Excerpt:     excerpt,
				RecordingID: asString(item.Fields[domaintodo.FieldSourceRecording]),
				Status:      domaintodo.StatusBlocked,
				FactState:   "confirmed",
			}) {
				counts.Todos++
			}
		}
		answer := synthesizeAnswer(question, citations, counts, degradedSources)
		httpresponse.WriteJSON(w, http.StatusOK, askResponse{
			Question:       question,
			Answer:         answer,
			AnswerSource:   "retrieval",
			Citations:      citations,
			MatchedCounts:  counts,
			SourceStatuses: sourceStatuses,
		})
		return
	}

	// Fast-path structured intent: overdue todos (K02)
	if isOverdueTodosIntent(question) && req.RecordingID == "" && req.ContactID == "" {
		nowMs := time.Now().UTC().UnixMilli()
		page, err := engine.List(ctx, domaintodo.ObjectTodo, runtimeengine.Query{
			Pagination: runtimeengine.OffsetPage(1, 50),
			Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		recordSource("todos", err)
		if err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusServiceUnavailable,
				Code:    "praxis.assistant.sources_unavailable",
				Message: "待办数据源查询失败，请稍后重试。",
				Cause:   err,
			})
			return
		}
		for _, item := range page.Items {
			st := asString(item.Fields[domaintodo.FieldStatus])
			dueAt := asInt64(item.Fields[domaintodo.FieldDueAt])
			if st == domaintodo.StatusDone || st == domaintodo.StatusCancelled || dueAt <= 0 || dueAt > nowMs {
				continue
			}
			if appendCitation(citationDTO{
				Kind:        "todo",
				ID:          item.ID,
				Title:       asString(item.Fields[domaintodo.FieldTitle]),
				Excerpt:     asString(item.Fields[domaintodo.FieldObjective]),
				RecordingID: asString(item.Fields[domaintodo.FieldSourceRecording]),
				Status:      st,
				FactState:   "confirmed",
			}) {
				counts.Todos++
			}
		}
		answer := synthesizeAnswer(question, citations, counts, degradedSources)
		httpresponse.WriteJSON(w, http.StatusOK, askResponse{
			Question:       question,
			Answer:         answer,
			AnswerSource:   "retrieval",
			Citations:      citations,
			MatchedCounts:  counts,
			SourceStatuses: sourceStatuses,
		})
		return
	}

	// 1. Search recording summaries & action items (reading actual `segment` field per K04)
	summaryFilters := map[string]any{}
	if req.RecordingID != "" {
		summaryFilters[domainrec.FieldRecording] = req.RecordingID
	}
	page, err := listWithFallback(ctx, engine, domainrec.RecordingSummaryObject, searchTerms, []string{"text"}, summaryFilters, 6)
	recordSource("summaries", err)
	if err == nil {
		for _, item := range page.Items {
			st := asString(item.Fields["status"])
			if st == "removed" {
				continue
			}
			recID := asString(item.Fields[domainrec.FieldRecording])
			segID := asString(item.Fields["segment"])
			if segID == "" {
				segID = asString(item.Fields["source_segment"])
			}
			factState := "confirmed"
			if st == "draft" {
				factState = "draft"
			}
			if appendCitation(citationDTO{
				Kind:        "summary",
				ID:          item.ID,
				Title:       resolveRecordingTitle(recID),
				Excerpt:     asString(item.Fields["text"]),
				RecordingID: recID,
				SegmentID:   segID,
				StartMS:     asInt64(item.Fields["start_ms"]),
				EndMS:       asInt64(item.Fields["end_ms"]),
				Status:      st,
				FactState:   factState,
			}) {
				counts.Summaries++
			}
		}
	}

	page, err = listWithFallback(ctx, engine, domainrec.ActionItemObject, searchTerms, []string{"text"}, summaryFilters, 6)
	recordSource("action_items", err)
	if err == nil {
		for _, item := range page.Items {
			st := asString(item.Fields["status"])
			if st == "removed" {
				continue
			}
			recID := asString(item.Fields[domainrec.FieldRecording])
			segID := asString(item.Fields["segment"])
			if segID == "" {
				segID = asString(item.Fields["source_segment"])
			}
			factState := "confirmed"
			if st == "draft" {
				factState = "draft"
			}
			if appendCitation(citationDTO{
				Kind:        "action_item",
				ID:          item.ID,
				Title:       resolveRecordingTitle(recID),
				Excerpt:     asString(item.Fields["text"]),
				RecordingID: recID,
				SegmentID:   segID,
				StartMS:     asInt64(item.Fields["start_ms"]),
				EndMS:       asInt64(item.Fields["end_ms"]),
				Status:      st,
				FactState:   factState,
			}) {
				counts.Summaries++
			}
		}
	}

	// 2. Search transcript segments (with clickable audio timestamps)
	segFilters := map[string]any{}
	if req.RecordingID != "" {
		segFilters[domainrec.FieldRecording] = req.RecordingID
	}
	page, err = listWithFallback(ctx, engine, domainrec.TranscriptSegmentObject, searchTerms, []string{"text"}, segFilters, 8)
	recordSource("transcripts", err)
	if err == nil {
		for _, item := range page.Items {
			if isSuperseded(item.Fields) {
				continue
			}
			recID := asString(item.Fields[domainrec.FieldRecording])
			if appendCitation(citationDTO{
				Kind:        "transcript",
				ID:          item.ID,
				Title:       resolveRecordingTitle(recID),
				Excerpt:     asString(item.Fields["text"]),
				RecordingID: recID,
				SegmentID:   item.ID,
				StartMS:     asInt64(item.Fields["start_ms"]),
				EndMS:       asInt64(item.Fields["end_ms"]),
				FactState:   "confirmed",
			}) {
				counts.Transcripts++
			}
		}
	}

	// 3. Search confirmed person memories + resolve memory_evidence (K04)
	memFilters := map[string]any{}
	if req.ContactID != "" {
		memFilters[domainrec.FieldContact] = req.ContactID
	}
	page, err = listWithFallback(ctx, engine, domainrec.PersonMemoryObject, searchTerms, []string{"content"}, memFilters, 6)
	recordSource("memories", err)
	if err == nil {
		for _, item := range page.Items {
			st := asString(item.Fields["status"])
			if st == "removed" {
				continue
			}
			recID := asString(item.Fields[domainrec.FieldRecording])
			segID := asString(item.Fields["segment"])
			startMS := asInt64(item.Fields["start_ms"])
			endMS := asInt64(item.Fields["end_ms"])
			if recID == "" {
				if evPage, evErr := engine.List(ctx, domainrec.MemoryEvidenceObject, runtimeengine.Query{
					Pagination: runtimeengine.OffsetPage(1, 1),
					Filters:    map[string]any{"memory": item.ID},
				}); evErr == nil && len(evPage.Items) > 0 {
					ev := evPage.Items[0]
					recID = asString(ev.Fields[domainrec.FieldRecording])
					segID = asString(ev.Fields["segment"])
					startMS = asInt64(ev.Fields["start_ms"])
					endMS = asInt64(ev.Fields["end_ms"])
				}
			}
			title := resolveRecordingTitle(recID)
			if recID == "" {
				title = "已确认人物记忆"
			}
			if appendCitation(citationDTO{
				Kind:        "person_memory",
				ID:          item.ID,
				Title:       title,
				Excerpt:     asString(item.Fields["content"]),
				RecordingID: recID,
				SegmentID:   segID,
				StartMS:     startMS,
				EndMS:       endMS,
				Status:      st,
				FactState:   "confirmed",
			}) {
				counts.Memories++
			}
		}
	}

	// 3b. Search contacts separately from confirmed memories (K03 / M02)
	if req.RecordingID == "" {
		page, err = listWithFallback(ctx, engine, domainrec.ContactObject, searchTerms, []string{"name", "notes"}, nil, 5)
		recordSource("contacts", err)
		if err == nil {
			for _, item := range page.Items {
				if req.ContactID != "" && item.ID != req.ContactID {
					continue
				}
				if asString(item.Fields["status"]) == "deleting" {
					continue
				}
				excerpt := asString(item.Fields["notes"])
				if excerpt == "" {
					excerpt = "联系人档案（暂无备注）"
				}
				if appendCitation(citationDTO{
					Kind:      "contact",
					ID:        item.ID,
					Title:     asString(item.Fields["name"]),
					Excerpt:   excerpt,
					Status:    asString(item.Fields["status"]),
					FactState: "note",
				}) {
					counts.Contacts++
				}
			}
		}
	}

	// 4. Search personal todos
	todoFilters := map[string]any{}
	if req.RecordingID != "" {
		todoFilters[domaintodo.FieldSourceRecording] = req.RecordingID
	}
	page, err = listWithFallback(ctx, engine, domaintodo.ObjectTodo, searchTerms, []string{domaintodo.FieldTitle, domaintodo.FieldObjective, domaintodo.FieldBlockerReason}, todoFilters, 6)
	recordSource("todos", err)
	if err == nil {
		for _, item := range page.Items {
			if appendCitation(citationDTO{
				Kind:        "todo",
				ID:          item.ID,
				Title:       asString(item.Fields[domaintodo.FieldTitle]),
				Excerpt:     asString(item.Fields[domaintodo.FieldObjective]),
				RecordingID: asString(item.Fields[domaintodo.FieldSourceRecording]),
				Status:      asString(item.Fields[domaintodo.FieldStatus]),
				FactState:   "active",
			}) {
				counts.Todos++
			}
		}
	}

	// 5. Search synced external contexts
	if req.RecordingID == "" {
		page, err = listWithFallback(ctx, engine, domainctx.ObjectItem, searchTerms, []string{domainctx.FieldItemTitle, domainctx.FieldItemSummary, domainctx.FieldItemTopic}, nil, 5)
		recordSource("contexts", err)
		if err == nil {
			for _, item := range page.Items {
				if appendCitation(citationDTO{
					Kind:      "context",
					ID:        item.ID,
					Title:     asString(item.Fields[domainctx.FieldItemTitle]),
					Excerpt:   asString(item.Fields[domainctx.FieldItemSummary]),
					Status:    asString(item.Fields[domainctx.FieldItemStatus]),
					FactState: "active",
				}) {
					counts.Contexts++
				}
			}
		}
	}

	// K06: If EVERY queried source failed, return structured 503 instead of fake "empty result"
	if len(sourceStatuses) > 0 && len(degradedSources) == len(sourceStatuses) {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusServiceUnavailable,
			Code:    "praxis.assistant.sources_unavailable",
			Message: "全部数据源查询失败，请检查权限或稍后重试。",
		})
		return
	}

	answer := synthesizeAnswer(question, citations, counts, degradedSources)
	answerSource := "retrieval"
	if answerFn != nil && len(citations) > 0 {
		if llmAnswer, err := answerFn(ctx, question, formatEvidenceBlock(citations)); err == nil && strings.TrimSpace(llmAnswer) != "" {
			answer = strings.TrimSpace(llmAnswer)
			answerSource = "llm"
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, askResponse{
		Question:        question,
		Answer:          answer,
		AnswerSource:    answerSource,
		Citations:       citations,
		MatchedCounts:   counts,
		SourceStatuses:  sourceStatuses,
		DegradedSources: degradedSources,
	})
}

func formatEvidenceBlock(citations []citationDTO) string {
	var sb strings.Builder
	limit := len(citations)
	if limit > 12 {
		limit = 12
	}
	for i := 0; i < limit; i++ {
		c := citations[i]
		text := strings.TrimSpace(c.Excerpt)
		if text == "" {
			text = c.Title
		}
		if c.StartMS > 0 {
			sb.WriteString(fmt.Sprintf("- (%s/%s) [%s · %s] %s\n", c.Kind, c.FactState, c.Title, formatMS(c.StartMS), text))
		} else {
			sb.WriteString(fmt.Sprintf("- (%s/%s) [%s] %s\n", c.Kind, c.FactState, c.Title, text))
		}
	}
	return sb.String()
}

func listWithFallback(ctx context.Context, engine runtimeengine.Engine, objectKey string, terms []string, searchFields []string, filters map[string]any, limit int) (runtimeengine.Page, error) {
	for _, term := range terms {
		page, err := engine.List(ctx, objectKey, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, limit),
			Search:       term,
			SearchFields: searchFields,
			Filters:      filters,
			Sorts:        []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
		})
		if err != nil {
			return runtimeengine.Page{}, err
		}
		if len(page.Items) > 0 {
			return page, nil
		}
	}
	return runtimeengine.Page{}, nil
}

func extractSearchTerms(question string) []string {
	cleaned := strings.TrimSpace(question)
	lower := strings.ToLower(cleaned)
	// Ignore greetings, single-char noise, or pure short numbers like "1" / "hi" / "你好"
	switch lower {
	case "hi", "hello", "hey", "test", "你好", "您好", "在吗", "哈喽", "嗨", "测试":
		return nil
	}
	if len([]rune(cleaned)) < 2 {
		return nil
	}
	terms := []string{cleaned}
	replacer := strings.NewReplacer(
		"？", " ", "?", " ", "。", " ", "，", " ", ",", " ",
		"什么", " ", "哪些", " ", "怎么", " ", "多少", " ", "是谁", " ",
		"请问", " ", "帮我", " ", "查一下", " ", "一下", " ", "关于", " ",
		"的", " ", "了", " ", "是", " ", "吗", " ", "呢", " ", "在", " ", "有", " ",
	)
	for _, token := range strings.Fields(replacer.Replace(cleaned)) {
		if len([]rune(token)) >= 2 && token != cleaned {
			terms = append(terms, token)
		}
	}
	if len(terms) > 4 {
		terms = terms[:4]
	}
	return terms
}

func synthesizeAnswer(question string, citations []citationDTO, counts matchedCounts, degradedSources []string) string {
	if len(citations) == 0 {
		msg := fmt.Sprintf("围绕「%s」暂未在已授权的录音原声、人物记忆、个人待办或外部动态中检索到直接匹配记录。", question)
		if len(degradedSources) > 0 {
			msg += fmt.Sprintf("\n（注意：以下数据源本次未返回结果：%s）", strings.Join(degradedSources, "、"))
		}
		return msg
	}
	parts := make([]string, 0, 6)
	if counts.Transcripts > 0 {
		parts = append(parts, fmt.Sprintf("%d 条录音原声", counts.Transcripts))
	}
	if counts.Summaries > 0 {
		parts = append(parts, fmt.Sprintf("%d 条摘要/行动项", counts.Summaries))
	}
	if counts.Memories > 0 {
		parts = append(parts, fmt.Sprintf("%d 条已确认人物记忆", counts.Memories))
	}
	if counts.Contacts > 0 {
		parts = append(parts, fmt.Sprintf("%d 条联系人资料（非录音记忆）", counts.Contacts))
	}
	if counts.Todos > 0 {
		parts = append(parts, fmt.Sprintf("%d 条个人推进", counts.Todos))
	}
	if counts.Contexts > 0 {
		parts = append(parts, fmt.Sprintf("%d 条外部动态", counts.Contexts))
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("已围绕「%s」检索到 %s：\n", question, strings.Join(parts, "、")))
	limit := len(citations)
	if limit > 6 {
		limit = 6
	}
	for i := 0; i < limit; i++ {
		c := citations[i]
		text := strings.TrimSpace(c.Excerpt)
		if text == "" {
			text = c.Title
		}
		tag := ""
		if c.FactState == "draft" {
			tag = " [待确认草稿]"
		} else if c.Kind == "contact" {
			tag = " [联系人备注]"
		}
		if c.StartMS > 0 {
			sb.WriteString(fmt.Sprintf("%d. [%s · %s]%s %s\n", i+1, c.Title, formatMS(c.StartMS), tag, text))
		} else {
			sb.WriteString(fmt.Sprintf("%d. [%s]%s %s\n", i+1, c.Title, tag, text))
		}
	}
	if len(degradedSources) > 0 {
		sb.WriteString(fmt.Sprintf("\n注意：部分数据源未能读取（%s），以上结论仅基于已返回来源。", strings.Join(degradedSources, "、")))
	}
	return strings.TrimSpace(sb.String())
}

func formatMS(ms int64) string {
	totalSeconds := ms / 1000
	mins := totalSeconds / 60
	secs := totalSeconds % 60
	return fmt.Sprintf("%02d:%02d", mins, secs)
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
