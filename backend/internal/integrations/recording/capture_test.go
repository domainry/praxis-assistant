package recording

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestCaptureSurvivesRestartAndReplaysAfterFinalization(t *testing.T) {
	root := t.TempDir()
	store := func() *Store {
		return &Store{root: root, maxCaptureDuration: 2 * time.Minute}
	}
	const tenant, owner, id = "tenant-a", "user-a", "capture-case-000001"
	full := bytes.Repeat([]byte{1, 2}, recording.CaptureChunkSamples)
	tail := []byte{3, 4, 5, 6}
	first, last := testChunk(0, full), testChunk(1, tail)
	before := store()
	if err := before.PutCaptureChunk(t.Context(), tenant, owner, id, first, bytes.NewReader(full), nil); err != nil {
		t.Fatal(err)
	}
	_, draft, final, _ := before.captureDirectories(tenant, owner, id)
	started, err := firstChunkReceivedAt(draft)
	if err != nil || started <= 0 {
		t.Fatalf("missing first chunk timing: %d, %v", started, err)
	}
	restarted := store()
	if err := restarted.PutCaptureChunk(t.Context(), tenant, owner, id, first, bytes.NewReader(full), nil); err != nil {
		t.Fatal(err)
	}
	timeline := recording.CaptureTimeline{
		Gaps:      []recording.CaptureGap{{AfterSamples: 16000, DurationMS: 2510, Kind: recording.CaptureInterrupted}, {AfterSamples: 32000, DurationMS: 1200, Kind: recording.CapturePaused}},
		EndReason: recording.CaptureDeviceEnded,
	}
	complete := recording.CompleteCapture{Title: "录音", Blocks: 2, Samples: last.Offset + last.Samples, Timeline: timeline}
	_, err = restarted.PrepareCapture(t.Context(), tenant, owner, id, complete)
	expectAudioFailureCode(t, err, recording.CodeCaptureSequence)
	if err := restarted.PutCaptureChunk(t.Context(), tenant, owner, id, last, bytes.NewReader(tail), nil); err != nil {
		t.Fatal(err)
	}
	result, err := restarted.PrepareCapture(t.Context(), tenant, owner, id, complete)
	if err != nil {
		t.Fatal(err)
	}
	if result.DurationMS != 30_001 || result.WAVBytes != int64(44+len(full)+len(tail)) {
		t.Fatalf("bad WAV metadata: %+v", result)
	}
	if err := restarted.ClearCapture(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	saved, err := readCaptureManifest(final)
	if err != nil || saved.FirstChunkReceivedAt != started {
		t.Fatalf("first chunk timing changed after replay and finalization: %d, %v", saved.FirstChunkReceivedAt, err)
	}
	after := store()
	read, err := after.CaptureTimeline(tenant, owner, result.StorageKey)
	if err != nil || !slices.Equal(read.Gaps, timeline.Gaps) || read.EndReason != timeline.EndReason {
		t.Fatalf("capture timing did not survive finalization and restart: %+v, %v", read, err)
	}
	if _, err := after.CaptureTimeline(tenant, "another-owner", result.StorageKey); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cross-owner capture timing: %v", err)
	}
	replayed, err := after.PrepareCapture(t.Context(), tenant, owner, id, complete)
	if err != nil || replayed != result {
		t.Fatalf("finalize replay changed audio: %+v, %v", replayed, err)
	}
	if err := after.PutCaptureChunk(t.Context(), tenant, owner, id, last, bytes.NewReader(tail), nil); err != nil {
		t.Fatal(err)
	}
	changed := complete
	changed.Title = "另一个标题"
	_, err = after.PrepareCapture(t.Context(), tenant, owner, id, changed)
	expectAudioFailureCode(t, err, recording.CodeCaptureSequence)
	changed = complete
	changed.Timeline.Gaps = append(slices.Clone(complete.Timeline.Gaps), recording.CaptureGap{AfterSamples: complete.Samples + 1, DurationMS: 1900, Kind: recording.CaptureInterrupted})
	_, err = after.PrepareCapture(t.Context(), tenant, owner, id, changed)
	expectAudioFailureCode(t, err, recording.CodeInvalidInput)
	changed = complete
	changed.Timeline.EndReason = recording.CaptureDraftEnded
	_, err = after.PrepareCapture(t.Context(), tenant, owner, id, changed)
	expectAudioFailureCode(t, err, recording.CodeCaptureSequence)

	wav, _, err := after.Open(tenant, owner, result.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	defer wav.Close()
	contents, err := io.ReadAll(wav)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents[:4]) != "RIFF" || binary.LittleEndian.Uint32(contents[40:44]) != uint32(len(full)+len(tail)) ||
		!bytes.Equal(contents[44:44+len(full)], full) || !bytes.Equal(contents[44+len(full):], tail) {
		t.Fatal("rendered WAV does not match the uploaded PCM samples")
	}
}

