package recording

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestUploadCanNormalizeThirtyMinutesWithoutCrossOwnerAccess(t *testing.T) {
	requireAudioTools(t)
	root := t.TempDir()
	store := &Store{root: root, maxSourceBytes: 128 << 20, maxDuration: time.Hour, conversions: make(chan struct{}, 1)}
	input := silentWAV(30, 8000)
	audio, err := prepareTestFile(t.Context(), store, "tenant-a", "member-a", "operation-1234567890", input)
	if err != nil {
		t.Fatal(err)
	}
	if audio.DurationMS != 1_800_000 || audio.SourceBytes != int64(len(input)) || audio.WAVBytes != 57_600_044 || audio.OriginalFormat != "wav/pcm_s16le" {
		t.Fatalf("unexpected normalized metadata: %+v", audio)
	}
	sum := sha256.Sum256(input)
	if audio.SourceSHA != hex.EncodeToString(sum[:]) {
		t.Fatalf("assembled source changed: %+v", audio)
	}
	file, _, err := store.Open("tenant-a", "member-a", audio.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	read := make([]byte, 44)
	if _, err := io.ReadFull(file, read); err != nil || string(read[0:4]) != "RIFF" || binary.LittleEndian.Uint32(read[24:28]) != 16000 || binary.LittleEndian.Uint16(read[22:24]) != 1 {
		t.Fatal("download did not return PCM WAV at 16 kHz mono")
	}
	for _, entry := range [][2]string{{"tenant-b", "member-a"}, {"tenant-a", "member-b"}} {
		if _, _, err := store.Open(entry[0], entry[1], audio.StorageKey); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cross-owner lookup did not fail closed: %v", err)
		}
	}
}

func TestReplayUsesOneArtifactAndRejectsDifferentBytes(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: 1 << 20, maxDuration: time.Minute, conversions: make(chan struct{}, 1)}
	ctx := t.Context()
	first := silentWAV(0, 8000)
	const key = "operation-1234567890"
	audio, err := prepareTestFile(ctx, store, "tenant", "member", key, first)
	if err != nil {
		t.Fatal(err)
	}
	paths := store.fileUploadPaths("tenant", "member", key)
	started, err := firstChunkReceivedAt(paths.draft)
	if err != nil || started <= 0 {
		t.Fatalf("missing first file chunk timing: %d, %v", started, err)
	}
	if err := store.ClearFileUpload("tenant", "member", key); err != nil {
		t.Fatal(err)
	}
	replayed, err := prepareTestFile(ctx, store, "tenant", "member", key, first)
	if err != nil || replayed != audio {
		t.Fatalf("replay got %+v, err %v", replayed, err)
	}
	manifest, err := readFileUploadManifest(paths.final)
	if err != nil || manifest.FirstChunkReceivedAt != started {
		t.Fatalf("first file chunk timing changed after replay: %d, %v", manifest.FirstChunkReceivedAt, err)
	}
	_, err = prepareTestFile(ctx, store, "tenant", "member", key, silentWAV(0, 12000))
	var conflict *recording.AudioFailure
	if !errors.As(err, &conflict) || conflict.Code != recording.CodeUploadSequence {
		t.Fatalf("changed content should conflict, got %v", err)
	}
	entries, err := filepath.Glob(filepath.Join(store.ownerDirectory("tenant", "member"), "*", "original"))
	if err != nil || len(entries) != 1 || filepath.Base(filepath.Dir(entries[0])) != audio.StorageKey {
		t.Fatalf("only one artifact should survive: %v, err %v", entries, err)
	}
}

func TestClipUploadStorageKeyIsBoundToTheCurrentTenantAndOwner(t *testing.T) {
	store := &Store{root: t.TempDir()}
	upload := "clip-v1-" + strings.Repeat("a", 64)
	first := store.fileUploadPaths("tenant-a", "owner-a", upload)
	if first.key == store.fileUploadPaths("tenant-a", "owner-b", upload).key ||
		first.key == store.fileUploadPaths("tenant-b", "owner-a", upload).key ||
		first.key != store.fileUploadPaths("tenant-a", "owner-a", upload).key {
		t.Fatal("Clip archive must get a stable key scoped to its own tenant and account")
	}
}

