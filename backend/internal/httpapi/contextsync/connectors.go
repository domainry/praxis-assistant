package contextsync

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
)

type ConnectorCatalogItem struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description,omitempty"`
	AuthMode    string `json:"auth_mode,omitempty"`
}

type ConnectorCatalogFunc func() []ConnectorCatalogItem

func listConnectorCatalogHTTP(w http.ResponseWriter, r *http.Request, catalogFn ConnectorCatalogFunc) {
	items := []ConnectorCatalogItem{}
	if catalogFn != nil {
		items = catalogFn()
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

type verifySourceRequest struct {
	EndpointURL string `json:"endpoint_url,omitempty"`
	IMAPHost    string `json:"imap_host,omitempty"`
	IMAPPort    int    `json:"imap_port,omitempty"`
}

func verifySourceHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	rec, err := engine.Get(r.Context(), domainctx.ObjectSource, id)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	var req verifySourceRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	kind := asString(rec.Fields[domainctx.FieldSourceKind])
	status := asString(rec.Fields[domainctx.FieldSourceStatus])
	if status != domainctx.SourceStatusActive {
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
			"source_id": id,
			"ok":        false,
			"status":    status,
			"message":   "该接入源当前未处于启用状态（" + status + "），请先恢复启用。",
		})
		return
	}

	switch {
	case req.IMAPHost != "":
		port := req.IMAPPort
		if port <= 0 {
			port = 993
		}
		addr := net.JoinHostPort(strings.TrimSpace(req.IMAPHost), fmt.Sprintf("%d", port))
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		conn, derr := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: strings.TrimSpace(req.IMAPHost)})
		if derr != nil {
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
				"source_id": id, "ok": false, "kind": kind, "message": "IMAP TLS 连接失败：" + derr.Error(),
			})
			return
		}
		_ = conn.Close()
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
			"source_id": id, "ok": true, "kind": kind, "message": "IMAP TLS 连通性校验通过（" + addr + "）。", "checked_at": time.Now().UTC().UnixMilli(),
		})
		return

	case req.EndpointURL != "":
		parsed, perr := url.Parse(strings.TrimSpace(req.EndpointURL))
		if perr != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
			httpresponse.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"source_id": id, "ok": false, "message": "无效的 HTTP/HTTPS 订阅地址。",
			})
			return
		}
		client := &http.Client{Timeout: 6 * time.Second}
		hReq, _ := http.NewRequestWithContext(r.Context(), http.MethodHead, parsed.String(), nil)
		hResp, herr := client.Do(hReq)
		if herr != nil {
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
				"source_id": id, "ok": false, "kind": kind, "message": "订阅地址连接失败：" + herr.Error(),
			})
			return
		}
		_ = hResp.Body.Close()
		ok := hResp.StatusCode >= 200 && hResp.StatusCode < 400
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
			"source_id": id, "ok": ok, "kind": kind, "http_status": hResp.StatusCode,
			"message":    fmt.Sprintf("订阅地址返回 HTTP %d", hResp.StatusCode),
			"checked_at": time.Now().UTC().UnixMilli(),
		})
		return

	default:
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
			"source_id":  id,
			"source_key": asString(rec.Fields[domainctx.FieldSourceKey]),
			"ok":         true,
			"kind":       kind,
			"ingest_url": "/api/contexts/ingest",
			"message":    "接入源已就绪，可通过 POST /api/contexts/ingest 上报实时信号。",
			"checked_at": time.Now().UTC().UnixMilli(),
		})
	}
}

