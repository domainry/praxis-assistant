package recording

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type previewModel func([]byte)

func (check previewModel) PreviewSpeech(_ context.Context, _ string, r io.Reader, size, ms int64) (recording.Transcript, error) {
	data, err := io.ReadAll(r)
	if err != nil || int64(len(data)) != size || ms != 30000 {
		return recording.Transcript{}, recording.ErrInvalidTranscript
	}
	check(data)
	speaker := "1"
	return recording.Transcript{Segments: []recording.SpeechSegment{{StartMS: 20, EndMS: 1250, Text: "临时预览正文", Speaker: &speaker}}}, nil
}

func TestPreviewIsolationAndFinalHistory(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Hour}
	const tenant, owner, id = "workspace", "person", "my-live-recording"
	payload := bytes.Repeat([]byte{0, 4}, recording.CaptureChunkSamples)
	chunk := testChunk(0, payload)
	ctx := t.Context()
	if err := store.PutCaptureChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(payload), nil); err != nil {
		t.Fatal(err)
	}
	calls := 0
	model := previewModel(func(audio []byte) {
		calls++
		if !bytes.Equal(audio[:44], captureWAVHeader(chunk.Samples)) || !bytes.Equal(audio[44:], payload) {
			t.Fatal("different PCM")
		}
	})
	for _, scope := range [][3]string{{"other", owner, id}, {tenant, "other", id}, {tenant, owner, "wrong-recording"}} {
		if _, err := store.PreviewChunk(ctx, model, scope[0], scope[1], scope[2], 0); err == nil {
			t.Fatal("cross-scope preview")
		}
	}
	if calls != 0 {
		t.Fatal("foreign audio reached model")
	}
	for range 2 {
		got, err := store.PreviewChunk(ctx, model, tenant, owner, id, 0)
		if err != nil || len(got.Items) != 1 || got.Items[0].TemporaryID != "1-2" {
			t.Fatal(got, err)
		}
	}
	_, draft, final, key := store.captureDirectories(tenant, owner, id)
	tail := []byte{4, 2}
	if err := store.PutCaptureChunk(ctx, tenant, owner, id, testChunk(1, tail), bytes.NewReader(tail), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PreviewChunk(ctx, model, tenant, owner, id, 1); err == nil {
		t.Fatal("previewed tail")
	}
	complete := recording.CompleteCapture{Title: "正式录音", Blocks: 2, Samples: chunk.Samples + 1}
	if _, err := store.PrepareCapture(ctx, tenant, owner, id, complete); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{draft, final} {
		data, err := os.ReadFile(filepath.Join(path, previewDirectory, previewName(0)))
		if err != nil || bytes.Contains(data, []byte("临时预览正文")) {
			t.Fatal("missing trace or retained text", err)
		}
	}
	if err := store.ClearCapture(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PreviewChunk(ctx, model, tenant, owner, id, 0); err == nil {
		t.Fatal("previewed completed recording")
	}
	reopened := &Store{root: store.root, maxCaptureDuration: time.Hour}
	traces, err := reopened.PreviewHistory(tenant, owner, key, 0, 1)
	if err != nil || len(traces) != 1 || len(traces.Changes(0, 1400, "更新")) != 1 {
		t.Fatal(traces, err)
	}
	if traces, err := reopened.PreviewHistory(tenant, "another-person", key, 0, 1); err != nil || len(traces) != 0 {
		t.Fatal("wrong owner")
	}
	if err := reopened.DeleteStoredAudio(ctx, tenant, owner, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(final, previewDirectory)); !os.IsNotExist(err) {
		t.Fatal("trace retained after deletion")
	}
}

func TestPreviewDoesNotHoldSaveLockOrAttachLateResult(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Hour}
	data := bytes.Repeat([]byte{1, 2}, recording.CaptureChunkSamples)
	chunk := testChunk(0, data)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := store.PutCaptureChunk(ctx, "org", "user", "test", chunk, bytes.NewReader(data), nil); err != nil {
		t.Fatal(err)
	}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := store.PreviewChunk(ctx, previewModel(func([]byte) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}), "org", "user", "test", 0)
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("preview never started")
	}
	if _, err := store.PrepareCapture(ctx, "org", "user", "test", recording.CompleteCapture{Title: "结束", Samples: chunk.Samples, Blocks: 1}); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("accepted late preview")
	}
}
