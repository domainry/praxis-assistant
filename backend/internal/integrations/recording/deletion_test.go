package recording

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestErasedCaptureCannotBeRestoredByAStaleUpload(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root, maxCaptureDuration: time.Minute}
	const tenant, owner, id = "test-tenant", "test-owner", "erased-capture-case"
	pcm := []byte{1, 2, 3, 4}
	chunk := testChunk(0, pcm)
	submission := recording.CompleteCapture{Title: "删除后的重放", Blocks: 1, Samples: chunk.Samples}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), nil); err != nil {
		t.Fatal(err)
	}
	audio, err := store.PrepareCapture(t.Context(), tenant, owner, id, submission)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteStoredAudio(t.Context(), tenant, owner, audio.StorageKey); err != nil {
		t.Fatal(err)
	}

	restarted := &Store{root: root, maxCaptureDuration: time.Minute}
	if err := restarted.DeleteStoredAudio(t.Context(), tenant, owner, audio.StorageKey); err != nil {
		t.Fatal(err)
	}
	if _, _, err := restarted.Open(tenant, owner, audio.StorageKey); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted audio is still readable: %v", err)
	}
	expectAudioFailureCode(t, restarted.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(pcm), nil), recording.CodeRecordingDeleting)
	_, err = restarted.PrepareCapture(t.Context(), tenant, owner, id, submission)
	expectAudioFailureCode(t, err, recording.CodeRecordingDeleting)
	if err := restarted.PutCaptureChunk(t.Context(), tenant, "another-owner", id, chunk, bytes.NewReader(pcm), nil); err != nil {
		t.Fatalf("fixture owner was incorrectly blocked: %v", err)
	}
}

func TestEraseLeavesFenceIfTheAudioDirectoryIsAlreadyMissing(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root}
	const tenant, owner, id = "test-tenant", "test-owner", "missing-upload-case"
	paths := store.fileUploadPaths(tenant, owner, id)
	if err := store.DeleteStoredAudio(t.Context(), tenant, owner, paths.key); err != nil {
		t.Fatal(err)
	}
	_, _, err := readFileUploadChunks(paths)
	expectAudioFailureCode(t, err, recording.CodeRecordingDeleting)
}

func TestAudioDeletionMarkerBlocksLeftoverArtifacts(t *testing.T) {
	store := &Store{root: t.TempDir(), maxCaptureDuration: time.Minute, maxSourceBytes: 1 << 20}
	const tenant, owner, captureID, uploadID = "fixture-tenant", "fixture-owner", "fixture-capture-id", "fixture-upload-id"
	pcm := []byte{1, 2, 3, 4}
	chunk := testChunk(0, pcm)
	capture := recording.CompleteCapture{Title: "合成录音", RecordedAt: 1797042000123, Blocks: 1, Samples: chunk.Samples}
	if err := store.PutCaptureChunk(t.Context(), tenant, owner, captureID, chunk, bytes.NewReader(pcm), &capture); err != nil {
		t.Fatal(err)
	}
	audio, err := store.PrepareCapture(t.Context(), tenant, owner, captureID, capture)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := store.CaptureRecoveries(t.Context(), tenant, owner); err != nil || len(list.Items) != 1 || list.Unavailable != 0 {
		t.Fatalf("fixture has no recovery checkpoint: %+v, %v", list, err)
	}

	paths := store.fileUploadPaths(tenant, owner, uploadID)
	wav := append(captureWAVHeader(chunk.Samples), pcm...)
	size, checksum := int64(len(wav)), testChunk(0, wav).SHA256
	file := recording.CompleteFileUpload{Title: "合成文件", FileBytes: size}
	manifest, err := json.Marshal(fileUploadManifest{
		Complete: file,
		Audio: recording.Audio{
			StorageKey: paths.key, OriginalFormat: "wav/pcm_s16le", DurationMS: audio.DurationMS,
			SourceBytes: size, SourceSHA: checksum, WAVBytes: size, WAVSHA: checksum,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.final, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"original", "normalized.wav"} {
		if err := os.WriteFile(filepath.Join(paths.final, name), wav, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(paths.final, "file-upload.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PrepareFileUpload(t.Context(), tenant, owner, uploadID, file); err != nil {
		t.Fatalf("fixture import receipt is not readable: %v", err)
	}

	// The erasure marker is durable even if interruption leaves the old files on disk.
	for _, key := range []string{audio.StorageKey, paths.key} {
		if err := os.MkdirAll(filepath.Join(store.ownerDirectory(tenant, owner), erasedAudioDirectory, key), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if f, _, err := store.Open(tenant, owner, audio.StorageKey); !errors.Is(err, os.ErrNotExist) {
		if f != nil {
			f.Close()
		}
		t.Errorf("fenced WAV was readable: %v", err)
	}
	if _, err := store.CaptureTimeline(tenant, owner, audio.StorageKey); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("fenced timeline was readable: %v", err)
	}
	if list, err := store.CaptureRecoveries(t.Context(), tenant, owner); err != nil || len(list.Items) != 0 || list.Unavailable != 0 {
		t.Errorf("fenced capture was listed: %+v, %v", list, err)
	}
	_, err = store.PrepareFileUpload(t.Context(), tenant, owner, uploadID, file)
	expectAudioFailureCode(t, err, recording.CodeRecordingDeleting)
}