func TestFileUploadReplayRestoresWAVFromVerifiedOriginal(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: recording.MaxSourceBytes, maxDuration: time.Minute, conversions: make(chan struct{}, 1)}
	const tenant, owner, id = "tenant", "member", "file-replay-wav-repair"
	source := silentWAV(0, 8000)
	saved, err := prepareTestFile(t.Context(), store, tenant, owner, id, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ClearFileUpload(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.fileUploadPaths(tenant, owner, id).final, "normalized.wav")
	wav, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Clone(wav)
	damaged[len(damaged)-2] ^= 1
	if err := os.WriteFile(path, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	replayed, err := store.PrepareFileUpload(t.Context(), tenant, owner, id, recording.CompleteFileUpload{Title: "Test recording", FileBytes: int64(len(source))})
	if err != nil || replayed.Audio != saved {
		t.Fatalf("replayed upload changed metadata: %+v, %v", replayed, err)
	}
	repaired, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(repaired, wav) {
		t.Fatal("replayed upload did not restore its original normalized WAV")
	}
}

func TestFileUploadReplayRequestsOnlyTheDamagedPartOfOriginal(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: recording.MaxSourceBytes, maxDuration: 3 * time.Minute, conversions: make(chan struct{}, 1)}
	const tenant, owner, id = "tenant", "member", "file-replay-source-repair"
	source := silentWAV(2, 16000)
	saved, err := prepareTestFile(t.Context(), store, tenant, owner, id, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ClearFileUpload(tenant, owner, id); err != nil {
		t.Fatal(err)
	}
	paths := store.fileUploadPaths(tenant, owner, id)
	original := filepath.Join(paths.final, "original")
	wavPath := filepath.Join(paths.final, "normalized.wav")
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Clone(source)
	damaged[recording.FileUploadChunkBytes+25] ^= 1
	if err := os.WriteFile(original, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(wavPath, recording.WAVHeaderBytes); err != nil {
		t.Fatal(err)
	}
	complete := recording.CompleteFileUpload{Title: "Test recording", FileBytes: int64(len(source))}
	_, err = store.PrepareFileUpload(t.Context(), tenant, owner, id, complete)
	var repair *recording.FileUploadRepair
	if !errors.As(err, &repair) || !slices.Equal(repair.Sequences, []int64{1}) {
		t.Fatalf("wanted a repair request for the single damaged part, got %v", err)
	}
	manifest, err := readFileUploadManifest(paths.final)
	if err != nil {
		t.Fatal(err)
	}
	part := source[recording.FileUploadChunkBytes : 2*recording.FileUploadChunkBytes]
	if err := store.PutFileUploadChunk(t.Context(), tenant, owner, id, manifest.Chunks[1], bytes.NewReader(part)); err != nil {
		t.Fatal(err)
	}
	resolved, err := store.PrepareFileUpload(t.Context(), tenant, owner, id, complete)
	if err != nil || resolved.Audio != saved {
		t.Fatalf("repair changed the accepted upload: %+v, %v", resolved, err)
	}
	repaired, err := os.ReadFile(original)
	if err != nil || !bytes.Equal(repaired, source) {
		t.Fatal("replayed upload did not restore the exact original file")
	}
	if rebuilt, err := os.ReadFile(wavPath); err != nil || !bytes.Equal(rebuilt, wav) {
		t.Fatal("replayed upload did not restore the WAV after repairing its original file")
	}
}

func TestFileUploadProgressSurvivesRestartAndRejectsMissingOrCorruptChunks(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root, maxSourceBytes: recording.MaxSourceBytes}
	ctx := t.Context()
	const id = "operation-1234567890"
	first, last := make([]byte, recording.FileUploadChunkBytes), []byte{3, 4}
	total := int64(len(first) + len(last))
	firstSum, lastSum := sha256.Sum256(first), sha256.Sum256(last)
	opening := recording.FileUploadChunk{Sequence: 0, FileBytes: total, SHA256: hex.EncodeToString(firstSum[:])}
	tail := recording.FileUploadChunk{Sequence: 1, FileBytes: total, SHA256: hex.EncodeToString(lastSum[:])}
	checkCode := func(err error, expected string) {
		t.Helper()
		var failure *recording.AudioFailure
		if !errors.As(err, &failure) || failure.Code != expected {
			t.Fatalf("expected %s, got %v", expected, err)
		}
	}
	checkCode(store.PutFileUploadChunk(ctx, "tenant", "owner", id, tail, bytes.NewReader(last)), recording.CodeUploadSequence)
	if err := store.PutFileUploadChunk(ctx, "tenant", "owner", id, opening, bytes.NewReader(first)); err != nil {
		t.Fatal(err)
	}
	store = &Store{root: root, maxSourceBytes: recording.MaxSourceBytes, conversions: make(chan struct{}, 1)}
	progress, err := store.FileUploadProgress(ctx, "tenant", "owner", id)
	if err != nil || progress.FileBytes != total || progress.ReceivedBytes != int64(len(first)) || !slices.Equal(progress.Chunks, []recording.FileUploadChunk{opening}) {
		t.Fatalf("file upload progress after restart: %+v, %v", progress, err)
	}
	for _, scope := range [][2]string{{"other", "owner"}, {"tenant", "other"}} {
		progress, err := store.FileUploadProgress(ctx, scope[0], scope[1], id)
		if err != nil || progress.FileBytes != 0 || progress.ReceivedBytes != 0 || len(progress.Chunks) != 0 {
			t.Fatalf("cross-owner progress: %+v, %v", progress, err)
		}
	}
	_, err = store.PrepareFileUpload(ctx, "tenant", "owner", id, recording.CompleteFileUpload{Title: "Missing tail", FileBytes: total})
	checkCode(err, recording.CodeUploadSequence)
	checkCode(store.PutFileUploadChunk(ctx, "tenant", "owner", id, tail, bytes.NewReader([]byte{4, 3})), recording.CodeUploadChecksum)
	if err := store.PutFileUploadChunk(ctx, "tenant", "owner", id, tail, bytes.NewReader(last)); err != nil {
		t.Fatal(err)
	}
	progress, err = store.FileUploadProgress(ctx, "tenant", "owner", id)
	if err != nil || progress.ReceivedBytes != total {
		t.Fatalf("tail was not acknowledged: %+v, %v", progress, err)
	}
	draft := store.fileUploadPaths("tenant", "owner", id).draft
	openingPath := filepath.Join(draft, fileUploadChunkName(opening))
	if err := os.Truncate(openingPath, int64(len(first)-1)); err != nil {
		t.Fatal(err)
	}
	tailPath := filepath.Join(draft, fileUploadChunkName(tail))
	if err := os.WriteFile(tailPath, []byte{4, 3}, 0600); err != nil {
		t.Fatal(err)
	}
	progress, err = store.FileUploadProgress(ctx, "tenant", "owner", id)
	if err != nil || progress.ReceivedBytes != total {
		t.Fatalf("accepted chunk receipts should remain available for repair: %+v, %v", progress, err)
	}
	_, err = store.PrepareFileUpload(ctx, "tenant", "owner", id, recording.CompleteFileUpload{Title: "Corrupt parts", FileBytes: total})
	var repair *recording.FileUploadRepair
	if !errors.As(err, &repair) || !slices.Equal(repair.Sequences, []int64{0, 1}) {
		t.Fatalf("expected both damaged sequences, got %v", err)
	}
	if err := store.PutFileUploadChunk(ctx, "tenant", "owner", id, opening, bytes.NewReader(first)); err != nil {
		t.Fatal(err)
	}
	if err := store.PutFileUploadChunk(ctx, "tenant", "owner", id, tail, bytes.NewReader(last)); err != nil {
		t.Fatal(err)
	}
	for path, expected := range map[string][]byte{openingPath: first, tailPath: last} {
		repaired, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(repaired, expected) {
			t.Fatal("the repeated request was acknowledged with a damaged file chunk still on disk")
		}
	}
}

func TestFileUploadResumesWithGapsInStoredChunks(t *testing.T) {
	store := &Store{root: t.TempDir(), maxSourceBytes: recording.MaxSourceBytes}
	ctx := t.Context()
	const tenant, owner, id = "tenant", "owner", "file-missing-chunks-123"
	const total = 2*recording.FileUploadChunkBytes + 2
	bodies := [][]byte{bytes.Repeat([]byte{1}, recording.FileUploadChunkBytes), bytes.Repeat([]byte{2}, recording.FileUploadChunkBytes), {3, 4}}
	chunks := make([]recording.FileUploadChunk, len(bodies))
	put := func(sequence int) error {
		return store.PutFileUploadChunk(ctx, tenant, owner, id, chunks[sequence], bytes.NewReader(bodies[sequence]))
	}
	for i, body := range bodies {
		sum := sha256.Sum256(body)
		chunks[i] = recording.FileUploadChunk{Sequence: int64(i), FileBytes: total, SHA256: hex.EncodeToString(sum[:])}
		if err := put(i); err != nil {
			t.Fatal(err)
		}
	}
	full, err := store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil {
		t.Fatal(err)
	}
	draft := store.fileUploadPaths(tenant, owner, id).draft
	for _, chunk := range chunks[:2] {
		if err := os.Remove(filepath.Join(draft, fileUploadChunkName(chunk))); err != nil {
			t.Fatal(err)
		}
	}
	progress, err := store.FileUploadProgress(ctx, tenant, owner, id)
	if err != nil || progress.FileBytes != total || progress.ReceivedBytes != 2 || !slices.Equal(progress.Chunks, chunks[2:]) {
		t.Fatalf("expected only the persisted tail: %+v, %v", progress, err)
	}
	partial, err := store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil || partial.ReceivedBytes != 2 || partial.Prepared || partial.Revision == full.Revision {
		t.Fatalf("expected a new discard review for the incomplete upload: %+v, %v", partial, err)
	}
	expectAudioFailureCode(t, store.DiscardFileUpload(ctx, tenant, owner, id, full.Revision), recording.CodeUploadSequence)
	_, err = store.PrepareFileUpload(ctx, tenant, owner, id, recording.CompleteFileUpload{Title: "Incomplete source", FileBytes: total})
	expectAudioFailureCode(t, err, recording.CodeUploadSequence)
	expectAudioFailureCode(t, put(1), recording.CodeUploadSequence)
	for _, sequence := range []int{0, 1} {
		if err := put(sequence); err != nil {
			t.Fatal(err)
		}
	}
	progress, err = store.FileUploadProgress(ctx, tenant, owner, id)
	if err != nil || progress.ReceivedBytes != total || !slices.Equal(progress.Chunks, chunks) {
		t.Fatalf("expected all original receipts after resume: %+v, %v", progress, err)
	}
	tail, err := os.ReadFile(filepath.Join(draft, fileUploadChunkName(chunks[2])))
	if err != nil || !bytes.Equal(tail, bodies[2]) {
		t.Fatalf("tail was lost during resume: %v", err)
	}
	expectAudioFailureCode(t, store.DiscardFileUpload(ctx, tenant, owner, id, partial.Revision), recording.CodeUploadSequence)
	if err := os.Remove(filepath.Join(draft, fileUploadChunkName(chunks[1]))); err != nil {
		t.Fatal(err)
	}
	partial, err = store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil || partial.ReceivedBytes != recording.FileUploadChunkBytes+2 {
		t.Fatalf("expected a discard review that excludes the missing middle chunk: %+v, %v", partial, err)
	}
	if err := store.DiscardFileUpload(ctx, tenant, owner, id, partial.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(draft); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("discard did not remove the incomplete draft: %v", err)
	}
}

func TestFileUploadDiscardRejectsNewProgressAndLateRetries(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root, maxSourceBytes: recording.MaxSourceBytes}
	ctx := t.Context()
	const tenant, owner, id = "tenant", "owner", "file-discard-123456"
	empty, err := store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil || empty.ReceivedBytes != 0 || !recording.SHA256(empty.Revision) {
		t.Fatalf("empty upload review: %+v, %v", empty, err)
	}
	body := []byte{1, 2, 3, 4}
	sum := sha256.Sum256(body)
	chunk := recording.FileUploadChunk{FileBytes: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}
	put := func(user string) error {
		return store.PutFileUploadChunk(ctx, tenant, user, id, chunk, bytes.NewReader(body))
	}
	if err := put(owner); err != nil {
		t.Fatal(err)
	}
	expectAudioFailureCode(t, store.DiscardFileUpload(ctx, tenant, owner, id, empty.Revision), recording.CodeUploadSequence)
	review, err := store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil || review.ReceivedBytes != int64(len(body)) {
		t.Fatalf("unreviewed upload was changed: %+v, %v", review, err)
	}
	expectAudioFailureCode(t, store.DiscardFileUpload(ctx, tenant, "other", id, review.Revision), recording.CodeUploadSequence)
	if err := store.DiscardFileUpload(ctx, tenant, owner, id, review.Revision); err != nil {
		t.Fatal(err)
	}
	store = &Store{root: root, maxSourceBytes: recording.MaxSourceBytes}
	expectAudioFailureCode(t, put(owner), recording.CodeRecordingDeleting)
	if err := store.DiscardFileUpload(ctx, tenant, owner, id, review.Revision); err != nil {
		t.Fatal(err)
	}
	if err := put("other"); err != nil {
		t.Fatalf("owner-scoped discard blocked another owner: %v", err)
	}
}