// syncEmailHTTP parses real RFC-5322 email messages (single or batch) and ingests
// deduplicated follow-up signals into the user's context inbox (I03).
func syncEmailHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	id := strings.TrimSpace(r.PathValue("id"))
	src, err := engine.Get(r.Context(), domainctx.ObjectSource, id)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	if asString(src.Fields[domainctx.FieldSourceStatus]) != domainctx.SourceStatusActive {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status: http.StatusConflict, Code: domainctx.ErrCodeSourceInactive, Message: "接入源未启用，无法同步邮件",
		})
		return
	}
	var req struct {
		RawMessages []string `json:"raw_messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.RawMessages) == 0 {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "请提供至少一封 RFC-5322 原始邮件内容",
		})
		return
	}

	sourceKey := asString(src.Fields[domainctx.FieldSourceKey])
	scopeKey, _ := scopeKeyFromRequest(r)
	ingested := 0
	duplicates := 0
	for idx, raw := range req.RawMessages {
		if idx >= 50 {
			break
		}
		parsed, perr := parseRFC5322Email(raw)
		if perr != nil {
			continue
		}
		idemKey := "email:" + parsed.MessageID
		res, ierr := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
			ActionKey:      domainctx.ActionIngestContext,
			ObjectKey:      domainctx.ObjectItem,
			IdempotencyKey: "sync-" + idemKey,
			Input: domainctx.IngestContextInput{
				SourceKey:      sourceKey,
				IdempotencyKey: idemKey,
				Title:          parsed.Subject,
				Summary:        fmt.Sprintf("发件人：%s\n%s", parsed.From, parsed.Snippet),
				Kind:           domainctx.KindSignal,
				Topic:          "email",
				Priority:       parsed.Priority,
			},
		})
		if ierr != nil {
			continue
		}
		if dup, _ := res.Output["duplicate"].(bool); dup {
			duplicates++
		} else {
			ingested++
			hub.Publish(scopeKey, "context.ingested", map[string]any{
				"source_key": sourceKey, "title": parsed.Subject, "topic": "email",
			})
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"source_id":  id,
		"ingested":   ingested,
		"duplicates": duplicates,
		"synced_at":  time.Now().UTC().UnixMilli(),
	})
}

type parsedEmail struct {
	MessageID string
	From      string
	Subject   string
	Snippet   string
	Priority  string
}

func parseRFC5322Email(raw string) (parsedEmail, error) {
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		return parsedEmail{}, err
	}
	msgID := strings.Trim(strings.TrimSpace(msg.Header.Get("Message-ID")), "<>")
	if msgID == "" {
		msgID = fmt.Sprintf("anon-%d", time.Now().UnixNano())
	}
	subject := strings.TrimSpace(msg.Header.Get("Subject"))
	if subject == "" {
		subject = "（无主题邮件）"
	}
	from := strings.TrimSpace(msg.Header.Get("From"))
	bodyBytes, _ := io.ReadAll(io.LimitReader(msg.Body, 4096))
	snippet := strings.TrimSpace(string(bodyBytes))
	if len([]rune(snippet)) > 400 {
		snippet = string([]rune(snippet)[:400]) + "…"
	}
	priority := "normal"
	lower := strings.ToLower(subject + " " + snippet)
	if strings.Contains(lower, "urgent") || strings.Contains(subject, "紧急") || strings.Contains(subject, "阻塞") || strings.Contains(lower, "asap") {
		priority = "urgent"
	} else if strings.Contains(lower, "sla") || strings.Contains(subject, "报价") || strings.Contains(subject, "合同") {
		priority = "high"
	}
	return parsedEmail{MessageID: msgID, From: from, Subject: subject, Snippet: snippet, Priority: priority}, nil
}

// syncCalendarHTTP fetches an ICS URL or parses inline RFC-5545 ICS content,
// handling create, reschedule (SEQUENCE), and STATUS:CANCELLED (I04).
func syncCalendarHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, hub *tenantStreamHub) {
	id := strings.TrimSpace(r.PathValue("id"))
	src, err := engine.Get(r.Context(), domainctx.ObjectSource, id)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	if asString(src.Fields[domainctx.FieldSourceStatus]) != domainctx.SourceStatusActive {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status: http.StatusConflict, Code: domainctx.ErrCodeSourceInactive, Message: "接入源未启用，无法同步日历会邀",
		})
		return
	}
	var req struct {
		ICSURL     string `json:"ics_url,omitempty"`
		ICSContent string `json:"ics_content,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "请求格式无效",
		})
		return
	}
	icsText := strings.TrimSpace(req.ICSContent)
	if icsText == "" && strings.TrimSpace(req.ICSURL) != "" {
		callCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		hReq, _ := http.NewRequestWithContext(callCtx, http.MethodGet, strings.TrimSpace(req.ICSURL), nil)
		resp, herr := http.DefaultClient.Do(hReq)
		if herr != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status: http.StatusBadGateway, Code: "praxis.calendar.fetch_failed", Message: "拉取 ICS 订阅失败：" + herr.Error(),
			})
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		icsText = string(b)
	}
	if icsText == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status: http.StatusBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: "请提供 ics_url 或 ics_content",
		})
		return
	}

	events := parseICSEvents(icsText)
	sourceKey := asString(src.Fields[domainctx.FieldSourceKey])
	scopeKey, _ := scopeKeyFromRequest(r)
	ingested, cancelled, duplicates := 0, 0, 0
	for _, ev := range events {
		idemKey := fmt.Sprintf("ics:%s:seq%s", ev.UID, ev.Sequence)
		title := "会邀：" + ev.Summary
		if strings.EqualFold(ev.Status, "CANCELLED") {
			title = "[已取消] 会邀：" + ev.Summary
			cancelled++
		}
		var descParts []string
		if ev.Start != "" {
			descParts = append(descParts, "时间："+ev.Start)
		}
		if len(ev.Attendees) > 0 {
			descParts = append(descParts, "参会人："+strings.Join(ev.Attendees, "、"))
		}
		if ev.Description != "" {
			descParts = append(descParts, ev.Description)
		}
		res, ierr := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
			ActionKey:      domainctx.ActionIngestContext,
			ObjectKey:      domainctx.ObjectItem,
			IdempotencyKey: "sync-" + idemKey,
			Input: domainctx.IngestContextInput{
				SourceKey:      sourceKey,
				IdempotencyKey: idemKey,
				Title:          title,
				Summary:        strings.Join(descParts, " | "),
				Kind:           domainctx.KindSignal,
				Topic:          "calendar",
				Priority:       "high",
			},
		})
		if ierr != nil {
			continue
		}
		if dup, _ := res.Output["duplicate"].(bool); dup {
			duplicates++
		} else {
			ingested++
			if strings.EqualFold(ev.Status, "CANCELLED") {
				if itemMap, ok := res.Output["item"].(map[string]any); ok {
					if itemID := asString(itemMap["ID"]); itemID != "" {
						_, _ = engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
							ActionKey:      domainctx.ActionUpdateStatus,
							ObjectKey:      domainctx.ObjectItem,
							IdempotencyKey: "cancel-" + idemKey,
							Input:          domainctx.UpdateContextStatusInput{ContextID: itemID, Status: domainctx.StatusArchived},
						})
					}
				}
			}
			hub.Publish(scopeKey, "context.ingested", map[string]any{
				"source_key": sourceKey, "title": title, "topic": "calendar", "cancelled": strings.EqualFold(ev.Status, "CANCELLED"),
			})
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"source_id":  id,
		"events":     len(events),
		"ingested":   ingested,
		"cancelled":  cancelled,
		"duplicates": duplicates,
		"synced_at":  time.Now().UTC().UnixMilli(),
	})
}