func TestCaptureReplayDoesNotConfirmDamagedWAV(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "capture-integrity"
	pcm := bytes.Repeat([]byte{1, 2}, 16000)
	chunk := testChunk(0, pcm)
	complete := recording.CompleteCapture{Title: "录音", Blocks: 1, Samples: chunk.Samples}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), &complete); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PrepareCapture(t.Context(), tenant, owner, id, complete); err != nil {
		t.Fatal(err)
	}
	version, err := store.CaptureDraftVersion(t.Context(), tenant, owner, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ClearCapture(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	_, _, final, _ := store.captureDirectories(tenant, owner, id)
	path := filepath.Join(final, "normalized.wav")
	wav, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wav[recording.WAVHeaderBytes] ^= 1
	if err := os.WriteFile(path, wav, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = store.PrepareCapture(t.Context(), tenant, owner, id, complete)
	expectAudioFailureCode(t, err, recording.CodeCaptureChecksum)
	_, _, err = store.PrepareCaptureRecovery(t.Context(), tenant, owner, id, version.Revision)
	expectAudioFailureCode(t, err, recording.CodeCaptureChecksum)
	_, err = store.CaptureDraftVersion(t.Context(), tenant, owner, id)
	expectAudioFailureCode(t, err, recording.CodeCaptureChecksum)
	expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), nil), recording.CodeCaptureChecksum)
}

func TestCaptureReplayRepairsTheExactWAVFromRetainedDraft(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "capture-repair"
	pcm := bytes.Repeat([]byte{1, 2}, 16000)
	chunk := testChunk(0, pcm)
	complete := recording.CompleteCapture{Title: "录音", Blocks: 1, Samples: chunk.Samples}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), &complete); err != nil {
		t.Fatal(err)
	}
	before, err := store.PrepareCapture(t.Context(), tenant, owner, id, complete)
	if err != nil {
		t.Fatal(err)
	}
	_, draft, final, _ := store.captureDirectories(tenant, owner, id)
	path := filepath.Join(final, "normalized.wav")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if after, err := store.PrepareCapture(t.Context(), tenant, owner, id, complete); err != nil || after != before {
		t.Fatalf("replay did not restore the original recording: %+v, %v", after, err)
	}
	wav, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(wav, append(captureWAVHeader(chunk.Samples), pcm...)) {
		t.Fatalf("restored WAV differs from original PCM: %v", err)
	}
	if err := os.WriteFile(filepath.Join(draft, captureChunkName(chunk)), []byte{1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, recording.WAVHeaderBytes); err != nil {
		t.Fatal(err)
	}
	_, err = store.PrepareCapture(t.Context(), tenant, owner, id, complete)
	expectAudioFailureCode(t, err, recording.CodeCaptureChecksum)
	if info, err := os.Stat(path); err != nil || info.Size() != recording.WAVHeaderBytes {
		t.Fatalf("a corrupt draft must not replace the saved file: %v", err)
	}
}

func TestCaptureRejectsAlteredAndOutOfOrderChunksAndOtherOwners(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: 2 * time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "capture-case-000002"
	full := bytes.Repeat([]byte{1, 2}, recording.CaptureChunkSamples)
	first := testChunk(0, full)
	tail := []byte{3, 4}
	last := testChunk(1, tail)
	expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), tenant, owner, id, last, bytes.NewReader(tail), nil), recording.CodeCaptureSequence)
	invalid := bytes.Repeat([]byte{3, 4}, recording.CaptureChunkSamples)
	expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), tenant, owner, id, first, bytes.NewReader(invalid), nil), recording.CodeCaptureChecksum)
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, first, bytes.NewReader(full), nil); err != nil {
		t.Fatal(err)
	}
	expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), tenant, owner, id, testChunk(0, invalid), bytes.NewReader(invalid), nil), recording.CodeCaptureSequence)

	for _, scope := range [][2]string{{"tenant-a", "user-b"}, {"tenant-b", "user-a"}} {
		expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), scope[0], scope[1], id, last, bytes.NewReader(tail), nil), recording.CodeCaptureSequence)
	}
	if err := store.ClearCapture(tenant, "user-b", id); err != nil {
		t.Fatal(err)
	}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, last, bytes.NewReader(tail), nil); err != nil {
		t.Fatal(err)
	}
	expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), tenant, owner, id, testChunk(2, tail), bytes.NewReader(tail), nil), recording.CodeCaptureSequence)
}

