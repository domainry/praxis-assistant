package middleware

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	identityhttp "github.com/domainry/domainry-identity-sdk/httpmiddleware"
)

const CaptureProtocol = "recorder.pcm.v1"
const ticketLifetime = 15 * time.Second
const ticketLimit = 256

// Browsers cannot supply Authorization on WebSocket upgrades. Exchange a
// single-use, path-bound subprotocol for the original credential before the
// normal Identity middleware runs. No session credential goes into the URL.
type CaptureTickets struct {
	mu      sync.Mutex
	pending map[string]captureTicket
}

type captureTicket struct {
	token, path string
	owner       captureOwner
	expires     time.Time
}

type captureOwner struct{ tenant, user string }
type ticketOwnerKey struct{}

func VerifiedStream(r *http.Request, tenant, user string) bool {
	owner, ok := r.Context().Value(ticketOwnerKey{}).(captureOwner)
	return ok && owner == (captureOwner{tenant, user})
}

func (tickets *CaptureTickets) Issue(id, token, tenant, user string) string {
	if token == "" || id == "" || tenant == "" || user == "" {
		return ""
	}
	tickets.mu.Lock()
	defer tickets.mu.Unlock()
	if len(tickets.pending) >= ticketLimit {
		return ""
	}
	if tickets.pending == nil {
		tickets.pending = make(map[string]captureTicket)
	}
	key := "ticket." + rand.Text()
	tickets.pending[key] = captureTicket{token, "/api/recording-captures/" + id + "/stream", captureOwner{tenant, user}, time.Now().Add(ticketLifetime)}
	time.AfterFunc(ticketLifetime, func() { tickets.take(key) })
	return key
}

func (tickets *CaptureTickets) take(key string) captureTicket {
	tickets.mu.Lock()
	defer tickets.mu.Unlock()
	item := tickets.pending[key]
	delete(tickets.pending, key)
	return item
}

func (tickets *CaptureTickets) ReadAccessCredential(r *http.Request) (string, error) {
	if !IsCaptureStream(r) {
		token, _ := identityhttp.BearerToken(r)
		return token, nil
	}
	values := strings.Split(strings.Join(r.Header.Values("Sec-WebSocket-Protocol"), ","), ",")
	if len(values) != 2 || strings.TrimSpace(values[0]) != CaptureProtocol ||
		r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
		return "", nil
	}
	item := tickets.take(strings.TrimSpace(values[1]))
	if r.URL.EscapedPath() != item.path || !time.Now().Before(item.expires) {
		return "", nil
	}
	// The ticket must never be negotiated as an application protocol.
	r.Header.Set("Sec-WebSocket-Protocol", CaptureProtocol)
	*r = *r.WithContext(context.WithValue(r.Context(), ticketOwnerKey{}, item.owner))
	return item.token, nil
}

func IsCaptureStream(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	id, ok := strings.CutPrefix(r.URL.Path, "/api/recording-captures/")
	id, stream := strings.CutSuffix(id, "/stream")
	return ok && stream && id != "" && !strings.Contains(id, "/")
}
