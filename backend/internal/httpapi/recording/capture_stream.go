package recording

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/logging"
	identityhttp "github.com/domainry/domainry-identity-sdk/httpmiddleware"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

const (
	streamHeaderBytes = 8
	streamPacketBytes = streamHeaderBytes + recording.CaptureFrameSamples*recording.PCMBytesPerSample
	streamBatchFrames = 25
	maxActiveStreams  = 32
	streamDeadline    = 45 * time.Second
)

func issueCaptureTicket(tickets *middleware.CaptureTickets) func(http.ResponseWriter, *http.Request, captureScope) {
	return func(w http.ResponseWriter, r *http.Request, scope captureScope) {
		token, ok := identityhttp.BearerToken(r)
		if !ok {
			writeAudioError(w, r, http.StatusUnauthorized, recording.CodeSession, "请重新登录。")
			return
		}
		ticket := tickets.Issue(scope.id, token, scope.tenant, scope.owner)
		if ticket == "" {
			writeAudioError(w, r, http.StatusTooManyRequests, recording.CodeCaptureQuota, "录音连接繁忙，请稍后重试。")
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, struct {
			Ticket string `json:"ticket"`
		}{ticket})
	}
}

type captureStreams struct {
	mu     sync.Mutex
	active map[captureScope]int
	count  int
}

func (streams *captureStreams) reserve(scope captureScope) func() {
	scope.id = ""
	streams.mu.Lock()
	defer streams.mu.Unlock()
	// The next block may begin before the previous receipt gets back.
	if streams.count >= maxActiveStreams || streams.active[scope] >= 2 {
		return nil
	}
	streams.count++
	streams.active[scope]++
	return func() {
		streams.mu.Lock()
		defer streams.mu.Unlock()
		streams.count--
		streams.active[scope]--
		if streams.active[scope] == 0 {
			delete(streams.active, scope)
		}
	}
}

func (streams *captureStreams) receive(w http.ResponseWriter, r *http.Request, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary) {
	if !middleware.VerifiedStream(r, scope.tenant, scope.owner) || r.Header.Get("Origin") == "" {
		writeAudioError(w, r, http.StatusForbidden, recording.CodeSession, "请重新申请录音连接。")
		return
	}
	release := streams.reserve(scope)
	if release == nil {
		writeAudioError(w, r, http.StatusTooManyRequests, recording.CodeCaptureQuota, "录音连接数已达上限。")
		return
	}
	defer release()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{middleware.CaptureProtocol}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	// Hijacking ends the HTTP request's cancellation semantics. Bound the
	// entire lifetime of one block, including heartbeats and storage.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), streamDeadline)
	defer cancel()
	go streamHeartbeat(ctx, conn, cancel)
	session := captureStream{conn: conn}
	defer func() {
		logging.FromContext(ctx).Info("recording_stream_ended", zap.Int64("frames", session.Frames),
			zap.Int64("missing_frames", session.Missing), zap.Int64("out_of_order", session.OutOfOrder), zap.Bool("saved", session.saved))
	}()
	conn.SetReadLimit(1024)
	var start struct {
		Type    string `json:"type"`
		Capture string `json:"capture"`
		Block   *int64 `json:"block"`
		Format  string `json:"format"`
	}
	if !session.control(ctx, &start) || start.Type != "start" || start.Capture != scope.id || start.Block == nil ||
		start.Format != "s16le-16000-mono" {
		conn.Close(websocket.StatusPolicyViolation, "invalid start")
		return
	}
	session.Block = *start.Block
	if !session.ValidStart() {
		conn.Close(websocket.StatusPolicyViolation, "invalid block")
		return
	}
	if !session.progress(ctx, "ready") {
		return
	}
	session.upload(ctx, scope, engine, media)
}

func streamHeartbeat(ctx context.Context, conn *websocket.Conn, cancel context.CancelFunc) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping, stop := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Ping(ping)
			stop()
			if err != nil {
				cancel()
				return
			}
		}
	}
}