func TestCaptureRefreshesProgressAfterDirectoryChangesAndVerifiesEveryChunkOnSave(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: 2 * time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "capture-progress"
	pcm := bytes.Repeat([]byte{1, 2}, recording.CaptureChunkSamples)
	first, second, third := testChunk(0, pcm), testChunk(1, pcm), testChunk(2, pcm)
	put := func(chunk recording.CaptureChunk) error {
		return store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), nil)
	}
	if err := put(first); err != nil {
		t.Fatal(err)
	}
	if err := put(second); err != nil {
		t.Fatal(err)
	}
	_, draft, _, _ := store.captureDirectories(tenant, owner, id)
	firstPath := filepath.Join(draft, captureChunkName(first))
	if err := os.Remove(firstPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(draft, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := put(third); err == nil {
		t.Fatal("the changed directory hid a missing earlier chunk")
	}
	if err := os.WriteFile(firstPath, pcm, 0600); err != nil {
		t.Fatal(err)
	}
	if err := put(third); err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(pcm)
	tampered[0] ^= 1
	if err := os.WriteFile(firstPath, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := store.PrepareCapture(t.Context(), tenant, owner, id, recording.CompleteCapture{
		Title: "持续采集测试", Blocks: 3, Samples: 3 * recording.CaptureChunkSamples,
	})
	expectAudioFailureCode(t, err, recording.CodeCaptureChecksum)
}

func TestCaptureReplayRestoresCorruptedChunkBeforeAcknowledging(t *testing.T) {
	for _, replayed := range []int{0, 1} {
		t.Run(fmt.Sprintf("sequence-%d", replayed), func(t *testing.T) {
			store := &Store{root: t.TempDir(), maxCaptureDuration: 2 * time.Minute}
			const tenant, owner, id = "tenant-a", "user-a", "replay-damaged-capture"
			payloads := [][]byte{bytes.Repeat([]byte{1, 2}, recording.CaptureChunkSamples), {3, 4, 5, 6}}
			put := func(sequence int, pcm []byte) error {
				return store.PutCaptureChunk(t.Context(), tenant, owner, id, testChunk(int64(sequence), pcm), bytes.NewReader(pcm), nil)
			}
			for sequence, pcm := range payloads {
				if err := put(sequence, pcm); err != nil {
					t.Fatal(err)
				}
			}
			_, draft, _, _ := store.captureDirectories(tenant, owner, id)
			pcm := payloads[replayed]
			path := filepath.Join(draft, captureChunkName(testChunk(int64(replayed), pcm)))
			damaged := bytes.Clone(pcm)
			damaged[0] ^= 1
			if err := os.WriteFile(path, damaged, 0600); err != nil {
				t.Fatal(err)
			}
			expectAudioFailureCode(t, put(replayed, damaged), recording.CodeCaptureSequence)
			if err := put(replayed, pcm); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(saved, pcm) {
				t.Fatal("a replay was acknowledged with bad PCM still on disk")
			}
			complete := recording.CompleteCapture{Title: "重传测试", Blocks: 2, Samples: recording.CaptureChunkSamples + 2}
			audio, err := store.PrepareCapture(t.Context(), tenant, owner, id, complete)
			if err != nil {
				t.Fatal(err)
			}
			wav, _, err := store.Open(tenant, owner, audio.StorageKey)
			if err != nil {
				t.Fatal(err)
			}
			defer wav.Close()
			contents, err := io.ReadAll(wav)
			if err != nil || !bytes.Equal(contents[recording.WAVHeaderBytes:], bytes.Join(payloads, nil)) {
				t.Fatal("saved WAV differs from the original PCM")
			}
		})
	}
}

func testChunk(sequence int64, payload []byte) recording.CaptureChunk {
	sum := sha256.Sum256(payload)
	return recording.CaptureChunk{Sequence: sequence, Offset: sequence * recording.CaptureChunkSamples, Samples: int64(len(payload)) / 2, SHA256: hex.EncodeToString(sum[:])}
}

func expectAudioFailureCode(t *testing.T, err error, code string) {
	t.Helper()
	var failure *recording.AudioFailure
	if !errors.As(err, &failure) || failure.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestCaptureRecoveryUsesOnlyPublishedPCMAndRequiresCurrentLength(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root, maxCaptureDuration: 2 * time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "recover-case-000001"
	full := bytes.Repeat([]byte{3, 4}, recording.CaptureChunkSamples)
	tail := []byte{5, 6, 7, 8}
	first, last := testChunk(0, full), testChunk(1, tail)
	checkpoint := recording.CompleteCapture{
		Title: "项目周会", RecordedAt: 1797042000123, Blocks: 1, Samples: first.Samples,
		Timeline: recording.CaptureTimeline{Gaps: []recording.CaptureGap{{AfterSamples: 16000, DurationMS: 900, Kind: recording.CapturePaused}}},
	}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, first, bytes.NewReader(full), &checkpoint); err != nil {
		t.Fatal(err)
	}
	latest := checkpoint
	latest.Blocks, latest.Samples = 2, last.Offset+last.Samples
	_, draft, _, _ := store.captureDirectories(tenant, owner, id)
	if err := writeCaptureCheckpoint(draft, id, last, latest); err != nil {
		t.Fatal(err)
	}
	restarted := &Store{root: root, maxCaptureDuration: 2 * time.Minute}
	list := func(tenant, owner string) []recording.CaptureRecovery {
		t.Helper()
		result, err := restarted.CaptureRecoveries(t.Context(), tenant, owner)
		if err != nil || result.Unavailable != 0 {
			t.Fatalf("unexpected recovery listing: %+v, %v", result, err)
		}
		return result.Items
	}
	entries := list(tenant, owner)
	if len(entries) != 1 || entries[0].ID != id || entries[0].Samples != first.Samples {
		t.Fatalf("recovery exposed unpublished PCM: %+v", entries)
	}
	firstRevision := entries[0].Revision
	for _, scope := range [][2]string{{tenant, "user-b"}, {"tenant-b", owner}} {
		if len(list(scope[0], scope[1])) != 0 {
			t.Fatal("draft list crossed ownership boundary")
		}
		_, _, err := restarted.PrepareCaptureRecovery(t.Context(), scope[0], scope[1], id, firstRevision)
		expectAudioFailureCode(t, err, recording.CodeCaptureMissing)
	}

	if err := restarted.PutCaptureChunk(t.Context(), tenant, owner, id, last, bytes.NewReader(tail), &latest); err != nil {
		t.Fatal(err)
	}
	_, _, err := restarted.PrepareCaptureRecovery(t.Context(), tenant, owner, id, firstRevision)
	expectAudioFailureCode(t, err, recording.CodeCaptureSequence)
	latestRevision := list(tenant, owner)[0].Revision
	complete, asset, err := restarted.PrepareCaptureRecovery(t.Context(), tenant, owner, id, latestRevision)
	latest.Timeline.EndReason = recording.CaptureDraftEnded
	if err != nil || !complete.SameSubmission(latest) {
		t.Fatalf("recovery lost capture metadata: %+v, %v", complete, err)
	}
	expectAudioFailureCode(t, restarted.DiscardCapture(t.Context(), tenant, owner, id, latestRevision), recording.CodeCaptureSequence)
	if err := restarted.ClearCapture(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	if len(list(tenant, owner)) != 0 {
		t.Fatal("finished draft is still offered")
	}
	if complete, replay, err := restarted.PrepareCaptureRecovery(t.Context(), tenant, owner, id, latestRevision); err != nil || !complete.SameSubmission(latest) || replay != asset {
		t.Fatalf("recovery replay did not return the same receipt: %+v, %v", replay, err)
	}
	wav, _, err := restarted.Open(tenant, owner, asset.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	defer wav.Close()
	data, err := io.ReadAll(wav)
	if err != nil || !bytes.Equal(data[recording.WAVHeaderBytes:], append(full, tail...)) {
		t.Fatalf("recovery changed PCM: %v", err)
	}
}

func TestCaptureRecoveryCanFinishPreparedAudioAfterInterruptedSave(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: 2 * time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "recover-prepared-0001"
	pcm := bytes.Repeat([]byte{3, 4}, 16000)
	chunk := testChunk(0, pcm)
	checkpoint := recording.CompleteCapture{Title: "录制时标题", RecordedAt: 1797042000123, Blocks: 1, Samples: chunk.Samples}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), &checkpoint); err != nil {
		t.Fatal(err)
	}
	list := func() recording.CaptureRecovery {
		t.Helper()
		result, err := store.CaptureRecoveries(t.Context(), tenant, owner)
		if err != nil || len(result.Items) != 1 || result.Unavailable != 0 {
			t.Fatalf("want the recoverable draft, got %+v, %v", result, err)
		}
		return result.Items[0]
	}
	previous := list()
	complete := checkpoint
	complete.Title = "保存时标题"
	complete.Timeline.EndReason = recording.CaptureDeviceEnded
	asset, err := store.PrepareCapture(t.Context(), tenant, owner, id, complete)
	if err != nil {
		t.Fatal(err)
	}
	current := list()
	recovered, replay, err := store.PrepareCaptureRecovery(t.Context(), tenant, owner, id, current.Revision)
	if err != nil || !recovered.SameSubmission(complete) || replay != asset {
		t.Fatalf("listed recovery must reopen the prepared WAV: %+v, %+v, %v", recovered, replay, err)
	}
	if current.Title != complete.Title || current.Revision == previous.Revision || !current.Prepared || current.StorageKey != asset.StorageKey {
		t.Fatalf("prepared draft should be reviewed using its final metadata: %+v", current)
	}
	_, _, err = store.PrepareCaptureRecovery(t.Context(), tenant, owner, id, previous.Revision)
	expectAudioFailureCode(t, err, recording.CodeCaptureSequence)
}

func TestCaptureRecoveryListsReadableDraftDespiteDamagedCheckpoint(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	ctx := t.Context()
	const tenant, owner = "tenant-a", "user-a"
	const readable, damaged = "readable-capture-01", "damaged-capture-01"
	pcm := []byte{1, 2, 3, 4}
	chunk := testChunk(0, pcm)
	checkpoint := recording.CompleteCapture{Title: "测试录音", RecordedAt: 1797042000123, Blocks: 1, Samples: chunk.Samples}
	for _, id := range []string{readable, damaged} {
		if err := store.PutCaptureChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(pcm), &checkpoint); err != nil {
			t.Fatal(err)
		}
	}
	_, draft, _, _ := store.captureDirectories(tenant, owner, damaged)
	if err := os.WriteFile(filepath.Join(draft, captureCheckpointNames[0]), []byte(`{"chunk":`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := store.CaptureRecoveries(ctx, tenant, owner)
	if err != nil || result.Unavailable != 1 || len(result.Items) != 1 || result.Items[0].ID != readable {
		t.Fatalf("want one readable and one unavailable draft, got %+v, %v", result, err)
	}
	if result, err := store.CaptureRecoveries(ctx, tenant, "other-user"); err != nil || result.Unavailable != 0 || len(result.Items) != 0 {
		t.Fatalf("recovery listing crossed ownership: %+v, %v", result, err)
	}
	if stored, err := os.ReadFile(filepath.Join(draft, captureChunkName(chunk))); err != nil || !bytes.Equal(stored, pcm) {
		t.Fatalf("damaged checkpoint listing changed stored PCM: %v", err)
	}
	if err := store.PutCaptureChunk(ctx, tenant, owner, damaged, chunk, bytes.NewReader(pcm), &checkpoint); err != nil {
		t.Fatal(err)
	}
	if result, err := store.CaptureRecoveries(ctx, tenant, owner); err != nil || result.Unavailable != 0 || len(result.Items) != 2 {
		t.Fatalf("identical replay did not repair the unavailable draft: %+v, %v", result, err)
	}
}

func TestPreparedCaptureRecoveryDoesNotDependOnItsLastCheckpoint(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root, maxCaptureDuration: time.Minute}
	ctx := t.Context()
	const tenant, owner, id = "tenant-a", "user-a", "prepared-missing-checkpoint"
	pcm := bytes.Repeat([]byte{3, 4}, recording.PCMSampleRate)
	chunk := testChunk(0, pcm)
	complete := recording.CompleteCapture{Title: "正在保存的录音", RecordedAt: 1797042000123, Blocks: 1, Samples: chunk.Samples,
		Timeline: recording.CaptureTimeline{EndReason: recording.CaptureDeviceEnded}}
	if err := store.PutCaptureChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(pcm), &complete); err != nil {
		t.Fatal(err)
	}
	asset, err := store.PrepareCapture(ctx, tenant, owner, id, complete)
	if err != nil {
		t.Fatal(err)
	}
	last, err := store.CaptureRecoveries(ctx, tenant, owner)
	if err != nil || len(last.Items) != 1 || !last.Items[0].Prepared {
		t.Fatalf("want the prepared draft before the failure, got %+v, %v", last, err)
	}
	_, draft, final, _ := store.captureDirectories(tenant, owner, id)
	if err := os.Remove(filepath.Join(draft, captureCheckpointNames[0])); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(draft, captureChunkName(chunk))); err != nil {
		t.Fatal(err)
	}
	restarted := &Store{root: root, maxCaptureDuration: time.Minute}
	result, err := restarted.CaptureRecoveries(ctx, tenant, owner)
	if err != nil || result.Unavailable != 0 || len(result.Items) != 1 || result.Items[0] != last.Items[0] {
		t.Fatalf("want the same prepared draft without upload metadata, got %+v, %v", result, err)
	}
	recovered, recoveredAsset, err := restarted.PrepareCaptureRecovery(ctx, tenant, owner, id, last.Items[0].Revision)
	if err != nil || recoveredAsset != asset || !recovered.SameSubmission(complete) {
		t.Fatalf("want the original prepared asset and submission, got %+v, %+v, %v", recovered, recoveredAsset, err)
	}
	data, err := os.ReadFile(filepath.Join(final, "normalized.wav"))
	if err != nil || !bytes.Equal(data[recording.WAVHeaderBytes:], pcm) {
		t.Fatalf("prepared recovery changed the audio: %v", err)
	}
	manifest, err := readCaptureManifest(final)
	if err != nil {
		t.Fatal(err)
	}
	manifest.CaptureID = "another-capture"
	data, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(final, "capture.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	result, err = restarted.CaptureRecoveries(ctx, tenant, owner)
	if err != nil || result.Unavailable != 1 || len(result.Items) != 0 {
		t.Fatalf("prepared recovery listed another capture: %+v, %v", result, err)
	}
	if _, _, err := restarted.PrepareCaptureRecovery(ctx, tenant, owner, id, last.Items[0].Revision); err == nil {
		t.Fatal("prepared recovery accepted a manifest bound to another capture")
	}
}

func TestDiscardCaptureRequiresTheReviewedContentAndStopsReplays(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	ctx := t.Context()
	const tenant, owner, id = "tenant-a", "user-a", "discard-case-000001"
	checkpoint := recording.CompleteCapture{Title: "合成草稿", RecordedAt: 1797042000123, Blocks: 1, Samples: 2}
	put := func(pcm []byte) recording.CaptureChunk {
		t.Helper()
		chunk := testChunk(0, pcm)
		if err := store.PutCaptureChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(pcm), &checkpoint); err != nil {
			t.Fatal(err)
		}
		return chunk
	}
	list := func() []recording.CaptureRecovery {
		t.Helper()
		result, err := store.CaptureRecoveries(ctx, tenant, owner)
		if err != nil || result.Unavailable != 0 {
			t.Fatalf("unexpected recovery listing: %+v, %v", result, err)
		}
		return result.Items
	}

	put([]byte{1, 2, 3, 4})
	review := list()[0]
	if err := store.ClearCapture(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	replacement := []byte{5, 6, 7, 8}
	chunk := put(replacement)
	current := list()[0]
	if current.Samples != review.Samples || current.Revision == review.Revision {
		t.Fatalf("same-length replacement had the old revision: %+v, %+v", review, current)
	}
	expectAudioFailureCode(t, store.DiscardCapture(ctx, tenant, owner, id, review.Revision), recording.CodeCaptureSequence)
	_, _, err := store.PrepareCaptureRecovery(ctx, tenant, owner, id, review.Revision)
	expectAudioFailureCode(t, err, recording.CodeCaptureSequence)
	expectAudioFailureCode(t, store.DiscardCapture(ctx, tenant, "other-owner", id, current.Revision), recording.CodeCaptureMissing)

	for range 2 {
		if err := store.DiscardCapture(ctx, tenant, owner, id, current.Revision); err != nil {
			t.Fatal(err)
		}
	}
	if len(list()) != 0 {
		t.Fatal("discarded draft is still listed")
	}
	_, draft, final, _ := store.captureDirectories(tenant, owner, id)
	for _, path := range []string{draft, final} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("discard left an audio directory: %v", err)
		}
	}
	expectAudioFailureCode(t, store.PutCaptureChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(replacement), &checkpoint), recording.CodeRecordingDeleting)
}

