package contextsync

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	identitysdk "github.com/domainry/domainry-identity-sdk"
)

type streamEvent struct {
	ID        int64          `json:"id"`
	Event     string         `json:"event"`
	Payload   map[string]any `json:"payload"`
	Timestamp int64          `json:"timestamp"`
}

type tenantStreamHub struct {
	mu      sync.RWMutex
	seq     atomic.Int64
	history map[string][]streamEvent
	subs    map[string]map[chan streamEvent]struct{}
}

func newTenantStreamHub() *tenantStreamHub {
	return &tenantStreamHub{
		history: map[string][]streamEvent{},
		subs:    map[string]map[chan streamEvent]struct{}{},
	}
}

func scopeKeyFromRequest(r *http.Request) (string, bool) {
	reqID, ok := identitysdk.RequestIdentityFromContext(r.Context())
	if !ok {
		return "", false
	}
	tenant := strings.TrimSpace(reqID.Principal.TenantID)
	user := strings.TrimSpace(reqID.Principal.UserID)
	if tenant == "" || user == "" {
		return "", false
	}
	return tenant + "::" + user, true
}

func (h *tenantStreamHub) Publish(scopeKey, eventName string, payload map[string]any) streamEvent {
	ev := streamEvent{
		ID:        h.seq.Add(1),
		Event:     eventName,
		Payload:   payload,
		Timestamp: time.Now().UTC().UnixMilli(),
	}
	if scopeKey == "" {
		return ev
	}
	h.mu.Lock()
	buf := append(h.history[scopeKey], ev)
	if len(buf) > 200 {
		buf = buf[len(buf)-200:]
	}
	h.history[scopeKey] = buf
	for ch := range h.subs[scopeKey] {
		select {
		case ch <- ev:
		default:
		}
	}
	h.mu.Unlock()
	return ev
}

func (h *tenantStreamHub) Subscribe(scopeKey string, lastEventID int64) (replay []streamEvent, ch chan streamEvent, unsubscribe func()) {
	ch = make(chan streamEvent, 32)
	h.mu.Lock()
	if h.subs[scopeKey] == nil {
		h.subs[scopeKey] = map[chan streamEvent]struct{}{}
	}
	h.subs[scopeKey][ch] = struct{}{}
	if lastEventID > 0 {
		for _, ev := range h.history[scopeKey] {
			if ev.ID > lastEventID {
				replay = append(replay, ev)
			}
		}
	}
	h.mu.Unlock()
	return replay, ch, func() {
		h.mu.Lock()
		delete(h.subs[scopeKey], ch)
		if len(h.subs[scopeKey]) == 0 {
			delete(h.subs, scopeKey)
		}
		h.mu.Unlock()
	}
}

func streamContextsHTTP(w http.ResponseWriter, r *http.Request, hub *tenantStreamHub) {
	scopeKey, ok := scopeKeyFromRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var lastID int64
	rawLast := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if rawLast == "" {
		rawLast = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if rawLast != "" {
		if parsed, err := strconv.ParseInt(rawLast, 10, 64); err == nil && parsed > 0 {
			lastID = parsed
		}
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)

	writeEvent := func(ev streamEvent) {
		raw, err := json.Marshal(ev)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Event, raw)
		if flusher != nil {
			flusher.Flush()
		}
	}

	replay, ch, unsub := hub.Subscribe(scopeKey, lastID)
	defer unsub()

	// Send initial ready event + any missed events since Last-Event-ID.
	_, _ = fmt.Fprintf(w, "event: ready\ndata: {\"connected\":true,\"replayed\":%d}\n\n", len(replay))
	if flusher != nil {
		flusher.Flush()
	}
	for _, ev := range replay {
		writeEvent(ev)
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			writeEvent(ev)
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, ": heartbeat\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
