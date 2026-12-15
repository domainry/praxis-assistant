package recording

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type streamStorage struct {
	CaptureBoundary
	stored chan []byte
}

func (*streamStorage) PreparedCaptureKeysAtCapacity(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}
func (m *streamStorage) PutCaptureChunk(_ context.Context, tenant, user, id string, chunk recording.CaptureChunk, r io.Reader, checkpoint *recording.CompleteCapture) error {
	pcm, err := io.ReadAll(r)
	if err != nil || tenant != "org" || user != "person" || id != "test" || checkpoint == nil || checkpoint.Samples != chunk.Samples || chunk.SHA256 != fmt.Sprintf("%x", sha256.Sum256(pcm)) {
		return fmt.Errorf("bad stream write")
	}
	m.stored <- pcm
	return nil
}

func TestCaptureStreamProtocol(t *testing.T) {
	var tickets middleware.CaptureTickets
	streams := captureStreams{active: make(map[captureScope]int)}
	media := &streamStorage{stored: make(chan []byte, 8)}
	scope := captureScope{tenant: "org", owner: "person", id: "test"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, _ := tickets.ReadAccessCredential(r); got != "credential" {
			w.WriteHeader(401)
			return
		}
		streams.receive(w, r, scope, nil, media)
	}))
	defer server.Close()
	dial := func(ctx context.Context, origin string) (*websocket.Conn, *http.Response, error) {
		key := tickets.Issue("test", "credential", "org", "person")
		return websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/recording-captures/test/stream", &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": {origin}}, Subprotocols: []string{middleware.CaptureProtocol, key},
		})
	}
	for _, origin := range []string{"", "https://other.invalid"} {
		conn, resp, err := dial(t.Context(), origin)
		if conn != nil {
			conn.CloseNow()
		}
		if err == nil || resp == nil || resp.StatusCode != 403 {
			t.Fatalf("accepted invalid origin %q: %v", origin, err)
		}
	}
	for _, mode := range []string{"ok", "gap", "duplicate", "timestamp", "lost", "checkpoint", "digest", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			conn, _, err := dial(ctx, server.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.CloseNow()
			if conn.Subprotocol() != middleware.CaptureProtocol {
				t.Fatal("wrong negotiated protocol")
			}
			write := func(data any) {
				t.Helper()
				if err := wsjson.Write(ctx, conn, data); err != nil {
					t.Fatal(err)
				}
			}
			read := func(kind string) map[string]any {
				t.Helper()
				var reply map[string]any
				if err := wsjson.Read(ctx, conn, &reply); err != nil || reply["type"] != kind {
					t.Fatalf("expected %s, got %v %v", kind, reply, err)
				}
				return reply
			}
			closure := func(code websocket.StatusCode) {
				t.Helper()
				if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != code {
					t.Fatalf("expected close %d: %v", code, err)
				}
			}
			write(map[string]any{"type": "start", "block": 0, "capture": "test", "format": "s16le-16000-mono"})
			read("ready")
			var pcm []byte
			send := func(seq, stamp, size int) {
				t.Helper()
				packet := bytes.Repeat([]byte{byte(seq + 1)}, 8+size*2)
				binary.BigEndian.PutUint32(packet, uint32(seq))
				binary.BigEndian.PutUint32(packet[4:], uint32(stamp))
				pcm = append(pcm, packet[8:]...)
				if err := conn.Write(ctx, websocket.MessageBinary, packet); err != nil {
					t.Fatal(err)
				}
			}
			send(0, 0, 320)
			switch mode {
			case "lost":
				conn.CloseNow()
				return
			case "gap", "duplicate", "timestamp", "oversize":
				seq, stamp, size, missing, unordered := 1, 320, 320, 0., 1.
				switch mode {
				case "gap":
					seq, stamp, missing = 4, 1280, 3
				case "duplicate":
					seq, stamp = 0, 0
				case "timestamp":
					stamp++
				case "oversize":
					size++
					unordered = 0
				}
				send(seq, stamp, size)
				invalid := read("invalid")
				if invalid["missing"] != missing || invalid["out_of_order"] != unordered {
					t.Fatal(invalid)
				}
				closure(websocket.StatusPolicyViolation)
				return
			}
			for i := 1; i < 25; i++ {
				send(i, i*320, 320)
			}
			progress := read("progress")
			if progress["next"] != 25. || progress["timestamp"] != 8000. {
				t.Fatal(progress)
			}
			send(25, 8000, 47)
			chunk := recording.CaptureChunk{Samples: 8047, SHA256: fmt.Sprintf("%x", sha256.Sum256(pcm))}
			checkpoint := recording.CompleteCapture{Title: "test", Samples: 8047, RecordedAt: 123, Blocks: 1}
			if mode == "checkpoint" {
				checkpoint.Samples++
			}
			if mode == "digest" {
				chunk.SHA256 = strings.Repeat("0", 64)
			}
			write(map[string]any{"type": "finish", "chunk": chunk, "checkpoint": checkpoint})
			switch mode {
			case "checkpoint":
				closure(websocket.StatusPolicyViolation)
			case "digest":
				closure(websocket.StatusInternalError)
			default:
				saved := read("saved")
				if saved["chunk"].(map[string]any)["sha256"] != chunk.SHA256 {
					t.Fatal("wrong receipt")
				}
				closure(websocket.StatusNormalClosure)
				select {
				case got := <-media.stored:
					if !bytes.Equal(got, pcm) {
						t.Fatal("pcm changed")
					}
				default:
					t.Fatal("acknowledged before durable write")
				}
			}
		})
	}
	if len(media.stored) != 0 {
		t.Fatal("unexpected commit")
	}
}

func TestCaptureStreamLimit(t *testing.T) {
	streams := captureStreams{active: make(map[captureScope]int)}
	var release []func()
	for i := range maxActiveStreams {
		scope := captureScope{tenant: "tenant", owner: fmt.Sprint(i / 2), id: fmt.Sprint(i)}
		free := streams.reserve(scope)
		if free == nil {
			t.Fatal("capacity denied")
		}
		release = append(release, free)
		scope.id = "another"
		if i%2 == 1 && streams.reserve(scope) != nil {
			t.Fatal("owner limit bypassed")
		}
	}
	if streams.reserve(captureScope{owner: "new"}) != nil {
		t.Fatal("global limit bypassed")
	}
	for _, free := range release {
		free()
	}
	if streams.count != 0 || len(streams.active) != 0 {
		t.Fatal("leaked capacity")
	}
}