func TestDiscardLocalCaptureChecksFirstUploadAndSurvivesRestart(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root, maxCaptureDuration: time.Minute}
	ctx := t.Context()
	const tenant, owner, noUpload, racingUpload = "tenant-a", "user-a", "local-only-000001", "local-race-000001"
	version := func(id string) recording.CaptureDraftVersion {
		t.Helper()
		result, err := store.CaptureDraftVersion(ctx, tenant, owner, id)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	empty := version(noUpload)
	beforeUpload := version(racingUpload)
	if empty.Samples != 0 || !recording.SHA256(empty.Revision) || empty.Revision == beforeUpload.Revision {
		t.Fatalf("invalid empty draft revision: %+v", empty)
	}
	if err := store.DiscardCapture(ctx, tenant, owner, noUpload, empty.Revision); err != nil {
		t.Fatal(err)
	}

	store = &Store{root: root, maxCaptureDuration: time.Minute}
	pcm := []byte{1, 2, 3, 4}
	chunk := testChunk(0, pcm)
	put := func(user, id string) error {
		return store.PutCaptureChunk(ctx, tenant, user, id, chunk, bytes.NewReader(pcm), nil)
	}
	expectAudioFailureCode(t, put(owner, noUpload), recording.CodeRecordingDeleting)
	if err := put("other-owner", noUpload); err != nil {
		t.Fatalf("discard blocked an unrelated owner: %v", err)
	}
	if err := put(owner, racingUpload); err != nil {
		t.Fatal(err)
	}
	expectAudioFailureCode(t, store.DiscardCapture(ctx, tenant, owner, racingUpload, beforeUpload.Revision), recording.CodeCaptureSequence)
	afterUpload := version(racingUpload)
	if afterUpload.Samples != 2 || afterUpload.Revision == beforeUpload.Revision {
		t.Fatalf("first upload was not preserved: %+v", afterUpload)
	}
	for range 2 {
		if err := store.DiscardCapture(ctx, tenant, owner, racingUpload, afterUpload.Revision); err != nil {
			t.Fatal(err)
		}
	}
	expectAudioFailureCode(t, put(owner, racingUpload), recording.CodeRecordingDeleting)
}