func TestFileUploadDiscardPreservesPreparedAudio(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: 1 << 20, maxDuration: time.Minute, conversions: make(chan struct{}, 1)}
	ctx := t.Context()
	const tenant, owner, id = "tenant", "owner", "file-prepared-123456"
	wav := silentWAV(0, 8000)
	sum := sha256.Sum256(wav)
	chunk := recording.FileUploadChunk{FileBytes: int64(len(wav)), SHA256: hex.EncodeToString(sum[:])}
	if err := store.PutFileUploadChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(wav)); err != nil {
		t.Fatal(err)
	}
	draft, err := store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil || draft.Prepared {
		t.Fatalf("unexpected review for pending upload: %+v, %v", draft, err)
	}
	input := recording.CompleteFileUpload{Title: "Synthetic discard fixture", FileBytes: int64(len(wav))}
	asset, err := store.PrepareFileUpload(ctx, tenant, owner, id, input)
	if err != nil {
		t.Fatal(err)
	}
	expectAudioFailureCode(t, store.DiscardFileUpload(ctx, tenant, owner, id, draft.Revision), recording.CodeUploadSequence)
	prepared, err := store.ReviewFileUploadDiscard(ctx, tenant, owner, id)
	if err != nil || !prepared.Prepared || prepared.ReceivedBytes != draft.ReceivedBytes {
		t.Fatalf("unexpected review for prepared upload: %+v, %v", prepared, err)
	}
	if err := store.DiscardFileUpload(ctx, tenant, owner, id, prepared.Revision); err != nil {
		t.Fatal(err)
	}
	replay, err := store.PrepareFileUpload(ctx, tenant, owner, id, input)
	if err != nil || asset != replay {
		t.Fatalf("prepared audio was changed: %+v, %v", replay, err)
	}
}

