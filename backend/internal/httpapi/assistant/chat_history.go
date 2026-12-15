package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
)

const (
	defaultChatPageLimit = 20
	maxChatPageLimit     = 60
	maxSessionTurns      = 500
)

type ChatAttachmentMeta struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
}

type ChatMentionMeta struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

type ChatTurnRecord struct {
	TurnIndex     int                  `json:"turn_index"`
	MessageID     string               `json:"message_id"`
	CreatedAt     int64                `json:"created_at"`
	UserText      string               `json:"user_text"`
	AssistantText string               `json:"assistant_text"`
	Attachments   []ChatAttachmentMeta `json:"attachments,omitempty"`
	Mentions      []ChatMentionMeta    `json:"mentions,omitempty"`
	ToolsUsed     []string             `json:"tools_used,omitempty"`
	Citations     []citationDTO        `json:"citations,omitempty"`
	Model         string               `json:"model,omitempty"`
}

type ChatTurnIndexEntry struct {
	TurnIndex        int    `json:"turn_index"`
	MessageID        string `json:"message_id"`
	CreatedAt        int64  `json:"created_at"`
	UserPreview      string `json:"user_preview"`
	AssistantPreview string `json:"assistant_preview"`
	AttachmentCount  int    `json:"attachment_count"`
}

type chatSessionPayload struct {
	SessionID string           `json:"session_id"`
	UpdatedAt int64            `json:"updated_at"`
	Turns     []ChatTurnRecord `json:"turns"`
}

type chatHistoryStore struct {
	mu    sync.RWMutex
	blob  ObjectBlobStore
	cache map[string][]ChatTurnRecord
}

func newChatHistoryStore(blob ObjectBlobStore) *chatHistoryStore {
	return &chatHistoryStore{
		blob:  blob,
		cache: map[string][]ChatTurnRecord{},
	}
}

func sanitizeSessionID(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "default"
	}
	var b strings.Builder
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	if b.Len() > 64 {
		return b.String()[:64]
	}
	return b.String()
}

func chatSessionObjectKey(tenantID, userID, sessionID string) string {
	return "assistant-sessions/" + sanitizePathPart(tenantID) + "/" + sanitizePathPart(userID) + "/" + sanitizeSessionID(sessionID) + ".json"
}

func sanitizePathPart(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "anonymous"
	}
	return strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(clean)
}

func (s *chatHistoryStore) loadTurns(ctx context.Context, tenantID, userID, sessionID string) []ChatTurnRecord {
	key := chatSessionObjectKey(tenantID, userID, sessionID)
	s.mu.RLock()
	cached, ok := s.cache[key]
	s.mu.RUnlock()
	if ok {
		cp := make([]ChatTurnRecord, len(cached))
		copy(cp, cached)
		return cp
	}
	if s.blob == nil {
		return nil
	}
	raw, err := s.blob.GetObject(ctx, key)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var payload chatSessionPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	s.mu.Lock()
	s.cache[key] = payload.Turns
	s.mu.Unlock()
	cp := make([]ChatTurnRecord, len(payload.Turns))
	copy(cp, payload.Turns)
	return cp
}

func (s *chatHistoryStore) saveTurns(ctx context.Context, tenantID, userID, sessionID string, turns []ChatTurnRecord) error {
	key := chatSessionObjectKey(tenantID, userID, sessionID)
	if len(turns) > maxSessionTurns {
		turns = turns[len(turns)-maxSessionTurns:]
	}
	for i := range turns {
		turns[i].TurnIndex = i + 1
	}
	cp := make([]ChatTurnRecord, len(turns))
	copy(cp, turns)
	s.mu.Lock()
	s.cache[key] = cp
	s.mu.Unlock()
	if s.blob == nil {
		return nil
	}
	data, err := json.Marshal(chatSessionPayload{
		SessionID: sanitizeSessionID(sessionID),
		UpdatedAt: time.Now().UnixMilli(),
		Turns:     cp,
	})
	if err != nil {
		return err
	}
	return s.blob.PutObject(ctx, key, data, "application/json")
}

func (s *chatHistoryStore) upsertTurn(ctx context.Context, tenantID, userID, sessionID string, rec ChatTurnRecord) (ChatTurnRecord, int, error) {
	turns := s.loadTurns(ctx, tenantID, userID, sessionID)
	if rec.MessageID == "" {
		rec.MessageID = "turn_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	if rec.CreatedAt <= 0 {
		rec.CreatedAt = time.Now().UnixMilli()
	}
	replaced := false
	for i := range turns {
		if turns[i].MessageID == rec.MessageID {
			rec.TurnIndex = i + 1
			turns[i] = rec
			replaced = true
			break
		}
	}
	if !replaced {
		rec.TurnIndex = len(turns) + 1
		turns = append(turns, rec)
	}
	if err := s.saveTurns(ctx, tenantID, userID, sessionID, turns); err != nil {
		return ChatTurnRecord{}, 0, err
	}
	return turns[len(turns)-1], len(turns), nil
}

