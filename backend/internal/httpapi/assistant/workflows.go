package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

// K07 & K08: Daily plan synthesis + explicit user-confirmed execution receipts.

type PlannedAction struct {
	ActionID             string `json:"action_id"`
	ActionKind           string `json:"action_kind"` // create_todo | advance_todo | follow_up
	Title                string `json:"title"`
	Reason               string `json:"reason"`
	TargetID             string `json:"target_id,omitempty"`
	TargetStatus         string `json:"target_status,omitempty"`
	Priority             string `json:"priority,omitempty"`
	RequiresConfirmation bool   `json:"requires_confirmation"`
	Status               string `json:"status"` // suggested | pending_confirmation | executed | failed | cancelled
}

type ExecutionReceipt struct {
	ReceiptID      string `json:"receipt_id"`
	IdempotencyKey string `json:"idempotency_key"`
	ActionKind     string `json:"action_kind"`
	Title          string `json:"title"`
	Status         string `json:"status"` // executed | failed | cancelled | pending_confirmation
	ExecutedBy     string `json:"executed_by"`
	BeforeStatus   string `json:"before_status,omitempty"`
	AfterStatus    string `json:"after_status,omitempty"`
	ResultID       string `json:"result_id,omitempty"`
	ErrorMessage   string `json:"error_message,omitempty"`
	Timestamp      int64  `json:"timestamp"`
}

type executionReceiptStore struct {
	mu       sync.RWMutex
	receipts map[string][]ExecutionReceipt // keyed by tenant::user
	byIdem   map[string]ExecutionReceipt   // keyed by tenant::user::idemKey
}

func newExecutionReceiptStore() *executionReceiptStore {
	return &executionReceiptStore{
		receipts: map[string][]ExecutionReceipt{},
		byIdem:   map[string]ExecutionReceipt{},
	}
}

func (s *executionReceiptStore) GetByIdempotency(scope, idem string) (ExecutionReceipt, bool) {
	if scope == "" || idem == "" {
		return ExecutionReceipt{}, false
	}
	s.mu.RLock()
	rec, ok := s.byIdem[scope+"::"+idem]
	s.mu.RUnlock()
	return rec, ok
}

func (s *executionReceiptStore) Save(scope string, rec ExecutionReceipt) {
	s.mu.Lock()
	s.receipts[scope] = append([]ExecutionReceipt{rec}, s.receipts[scope]...)
	if len(s.receipts[scope]) > 100 {
		s.receipts[scope] = s.receipts[scope][:100]
	}
	if rec.IdempotencyKey != "" {
		s.byIdem[scope+"::"+rec.IdempotencyKey] = rec
	}
	s.mu.Unlock()
}

func (s *executionReceiptStore) List(scope string) []ExecutionReceipt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.receipts[scope]
	out := make([]ExecutionReceipt, len(src))
	copy(out, src)
	return out
}

func dailyPlanHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, chatFn ChatTurnFunc) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	_ = tenant
	_ = user
	ctx := r.Context()
	nowMs := time.Now().UTC().UnixMilli()

	todosPage, _ := engine.List(ctx, domaintodo.ObjectTodo, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 50),
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	})
	signalsPage, _ := engine.List(ctx, domainctx.ObjectItem, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 30),
		Filters:    map[string]any{domainctx.FieldItemStatus: domainctx.StatusActive},
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	})

	actions := make([]PlannedAction, 0, 8)
	var evidenceLines []string
	blockedCount, overdueCount, openCount := 0, 0, 0
	for _, item := range todosPage.Items {
		st := asString(item.Fields[domaintodo.FieldStatus])
		if st == domaintodo.StatusDone || st == domaintodo.StatusCancelled {
			continue
		}
		openCount++
		title := asString(item.Fields[domaintodo.FieldTitle])
		dueAt := asInt64(item.Fields[domaintodo.FieldDueAt])
		blocker := asString(item.Fields[domaintodo.FieldBlockerReason])
		if st == domaintodo.StatusBlocked {
			blockedCount++
			evidenceLines = append(evidenceLines, fmt.Sprintf("[阻塞待办] %s（原因：%s）", title, blocker))
			actions = append(actions, PlannedAction{
				ActionID:             "act-unblock-" + item.ID,
				ActionKind:           "advance_todo",
				Title:                "解除阻塞并推进：" + title,
				Reason:               "当前已阻塞：" + blocker,
				TargetID:             item.ID,
				TargetStatus:         domaintodo.StatusInProgress,
				Priority:             "urgent",
				RequiresConfirmation: true,
				Status:               "suggested",
			})
		} else if dueAt > 0 && dueAt < nowMs {
			overdueCount++
			evidenceLines = append(evidenceLines, fmt.Sprintf("[逾期待办] %s", title))
			actions = append(actions, PlannedAction{
				ActionID:             "act-overdue-" + item.ID,
				ActionKind:           "advance_todo",
				Title:                "优先处理逾期事项：" + title,
				Reason:               "已超过截止时间",
				TargetID:             item.ID,
				TargetStatus:         domaintodo.StatusInProgress,
				Priority:             "high",
				RequiresConfirmation: true,
				Status:               "suggested",
			})
		} else if len(evidenceLines) < 12 {
			evidenceLines = append(evidenceLines, fmt.Sprintf("[进行中/已规划] %s（状态：%s）", title, st))
		}
	}

	for _, sig := range signalsPage.Items {
		if len(actions) >= 8 {
			break
		}
		title := asString(sig.Fields[domainctx.FieldItemTitle])
		summary := asString(sig.Fields[domainctx.FieldItemSummary])
		evidenceLines = append(evidenceLines, fmt.Sprintf("[外部动态] %s：%s", title, summary))
		actions = append(actions, PlannedAction{
			ActionID:             "act-sig-" + sig.ID,
			ActionKind:           "create_todo",
			Title:                title,
			Reason:               "来自外部实时动态信号：" + summary,
			TargetID:             sig.ID,
			Priority:             asString(sig.Fields[domainctx.FieldItemPriority]),
			RequiresConfirmation: true,
			Status:               "suggested",
		})
	}

	summary := fmt.Sprintf("今日共 %d 项待推进（%d 项阻塞、%d 项逾期、%d 条待处理外部动态）。所有建议动作均标记为「建议」，需你确认后才会实际执行。",
		openCount, blockedCount, overdueCount, len(signalsPage.Items))
	source := "structured"
	if chatFn != nil && len(evidenceLines) > 0 {
		turn, err := chatFn(ctx, []map[string]any{
			{"role": "system", "content": "你是 Praxis 个人工作助手。根据以下真实工作区数据，用 3-5 条简洁要点给出今日最该优先推进的计划建议。绝不编造未出现的数据，也不要声称已经替用户执行了任何操作。"},
			{"role": "user", "content": strings.Join(evidenceLines, "\n")},
		}, nil)
		if err == nil && strings.TrimSpace(turn.Content) != "" {
			summary = strings.TrimSpace(turn.Content)
			source = "llm"
		}
	}

	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"generated_at":  nowMs,
		"source":        source,
		"summary":       summary,
		"open_count":    openCount,
		"blocked_count": blockedCount,
		"overdue_count": overdueCount,
		"signal_count":  len(signalsPage.Items),
		"actions":       actions,
	})
}

func executePlannedActionHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, receipts *executionReceiptStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	scope := tenant + "::" + user

	var req struct {
		IdempotencyKey string `json:"idempotency_key"`
		ActionKind     string `json:"action_kind"` // create_todo | advance_todo | cancel
		Title          string `json:"title"`
		Objective      string `json:"objective,omitempty"`
		Priority       string `json:"priority,omitempty"`
		TargetID       string `json:"target_id,omitempty"`
		TargetStatus   string `json:"target_status,omitempty"`
		Confirmed      bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.assistant.invalid_action", Message: "invalid action payload"})
		return
	}
	if req.IdempotencyKey != "" {
		if existing, found := receipts.GetByIdempotency(scope, req.IdempotencyKey); found {
			httpresponse.WriteJSON(w, http.StatusOK, existing)
			return
		}
	}

	nowMs := time.Now().UTC().UnixMilli()
	if req.ActionKind == "cancel" {
		rec := ExecutionReceipt{
			ReceiptID:      randomJobID("rcpt"),
			IdempotencyKey: req.IdempotencyKey,
			ActionKind:     "cancel",
			Title:          req.Title,
			Status:         "cancelled",
			ExecutedBy:     "user",
			Timestamp:      nowMs,
		}
		receipts.Save(scope, rec)
		httpresponse.WriteJSON(w, http.StatusOK, rec)
		return
	}

	if !req.Confirmed {
		rec := ExecutionReceipt{
			ReceiptID:      randomJobID("rcpt"),
			IdempotencyKey: req.IdempotencyKey,
			ActionKind:     req.ActionKind,
			Title:          req.Title,
			Status:         "pending_confirmation",
			ExecutedBy:     "work_agent",
			ErrorMessage:   "变更类动作必须获得用户显式确认（confirmed=true）后方可执行",
			Timestamp:      nowMs,
		}
		httpresponse.WriteJSON(w, http.StatusConflict, rec)
		return
	}

	idem := req.IdempotencyKey
	if idem == "" {
		idem = randomJobID("exec")
	}

	switch req.ActionKind {
	case "create_todo":
		priority := strings.TrimSpace(req.Priority)
		if priority == "" {
			priority = domaintodo.PriorityNormal
		}
		res, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
			ActionKey:      domaintodo.ActionCreateTodo,
			ObjectKey:      domaintodo.ObjectTodo,
			IdempotencyKey: "plan-create-" + idem,
			Input: domaintodo.CreateTodoInput{
				Title:     strings.TrimSpace(req.Title),
				Objective: strings.TrimSpace(req.Objective),
				Status:    domaintodo.StatusPlanned,
				Priority:  priority,
				ActorKind: domaintodo.ActorWorkAgent,
			},
		})
		if err != nil {
			rec := ExecutionReceipt{
				ReceiptID: randomJobID("rcpt"), IdempotencyKey: idem, ActionKind: req.ActionKind,
				Title: req.Title, Status: "failed", ExecutedBy: "work_agent", ErrorMessage: err.Error(), Timestamp: nowMs,
			}
			receipts.Save(scope, rec)
			httpresponse.WriteJSON(w, http.StatusUnprocessableEntity, rec)
			return
		}
		todoMap, _ := res.Output["todo"].(map[string]any)
		rec := ExecutionReceipt{
			ReceiptID: randomJobID("rcpt"), IdempotencyKey: idem, ActionKind: req.ActionKind,
			Title: req.Title, Status: "executed", ExecutedBy: "work_agent",
			AfterStatus: domaintodo.StatusPlanned, ResultID: asString(todoMap["id"]), Timestamp: nowMs,
		}
		receipts.Save(scope, rec)
		httpresponse.WriteJSON(w, http.StatusOK, rec)

	case "advance_todo":
		if strings.TrimSpace(req.TargetID) == "" || strings.TrimSpace(req.TargetStatus) == "" {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.assistant.missing_target", Message: "target_id and target_status are required"})
			return
		}
		beforeStatus := ""
		if cur, err := engine.Get(r.Context(), domaintodo.ObjectTodo, req.TargetID); err == nil {
			beforeStatus = asString(cur.Fields[domaintodo.FieldStatus])
		}
		_, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
			ActionKey:      domaintodo.ActionAdvanceTodo,
			ObjectKey:      domaintodo.ObjectTodo,
			RecordID:       req.TargetID,
			IdempotencyKey: "plan-advance-" + idem,
			Input: domaintodo.AdvanceTodoInput{
				TodoID:    req.TargetID,
				ToStatus:  req.TargetStatus,
				ActorKind: domaintodo.ActorWorkAgent,
				Summary:   "经用户确认由工作助手推进：" + req.Title,
			},
		})
		if err != nil {
			rec := ExecutionReceipt{
				ReceiptID: randomJobID("rcpt"), IdempotencyKey: idem, ActionKind: req.ActionKind,
				Title: req.Title, Status: "failed", ExecutedBy: "work_agent",
				BeforeStatus: beforeStatus, ErrorMessage: err.Error(), Timestamp: nowMs,
			}
			receipts.Save(scope, rec)
			httpresponse.WriteJSON(w, http.StatusUnprocessableEntity, rec)
			return
		}
		rec := ExecutionReceipt{
			ReceiptID: randomJobID("rcpt"), IdempotencyKey: idem, ActionKind: req.ActionKind,
			Title: req.Title, Status: "executed", ExecutedBy: "work_agent",
			BeforeStatus: beforeStatus, AfterStatus: req.TargetStatus, ResultID: req.TargetID, Timestamp: nowMs,
		}
		receipts.Save(scope, rec)
		httpresponse.WriteJSON(w, http.StatusOK, rec)

	default:
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.assistant.unsupported_action", Message: "unsupported action_kind"})
	}
}

func listExecutionReceiptsHTTP(w http.ResponseWriter, r *http.Request, receipts *executionReceiptStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	items := receipts.List(tenant + "::" + user)
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

// H02: Extract evidence-grounded candidate person memories from a recording's transcript.

type MemoryCandidate struct {
	SpeakerLabel string `json:"speaker_label"`
	Category     string `json:"category"` // preference | commitment | decision | key_fact
	Content      string `json:"content"`
	Quote        string `json:"quote"`
	SegmentID    string `json:"segment_id"`
	StartMS      int64  `json:"start_ms"`
	EndMS        int64  `json:"end_ms"`
	Status       string `json:"status"` // candidate
}

func extractRecordingMemoriesHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, chatFn ChatTurnFunc) {
	recordingID := strings.TrimSpace(r.PathValue("id"))
	if recordingID == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.assistant.recording_required", Message: "recording id is required"})
		return
	}
	candidates, commitments, err := extractAndPersistRecordingMemories(r.Context(), engine, chatFn, recordingID)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "deleted") {
			status = http.StatusGone
		}
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: status, Code: "praxis.assistant.extract_failed", Message: "提取并持久化人物记忆候选失败", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"recording_id": recordingID,
		"candidates":   candidates,
		"commitments":  commitments,
		"total":        len(candidates),
	})
}

