package middleware

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamTicketBinding(t *testing.T) {
	var tickets CaptureTickets
	const id = "same-origin-capture"
	issue := func() string { return tickets.Issue(id, "credential", "tenant", "person") }
	upgrade := func(capture, ticket string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "http://recorder.test/api/recording-captures/"+capture+"/stream", nil)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Protocol", CaptureProtocol+", "+ticket)
		return req
	}
	key := issue()
	req := upgrade(id, key)
	if got, err := tickets.ReadAccessCredential(req); err != nil || got != "credential" || req.Header.Get("Sec-WebSocket-Protocol") != CaptureProtocol ||
		!VerifiedStream(req, "tenant", "person") || VerifiedStream(req, "other", "person") || VerifiedStream(req, "tenant", "other") {
		t.Fatal("ticket owner or scope was lost")
	}
	expired := issue()
	tickets.mu.Lock()
	item := tickets.pending[expired]
	item.expires = time.Now()
	tickets.pending[expired] = item
	tickets.mu.Unlock()
	query := upgrade(id, issue())
	query.URL.RawQuery = "ticket=unexpected"
	conflicting := upgrade(id, issue())
	conflicting.Header.Set("Authorization", "Bearer another")
	for _, r := range []*http.Request{upgrade(id, key), upgrade(id, expired), upgrade("another-capture", issue()), query, conflicting, upgrade(id, "unknown")} {
		if got, _ := tickets.ReadAccessCredential(r); got != "" || VerifiedStream(r, "tenant", "person") {
			t.Fatal("invalid upgrade received a credential")
		}
	}
	normal := httptest.NewRequest("GET", "/api/recordings", nil)
	normal.Header.Set("Authorization", "Bearer normal")
	if got, err := tickets.ReadAccessCredential(normal); err != nil || got != "normal" {
		t.Fatal("regular request lost bearer credential")
	}
	key = issue()
	var redeemed atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if got, _ := tickets.ReadAccessCredential(upgrade(id, key)); got != "" {
				redeemed.Add(1)
			}
		})
	}
	wg.Wait()
	if redeemed.Load() != 1 {
		t.Fatal("parallel requests reused a ticket")
	}
}