func TestPreparedCaptureReportsSavedLengthWithoutAllowingDiscard(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	ctx := t.Context()
	const tenant, owner, id = "tenant-a", "user-a", "prepared-review-0001"
	pcm := []byte{1, 2, 3, 4}
	chunk := testChunk(0, pcm)
	if err := store.PutCaptureChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(pcm), nil); err != nil {
		t.Fatal(err)
	}
	before, err := store.CaptureDraftVersion(ctx, tenant, owner, id)
	if err != nil || before.Prepared || before.Samples != 2 {
		t.Fatalf("expected pending audio before preparation: %+v, %v", before, err)
	}
	audio, err := store.PrepareCapture(ctx, tenant, owner, id, recording.CompleteCapture{Title: "部分音频", Blocks: 1, Samples: 2})
	if err != nil {
		t.Fatal(err)
	}
	after, err := store.CaptureDraftVersion(ctx, tenant, owner, id)
	if err != nil || !after.Prepared || after.Saved || after.Samples != 2 || after.StorageKey != audio.StorageKey || after.Revision == before.Revision {
		t.Fatalf("expected prepared audio without a database confirmation: %+v, %v", after, err)
	}
	expectAudioFailureCode(t, store.DiscardCapture(ctx, tenant, owner, id, after.Revision), recording.CodeCaptureSequence)
	expectAudioFailureCode(t, store.DiscardCapture(ctx, tenant, owner, id, before.Revision), recording.CodeCaptureSequence)
	other, err := store.CaptureDraftVersion(ctx, tenant, "other-owner", id)
	if err != nil || other.Samples != 0 || other.Prepared || other.StorageKey != "" {
		t.Fatalf("prepared audio appeared in another owner's draft: %+v, %v", other, err)
	}
}