func extractMemoryCandidatesRuleBased(segments []runtimeengine.Record) []MemoryCandidate {
	var out []MemoryCandidate
	for _, seg := range segments {
		text := strings.TrimSpace(asString(seg.Fields["text"]))
		if len([]rune(text)) < 8 {
			continue
		}
		category := ""
		lower := strings.ToLower(text)
		switch {
		case strings.Contains(text, "承诺") || strings.Contains(text, "下周") || strings.Contains(text, "周五前") || strings.Contains(text, "发给你") || strings.Contains(lower, "will send") || strings.Contains(lower, "promise"):
			category = "commitment"
		case strings.Contains(text, "偏好") || strings.Contains(text, "喜欢") || strings.Contains(text, "习惯") || strings.Contains(lower, "prefer"):
			category = "preference"
		case strings.Contains(text, "确认") || strings.Contains(text, "决定") || strings.Contains(text, "底线") || strings.Contains(lower, "confirm") || strings.Contains(lower, "agreed"):
			category = "decision"
		}
		if category == "" {
			continue
		}
		speaker := asString(seg.Fields["speaker_label"])
		if speaker == "" {
			speaker = "说话人"
		}
		out = append(out, MemoryCandidate{
			SpeakerLabel: speaker,
			Category:     category,
			Content:      text,
			Quote:        text,
			SegmentID:    seg.ID,
			StartMS:      asInt64(seg.Fields["start_ms"]),
			EndMS:        asInt64(seg.Fields["end_ms"]),
			Status:       "candidate",
		})
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func extractMemoryCandidatesLLM(ctx context.Context, chatFn ChatTurnFunc, segments []runtimeengine.Record) []MemoryCandidate {
	var sb strings.Builder
	segByID := map[string]runtimeengine.Record{}
	for i, seg := range segments {
		if i >= 60 {
			break
		}
		segByID[seg.ID] = seg
		speaker := asString(seg.Fields["speaker_label"])
		if speaker == "" {
			speaker = "说话人"
		}
		sb.WriteString(fmt.Sprintf("[%s] %s: %s\n", seg.ID, speaker, strings.TrimSpace(asString(seg.Fields["text"]))))
	}
	turn, err := chatFn(ctx, []map[string]any{
		{
			"role": "system",
			"content": "从以下带 segment_id 的录音转录中提取值得沉淀的「人物记忆候选」（仅限有明确原话依据的 preference/commitment/decision/key_fact）。" +
				"仅返回 JSON 数组：[{\"segment_id\":\"...\",\"category\":\"commitment\",\"content\":\"简明记忆结论\",\"quote\":\"原话摘录\"}]。没有则返回 []。",
		},
		{"role": "user", "content": sb.String()},
	}, nil)
	if err != nil {
		return nil
	}
	raw := strings.TrimSpace(turn.Content)
	if start := strings.IndexByte(raw, '['); start >= 0 {
		if end := strings.LastIndexByte(raw, ']'); end > start {
			raw = raw[start : end+1]
		}
	}
	var parsed []struct {
		SegmentID string `json:"segment_id"`
		Category  string `json:"category"`
		Content   string `json:"content"`
		Quote     string `json:"quote"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil
	}
	var out []MemoryCandidate
	for _, p := range parsed {
		seg, ok := segByID[p.SegmentID]
		if !ok || strings.TrimSpace(p.Content) == "" {
			continue
		}
		speaker := asString(seg.Fields["speaker_label"])
		if speaker == "" {
			speaker = "说话人"
		}
		out = append(out, MemoryCandidate{
			SpeakerLabel: speaker,
			Category:     p.Category,
			Content:      strings.TrimSpace(p.Content),
			Quote:        strings.TrimSpace(p.Quote),
			SegmentID:    seg.ID,
			StartMS:      asInt64(seg.Fields["start_ms"]),
			EndMS:        asInt64(seg.Fields["end_ms"]),
			Status:       "candidate",
		})
	}
	return out
}
