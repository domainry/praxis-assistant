package contextsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
)

type webhookEventRequest struct {
	Provider   string `json:"provider"`
	EventID    string `json:"event_id,omitempty"`
	EventType  string `json:"event_type,omitempty"` // email.received | calendar.invite | calendar.updated | calendar.cancelled | message.mentioned | agent.progress | agent.blocker
	OccurredAt int64  `json:"occurred_at,omitempty"`
	Title      string `json:"title,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Sender     string `json:"sender,omitempty"`
	Topic      string `json:"topic,omitempty"`
	Priority   string `json:"priority,omitempty"`
	RawRFC822  string `json:"raw_rfc822,omitempty"`
	RawICS     string `json:"raw_ics,omitempty"`
}

func mapEventTypeToKind(eventType string) string {
	switch strings.ToLower(strings.TrimSpace(eventType)) {
	case "agent.blocker", "incident.opened", "alert.fired":
		return domainctx.KindBlocker
	case "agent.progress", "issue.updated", "pr.merged":
		return domainctx.KindProgress
	case "decision.recorded", "approval.completed":
		return domainctx.KindDecision
	case "lead.created", "deal.updated":
		return domainctx.KindLead
	default:
		return domainctx.KindSignal
	}
}

func ingestWebhookEventHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	var req webhookEventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.context.invalid_event",
			Message: "invalid webhook event payload",
			Cause:   err,
		})
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = "external_plugin"
	}
	sourceKey := "plugin-" + sanitizeKeySegment(provider)
	sourceName := "事件订阅 · " + provider

	// Ensure provider context_source exists (idempotent, no per-user timer)
	if _, err := ensureSourceByKey(r, engine, sourceKey, sourceName, "由 "+provider+" Webhook/事件推送自动触发入流（零轮询）"); err != nil {
		writeEngineError(w, r, err)
		return
	}

	title := strings.TrimSpace(req.Title)
	summary := strings.TrimSpace(req.Summary)
	topic := strings.TrimSpace(req.Topic)
	if topic == "" {
		topic = provider
	}
	priority := strings.TrimSpace(req.Priority)
	if priority == "" {
		priority = "normal"
	}
	kind := mapEventTypeToKind(req.EventType)

	// Optional RFC822 email event parsing
	if strings.TrimSpace(req.RawRFC822) != "" {
		if parsedTitle, parsedSummary, parsedFrom := parseQuickRFC822(req.RawRFC822); parsedTitle != "" || parsedSummary != "" {
			if title == "" {
				title = parsedTitle
			}
			if summary == "" {
				summary = parsedSummary
			}
			if req.Sender == "" {
				req.Sender = parsedFrom
			}
		}
	}

	// Optional ICS calendar invite / reschedule / cancel event parsing
	if strings.TrimSpace(req.RawICS) != "" {
		if icsSummary, icsDesc, icsStatus, icsUID := parseQuickICS(req.RawICS); icsSummary != "" {
			if title == "" {
				if strings.EqualFold(icsStatus, "CANCELLED") {
					title = "【已取消】" + icsSummary
				} else {
					title = "会邀：" + icsSummary
				}
			}
			if summary == "" {
				summary = icsDesc
			}
			if req.EventID == "" && icsUID != "" {
				req.EventID = icsUID + ":" + strings.ToLower(icsStatus)
			}
		}
	}

	if title == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.context.event_title_required",
			Message: "event title (or raw_rfc822/raw_ics) is required",
		})
		return
	}
	if summary == "" {
		summary = title
	}
	if sender := strings.TrimSpace(req.Sender); sender != "" && !strings.Contains(summary, sender) {
		summary = fmt.Sprintf("来自 %s：%s", sender, summary)
	}

	eventID := strings.TrimSpace(req.EventID)
	if eventID == "" {
		sum := sha256.Sum256([]byte(provider + "|" + req.EventType + "|" + title + "|" + summary))
		eventID = hex.EncodeToString(sum[:])[:24]
	}
	idempotencyKey := fmt.Sprintf("evt:%s:%s", sanitizeKeySegment(provider), eventID)
	if len(idempotencyKey) > 155 {
		idempotencyKey = idempotencyKey[:155]
	}

	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ObjectKey:      domainctx.ObjectItem,
		ActionKey:      domainctx.ActionIngestContext,
		IdempotencyKey: idempotencyKey,
		Input: domainctx.IngestContextInput{
			SourceKey:      sourceKey,
			IdempotencyKey: idempotencyKey,
			Title:          title,
			Summary:        summary,
			Kind:           kind,
			Topic:          topic,
			Priority:       priority,
		},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}

	outMap := result.Output
	if scope, ok := scopeKeyFromRequest(r); ok && hub != nil {
		hub.Publish(scope, "context.ingested", map[string]any{
			"provider":        provider,
			"event_type":      req.EventType,
			"idempotency_key": idempotencyKey,
			"title":           title,
			"item":            outMap,
		})
	}
	httpresponse.WriteJSON(w, http.StatusAccepted, map[string]any{
		"accepted":        true,
		"delivery_mode":   "event_driven_webhook",
		"provider":        provider,
		"source_key":      sourceKey,
		"idempotency_key": idempotencyKey,
		"result":          outMap,
	})
}

func syncActiveSessionHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	var body struct {
		Events []webhookEventRequest `json:"events,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	srcPage, err := engine.List(r.Context(), domainctx.ObjectSource, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 50),
		Filters:    map[string]any{domainctx.FieldSourceStatus: domainctx.SourceStatusActive},
	})
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	nowMs := time.Now().UTC().UnixMilli()
	syncedSources := make([]string, 0, len(srcPage.Items))
	for _, s := range srcPage.Items {
		syncedSources = append(syncedSources, asString(s.Fields[domainctx.FieldSourceKey]))
		_, _ = engine.Update(r.Context(), domainctx.ObjectSource, s.ID, map[string]any{
			domainctx.FieldLastSyncedAt: nowMs,
		})
	}

	if scope, ok := scopeKeyFromRequest(r); ok && hub != nil {
		hub.Publish(scope, "context.synced", map[string]any{
			"mode":         "active_session_on_demand",
			"source_count": len(syncedSources),
			"synced_at":    nowMs,
		})
	}

	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"mode":            "event_driven_with_active_fallback",
		"per_user_timers": 0,
		"webhook_ingress": "/api/contexts/events/webhook",
		"active_sources":  syncedSources,
		"synced_at":       nowMs,
	})
}