func TestRejectsInvalidOversizedAndOverlongAudio(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: 100_000, maxDuration: time.Second, conversions: make(chan struct{}, 1)}
	for _, tc := range []struct {
		name, code string
		payload    []byte
	}{
		{"invalid", recording.CodeInvalidAudio, []byte("not audio")},
		{"oversized", recording.CodeInvalidInput, make([]byte, 100_001)},
		{"overlong", recording.CodeAudioTooLong, silentWAV(0, 8000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "overlong" {
				store.maxDuration = 100 * time.Millisecond
			}
			_, err := prepareTestFile(t.Context(), store, "tenant", "member", tc.name, tc.payload)
			var failure *recording.AudioFailure
			if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatalf("expected %s, got %v", tc.code, err)
			}
		})
	}
	if files, err := filepath.Glob(filepath.Join(store.root, "*", "*", "original")); err != nil || len(files) != 0 {
		t.Fatalf("rejected content was published: %v, %v", files, err)
	}
}

func TestNormalizesCompressedAudioFormats(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: 1 << 20, maxDuration: time.Minute, conversions: make(chan struct{}, 1)}
	for _, tc := range []struct{ name, codec, sourceFormat string }{
		{"recording.mp3", "libmp3lame", "mp3/mp3"},
		{"recording.m4a", "aac", "mov/aac"},
		{"recording.opus", "libopus", "ogg/opus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			if output, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=480:sample_rate=48000:duration=1", "-c:a", tc.codec, path).CombinedOutput(); err != nil {
				t.Fatalf("create audio: %v: %s", err, output)
			}
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			audio, err := prepareTestFile(t.Context(), store, "tenant", "member", tc.name, file)
			if err != nil || audio.OriginalFormat != tc.sourceFormat || audio.DurationMS < 950 || audio.DurationMS > 1100 {
				t.Fatalf("normalize %s: %+v, %v", tc.name, audio, err)
			}
		})
	}
}