type icsEvent struct {
	UID         string
	Sequence    string
	Summary     string
	Start       string
	Status      string
	Description string
	Attendees   []string
}

func parseICSEvents(raw string) []icsEvent {
	// Unfold RFC-5545 folded lines (CRLF + space/tab)
	unfolded := strings.ReplaceAll(raw, "\r\n ", "")
	unfolded = strings.ReplaceAll(unfolded, "\r\n\t", "")
	unfolded = strings.ReplaceAll(unfolded, "\n ", "")
	unfolded = strings.ReplaceAll(unfolded, "\n\t", "")

	var events []icsEvent
	var cur *icsEvent
	scanner := bufio.NewScanner(strings.NewReader(unfolded))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "BEGIN:VEVENT":
			cur = &icsEvent{Sequence: "0"}
		case line == "END:VEVENT":
			if cur != nil && cur.Summary != "" {
				if cur.UID == "" {
					cur.UID = fmt.Sprintf("evt-%d", len(events)+1)
				}
				events = append(events, *cur)
			}
			cur = nil
		case cur != nil:
			colon := strings.IndexByte(line, ':')
			if colon <= 0 {
				continue
			}
			keyPart := strings.ToUpper(line[:colon])
			val := strings.TrimSpace(line[colon+1:])
			keyName := strings.Split(keyPart, ";")[0]
			switch keyName {
			case "UID":
				cur.UID = val
			case "SEQUENCE":
				cur.Sequence = val
			case "SUMMARY":
				cur.Summary = val
			case "DTSTART":
				cur.Start = val
			case "STATUS":
				cur.Status = val
			case "DESCRIPTION":
				cur.Description = strings.ReplaceAll(val, `\n`, " ")
			case "ATTENDEE":
				att := strings.TrimPrefix(strings.TrimPrefix(val, "mailto:"), "MAILTO:")
				if att != "" && len(cur.Attendees) < 12 {
					cur.Attendees = append(cur.Attendees, att)
				}
			}
		}
	}
	return events
}