func ensureSourceByKey(r *http.Request, engine runtimeengine.Engine, key, name, desc string) (runtimeengine.Record, error) {
	page, err := engine.List(r.Context(), domainctx.ObjectSource, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 1),
		Filters:    map[string]any{domainctx.FieldSourceKey: key},
	})
	if err == nil && len(page.Items) > 0 {
		return page.Items[0], nil
	}
	return engine.Create(r.Context(), domainctx.ObjectSource, map[string]any{
		domainctx.FieldSourceKey:    key,
		domainctx.FieldSourceName:   name,
		domainctx.FieldSourceKind:   "external_agent",
		domainctx.FieldSourceStatus: domainctx.SourceStatusActive,
		domainctx.FieldSourceDesc:   desc,
	})
}

func sanitizeKeySegment(raw string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := strings.Trim(sb.String(), "_-")
	if out == "" {
		return "plugin"
	}
	if len(out) > 40 {
		return out[:40]
	}
	return out
}

func parseQuickRFC822(raw string) (subject, body, from string) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	inBody := false
	var bodyLines []string
	for _, line := range lines {
		if !inBody {
			if strings.TrimSpace(line) == "" {
				inBody = true
				continue
			}
			lower := strings.ToLower(line)
			if strings.HasPrefix(lower, "subject:") {
				subject = strings.TrimSpace(line[len("subject:"):])
			} else if strings.HasPrefix(lower, "from:") {
				from = strings.TrimSpace(line[len("from:"):])
			}
		} else {
			if strings.TrimSpace(line) != "" {
				bodyLines = append(bodyLines, strings.TrimSpace(line))
			}
			if len(bodyLines) >= 6 {
				break
			}
		}
	}
	return subject, strings.Join(bodyLines, " "), from
}

func parseQuickICS(raw string) (summary, desc, status, uid string) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "SUMMARY:"):
			summary = strings.TrimSpace(strings.TrimPrefix(trimmed, "SUMMARY:"))
		case strings.HasPrefix(trimmed, "DESCRIPTION:"):
			desc = strings.TrimSpace(strings.TrimPrefix(trimmed, "DESCRIPTION:"))
		case strings.HasPrefix(trimmed, "STATUS:"):
			status = strings.TrimSpace(strings.TrimPrefix(trimmed, "STATUS:"))
		case strings.HasPrefix(trimmed, "UID:"):
			uid = strings.TrimSpace(strings.TrimPrefix(trimmed, "UID:"))
		}
	}
	return summary, desc, status, uid
}