func TestWebMUsesDecodedOpusLengthForUploadLimit(t *testing.T) {
	requireAudioTools(t)
	store := &Store{root: t.TempDir(), maxSourceBytes: 1 << 20, maxDuration: time.Second, conversions: make(chan struct{}, 1)}
	for _, tc := range []struct {
		name, audioSeconds string
		wantTooLong        bool
	}{
		{name: "short audio with longer video", audioSeconds: "0.75"},
		{name: "overlong audio", audioSeconds: "1.1", wantTooLong: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "recording.webm")
			output, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error",
				"-f", "lavfi", "-i", "color=size=64x64:duration=2:rate=5",
				"-f", "lavfi", "-i", "sine=frequency=480:sample_rate=48000:duration="+tc.audioSeconds,
				"-map", "0:v", "-map", "1:a", "-c:v", "libvpx", "-c:a", "libopus", "-ac", "2", path).CombinedOutput()
			if err != nil {
				t.Fatalf("create WebM fixture: %v: %s", err, output)
			}
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			audio, err := prepareTestFile(t.Context(), store, "tenant", "member", tc.name, file)
			if tc.wantTooLong {
				expectAudioFailureCode(t, err, recording.CodeAudioTooLong)
				return
			}
			if err != nil || audio.OriginalFormat != "matroska/opus" || audio.DurationMS < 745 || audio.DurationMS > 755 {
				t.Fatalf("normalize the selected audio track: %+v, %v", audio, err)
			}
			standard := filepath.Join(store.ownerDirectory("tenant", "member"), audio.StorageKey, "normalized.wav")
			decoded, err := probe(t.Context(), standard)
			if err != nil || len(decoded.Streams) != 1 || decoded.Streams[0].Codec != "pcm_s16le" ||
				decoded.Streams[0].SampleRate != "16000" || decoded.Streams[0].Channels != 1 {
				t.Fatalf("verify the normalized PCM track: %+v, %v", decoded, err)
			}
		})
	}
}