func (s *chatHistoryStore) clearSession(ctx context.Context, tenantID, userID, sessionID string) error {
	key := chatSessionObjectKey(tenantID, userID, sessionID)
	s.mu.Lock()
	delete(s.cache, key)
	s.mu.Unlock()
	if s.blob == nil {
		return nil
	}
	return s.blob.DeletePrefix(ctx, key)
}

func previewSnippet(raw string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "…"
}

func sliceTurnsPage(turns []ChatTurnRecord, beforeID, afterID, aroundID string, limit int) (items []ChatTurnRecord, hasOlder, hasNewer bool, anchorID string) {
	n := len(turns)
	if n == 0 {
		return []ChatTurnRecord{}, false, false, ""
	}
	if limit <= 0 {
		limit = defaultChatPageLimit
	}
	if limit > maxChatPageLimit {
		limit = maxChatPageLimit
	}

	findIdx := func(id string) int {
		for i := range turns {
			if turns[i].MessageID == id {
				return i
			}
		}
		return -1
	}

	if aroundID != "" {
		idx := findIdx(aroundID)
		if idx >= 0 {
			half := limit / 2
			start := idx - half
			end := start + limit
			if start < 0 {
				start = 0
				end = min(n, limit)
			}
			if end > n {
				end = n
				start = max(0, end-limit)
			}
			return turns[start:end], start > 0, end < n, aroundID
		}
	}
	if beforeID != "" {
		idx := findIdx(beforeID)
		if idx >= 0 {
			end := idx
			start := max(0, end-limit)
			return turns[start:end], start > 0, end < n, ""
		}
	}
	if afterID != "" {
		idx := findIdx(afterID)
		if idx >= 0 {
			start := min(n, idx+1)
			end := min(n, start+limit)
			return turns[start:end], start > 0, end < n, ""
		}
	}

	// Default: latest `limit` turns
	start := max(0, n-limit)
	return turns[start:n], start > 0, false, ""
}

func sessionScope(r *http.Request) (tenantID, userID, sessionID string) {
	tenant, user, _ := callerScope(r.Context())
	return tenant, user, sanitizeSessionID(r.PathValue("id"))
}

func handleGetTurnsIndex(w http.ResponseWriter, r *http.Request, store *chatHistoryStore) {
	tenantID, userID, sessionID := sessionScope(r)
	turns := store.loadTurns(r.Context(), tenantID, userID, sessionID)
	entries := make([]ChatTurnIndexEntry, len(turns))
	for i, t := range turns {
		entries[i] = ChatTurnIndexEntry{
			TurnIndex:        t.TurnIndex,
			MessageID:        t.MessageID,
			CreatedAt:        t.CreatedAt,
			UserPreview:      previewSnippet(t.UserText, 64),
			AssistantPreview: previewSnippet(t.AssistantText, 110),
			AttachmentCount:  len(t.Attachments),
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"session_id":  sessionID,
		"total_turns": len(entries),
		"turns":       entries,
	})
}

func handleGetSessionMessages(w http.ResponseWriter, r *http.Request, store *chatHistoryStore) {
	tenantID, userID, sessionID := sessionScope(r)
	turns := store.loadTurns(r.Context(), tenantID, userID, sessionID)
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, hasOlder, hasNewer, anchor := sliceTurnsPage(
		turns,
		strings.TrimSpace(q.Get("before")),
		strings.TrimSpace(q.Get("after")),
		strings.TrimSpace(q.Get("around")),
		limit,
	)
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"session_id":  sessionID,
		"total_turns": len(turns),
		"has_older":   hasOlder,
		"has_newer":   hasNewer,
		"anchor_id":   anchor,
		"turns":       items,
	})
}

func handleUpsertSessionTurn(w http.ResponseWriter, r *http.Request, store *chatHistoryStore) {
	tenantID, userID, sessionID := sessionScope(r)
	var input ChatTurnRecord
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		httpresponse.WriteJSON(w, http.StatusBadRequest, map[string]any{"code": "praxis.invalid_input", "message": "消息格式无效"})
		return
	}
	if strings.TrimSpace(input.UserText) == "" && strings.TrimSpace(input.AssistantText) == "" {
		httpresponse.WriteJSON(w, http.StatusBadRequest, map[string]any{"code": "praxis.invalid_input", "message": "消息内容不能为空"})
		return
	}
	saved, total, err := store.upsertTurn(r.Context(), tenantID, userID, sessionID, input)
	if err != nil {
		httpresponse.WriteJSON(w, http.StatusInternalServerError, map[string]any{"code": "praxis.storage_failed", "message": "保存会话记录失败"})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"session_id":  sessionID,
		"total_turns": total,
		"turn":        saved,
	})
}

func handleClearSession(w http.ResponseWriter, r *http.Request, store *chatHistoryStore) {
	tenantID, userID, sessionID := sessionScope(r)
	if err := store.clearSession(r.Context(), tenantID, userID, sessionID); err != nil {
		httpresponse.WriteJSON(w, http.StatusInternalServerError, map[string]any{"code": "praxis.storage_failed", "message": "清空会话失败"})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"session_id": sessionID, "cleared": true})
}