type captureStream struct {
	recording.CaptureStream
	conn  *websocket.Conn
	saved bool
}

func (s *captureStream) control(ctx context.Context, value any) bool {
	kind, p, err := s.conn.Read(ctx)
	return err == nil && kind == websocket.MessageText && decodeCaptureJSON(bytes.NewReader(p), value) == nil
}

func (s *captureStream) send(ctx context.Context, message any) bool {
	p, err := json.Marshal(message)
	if err != nil {
		return false
	}
	write, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return s.conn.Write(write, websocket.MessageText, p) == nil
}

func (s *captureStream) progress(ctx context.Context, kind string) bool {
	return s.send(ctx, struct {
		Type      string `json:"type"`
		Next      int64  `json:"next"`
		Timestamp int64  `json:"timestamp"`
	}{kind, s.Next(), s.SampleTime()})
}

func (s *captureStream) upload(ctx context.Context, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary) {
	// A synchronous reader applies TCP backpressure. Only one bounded block
	// can be assembled, and partial streams never touch the durable draft.
	pcm := make([]byte, 0, recording.CaptureChunkSamples*recording.PCMBytesPerSample)
	defer clear(pcm[:cap(pcm)])
	var packet [streamPacketBytes + 1]byte
	s.conn.SetReadLimit(maxCaptureCheckpointBytes + 1024)
	for {
		kind, reader, err := s.conn.Reader(ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageText {
			s.commit(ctx, reader, pcm, scope, engine, media)
			return
		}
		n, err := io.ReadFull(reader, packet[:])
		if !errors.Is(err, io.ErrUnexpectedEOF) || n <= streamHeaderBytes || n > streamPacketBytes || n%recording.PCMBytesPerSample != 0 ||
			!s.Accept(int64(binary.BigEndian.Uint32(packet[:4])), int64(binary.BigEndian.Uint32(packet[4:8])), int64(n-streamHeaderBytes)/recording.PCMBytesPerSample) {
			s.send(ctx, struct {
				Type       string `json:"type"`
				Missing    int64  `json:"missing"`
				OutOfOrder int64  `json:"out_of_order"`
			}{"invalid", s.Missing, s.OutOfOrder})
			s.conn.Close(websocket.StatusPolicyViolation, "invalid frame")
			return
		}
		pcm = append(pcm, packet[streamHeaderBytes:n]...)
		if s.Frames%streamBatchFrames == 0 && !s.progress(ctx, "progress") {
			return
		}
	}
}

func (s *captureStream) commit(ctx context.Context, reader io.Reader, pcm []byte, scope captureScope, engine runtimeengine.Engine, media CaptureBoundary) {
	var end struct {
		Type       string                    `json:"type"`
		Chunk      recording.CaptureChunk    `json:"chunk"`
		Checkpoint recording.CompleteCapture `json:"checkpoint"`
	}
	if decodeCaptureJSON(reader, &end) != nil || end.Type != "finish" {
		s.conn.Close(websocket.StatusPolicyViolation, "invalid finish")
		return
	}
	end.Checkpoint.Title = strings.TrimSpace(end.Checkpoint.Title)
	if !s.Complete(end.Chunk, end.Checkpoint) {
		s.conn.Close(websocket.StatusPolicyViolation, "checkpoint mismatch")
		return
	}
	if err := storeCaptureChunk(ctx, scope, engine, media, end.Chunk, bytes.NewReader(pcm), &end.Checkpoint); err != nil {
		s.conn.Close(websocket.StatusInternalError, "block not confirmed")
		return
	}
	s.saved = true
	if s.send(ctx, struct {
		Type  string                 `json:"type"`
		Chunk recording.CaptureChunk `json:"chunk"`
	}{"saved", end.Chunk}) {
		s.conn.Close(websocket.StatusNormalClosure, "saved")
	}
}