func prepareTestFile(ctx context.Context, store *Store, tenant, owner, id string, content []byte) (recording.Audio, error) {
	for offset := 0; offset < len(content); offset += recording.FileUploadChunkBytes {
		body := content[offset:min(offset+recording.FileUploadChunkBytes, len(content))]
		sum := sha256.Sum256(body)
		chunk := recording.FileUploadChunk{
			Sequence: int64(offset / recording.FileUploadChunkBytes), FileBytes: int64(len(content)), SHA256: hex.EncodeToString(sum[:]),
		}
		if err := store.PutFileUploadChunk(ctx, tenant, owner, id, chunk, bytes.NewReader(body)); err != nil {
			return recording.Audio{}, err
		}
	}
	prepared, err := store.PrepareFileUpload(ctx, tenant, owner, id, recording.CompleteFileUpload{Title: "Test recording", FileBytes: int64(len(content))})
	return prepared.Audio, err
}

func requireAudioTools(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is needed to exercise normalization", name)
		}
	}
}

func silentWAV(minutes, rate int) []byte {
	frames := rate
	if minutes > 0 {
		frames *= minutes * 60
	}
	data := make([]byte, 44+frames*2)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
	copy(data[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(data[28:32], uint32(rate*2))
	binary.LittleEndian.PutUint16(data[32:34], 2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(frames*2))
	return data
}