func TestDiscardedMarkerReleasesQuotaAfterInterruptedCleanup(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	const tenant, owner = "tenant-a", "user-a"
	pcm := []byte{1, 2}
	chunk := testChunk(0, pcm)
	for i := range maxOpenCaptures {
		id := fmt.Sprintf("capture-quota-%04d", i)
		if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), nil); err != nil {
			t.Fatal(err)
		}
	}
	parent, discarded, _, key := store.captureDirectories(tenant, owner, "capture-quota-0000")
	base := filepath.Dir(parent)
	owned, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer owned.Close()
	if err := markAudioErased(owned, base, key); err != nil {
		t.Fatal(err)
	}

	if err := store.PutCaptureChunk(t.Context(), tenant, owner, "capture-quota-new", chunk, bytes.NewReader(pcm), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(discarded); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted discard still occupies disk: %v", err)
	}
	expectAudioFailureCode(t, store.PutCaptureChunk(t.Context(), tenant, owner, "capture-quota-0000", chunk, bytes.NewReader(pcm), nil), recording.CodeRecordingDeleting)
}

func TestReclaimCommittedCaptureDraftRequiresTheSavedWAV(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute}
	const tenant, owner, id = "tenant-a", "user-a", "capture-quota-saved"
	pcm := bytes.Repeat([]byte{1, 2}, 16000)
	chunk := testChunk(0, pcm)
	for _, user := range []string{owner, "another-owner"} {
		if err := store.PutCaptureChunk(t.Context(), tenant, user, id, chunk, bytes.NewReader(pcm), nil); err != nil {
			t.Fatal(err)
		}
	}
	complete := recording.CompleteCapture{Title: "录音", Blocks: 1, Samples: chunk.Samples}
	if _, err := store.PrepareCapture(t.Context(), tenant, owner, id, complete); err != nil {
		t.Fatal(err)
	}
	_, draft, final, key := store.captureDirectories(tenant, owner, id)
	if reclaimed, err := store.ReclaimCommittedCaptureDraft(t.Context(), tenant, "another-owner", key); err != nil || reclaimed {
		t.Fatalf("reclaimed another owner's draft: %v, %v", reclaimed, err)
	}
	wavPath := filepath.Join(final, "normalized.wav")
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(wavPath, recording.WAVHeaderBytes); err != nil {
		t.Fatal(err)
	}
	if reclaimed, err := store.ReclaimCommittedCaptureDraft(t.Context(), tenant, owner, key); err != nil || reclaimed {
		t.Fatalf("reclaimed the draft despite a truncated WAV: %v, %v", reclaimed, err)
	}
	if _, err := os.Stat(draft); err != nil {
		t.Fatalf("draft no longer available: %v", err)
	}
	tampered := bytes.Clone(wav)
	tampered[recording.WAVHeaderBytes] ^= 1
	if err := os.WriteFile(wavPath, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if reclaimed, err := store.ReclaimCommittedCaptureDraft(t.Context(), tenant, owner, key); err != nil || reclaimed {
		t.Fatalf("reclaimed the draft despite a same-size corrupted WAV: %v, %v", reclaimed, err)
	}
	if err := os.WriteFile(wavPath, wav, 0600); err != nil {
		t.Fatal(err)
	}
	if reclaimed, err := store.ReclaimCommittedCaptureDraft(t.Context(), tenant, owner, key); err != nil || !reclaimed {
		t.Fatalf("valid copy did not release its draft: %v, %v", reclaimed, err)
	}
	if _, err := os.Stat(draft); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("duplicate draft still exists: %v", err)
	}
	if retained, err := os.ReadFile(wavPath); err != nil || !bytes.Equal(retained, wav) {
		t.Fatalf("saved WAV changed: %v", err)
	}
}
