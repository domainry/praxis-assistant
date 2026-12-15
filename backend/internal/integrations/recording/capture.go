package recording

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const maxOpenCaptures = 8

type captureManifest struct {
	CaptureID            string                    `json:"capture_id,omitempty"`
	Complete             recording.CompleteCapture `json:"complete"`
	Chunks               []recording.CaptureChunk  `json:"chunks"`
	Audio                recording.Audio           `json:"audio"`
	FirstChunkReceivedAt int64                     `json:"first_chunk_received_at,omitempty"`
}

type captureOwnerLock struct {
	sync.Mutex
	progress captureDraftProgress
}

// Keep one last confirmed chunk per lock shard. The filesystem remains the
// authority for cold starts, changed drafts, recovery and final WAV assembly.
type captureDraftProgress struct {
	directory string
	info      os.FileInfo
	last      recording.CaptureChunk
}

func (s *Store) captureSampleLimit() int64 {
	return s.CaptureDurationLimit() * recording.PCMSampleRate
}

func (s *Store) captureLock(tenant, owner string) *captureOwnerLock {
	sum := sha256.Sum256([]byte(tenant + "\x00" + owner))
	return &s.captureLocks[int(sum[0])%len(s.captureLocks)]
}

func (s *Store) lockCaptures(tenant, owner string) func() {
	lock := s.captureLock(tenant, owner)
	lock.Lock()
	return lock.Unlock
}

func (s *Store) captureDirectories(tenant, owner, id string) (parent, draft, final, key string) {
	parent = filepath.Join(s.ownerDirectory(tenant, owner), ".captures")
	key = captureStorageKey(id)
	return parent, filepath.Join(parent, key), filepath.Join(s.ownerDirectory(tenant, owner), key), key
}

func captureStorageKey(id string) string {
	return digest("recorder-capture-v1", id)
}

func (s *Store) PutCaptureChunk(ctx context.Context, tenant, owner, id string, chunk recording.CaptureChunk, body io.Reader, checkpoint *recording.CompleteCapture) error {
	if !chunk.Valid(s.captureSampleLimit()) {
		return &recording.AudioFailure{Code: recording.CodeInvalidInput, Message: "录音分段的序号、偏移或大小无效。"}
	}
	if checkpoint != nil && (!checkpoint.Valid(s.captureSampleLimit()) ||
		checkpoint.Samples != chunk.Offset+chunk.Samples || checkpoint.Blocks != chunk.Sequence+1) {
		return &recording.AudioFailure{Code: recording.CodeInvalidInput, Message: "录音恢复信息与分段不一致。"}
	}
	size := chunk.Samples * recording.PCMBytesPerSample
	data, err := io.ReadAll(io.LimitReader(body, size+1))
	if err != nil {
		return err
	}
	if int64(len(data)) != size {
		return &recording.AudioFailure{Code: recording.CodeInvalidAudio, Message: "音频分段大小与采样数不一致。"}
	}
	sum := sha256.Sum256(data)
	if chunk.SHA256 != hex.EncodeToString(sum[:]) {
		return &recording.AudioFailure{Code: recording.CodeCaptureChecksum, Message: "音频分段的校验和不一致。"}
	}
	lock := s.captureLock(tenant, owner)
	lock.Lock()
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	parent, draft, final, key := s.captureDirectories(tenant, owner, id)
	if err := erasedAudio(filepath.Dir(final), key); err != nil {
		return err
	}
	if manifest, err := readCaptureManifest(final); err == nil {
		if chunk.Sequence < int64(len(manifest.Chunks)) && manifest.Chunks[chunk.Sequence] == chunk {
			err := verifyPreparedCaptureChunk(ctx, final, key, manifest, chunk)
			if errors.Is(err, errInvalidAudioBytes) {
				return restoreCaptureWAV(ctx, draft, final, manifest)
			}
			return err
		}
		return captureConflict("该录音已经结束，无法追加或替换音频分段。")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	sequence, last, err := lock.progress.nextChunk(draft)
	if err != nil {
		return err
	}
	switch {
	case chunk.Sequence < sequence:
		matches, err := storedCaptureChunkMatches(draft, chunk)
		if err != nil {
			return err
		}
		if !matches {
			return captureConflict("同一分段序号已保存了不同的音频。")
		}
		if err := repairReplayedAudioChunk(draft, captureChunkName(chunk), data, chunk.SHA256, recording.CodeCaptureChecksum); err != nil {
			return err
		}
		if checkpoint != nil && chunk.Sequence == sequence-1 {
			lock.progress = captureDraftProgress{}
			if err := writeCaptureCheckpoint(draft, id, chunk, *checkpoint); err != nil {
				return err
			}
			lock.progress.remember(draft, chunk)
			return nil
		}
		return syncCaptureDirectory(draft)
	case chunk.Sequence > sequence:
		return captureConflict("之前的录音分段尚未接收，请按顺序补传。")
	case sequence > 0 && last.Samples != recording.CaptureChunkSamples:
		return captureConflict("最后一个音频分段已经保存。")
	}
	lock.progress = captureDraftProgress{}
	if sequence == 0 {
		if err := openCaptureDirectory(parent, draft); err != nil {
			return err
		}
		if err := recordFirstChunkReceipt(draft); err != nil {
			return err
		}
	}
	// Commit the matching checkpoint before publishing PCM. The previous
	// checkpoint remains available if the process exits before the PCM rename.
	if checkpoint != nil {
		if err := writeCaptureCheckpoint(draft, id, chunk, *checkpoint); err != nil {
			return err
		}
	}
	if err := publishAudioChunk(draft, captureChunkName(chunk), data); err != nil {
		return err
	}
	lock.progress.remember(draft, chunk)
	return nil
}

func (progress *captureDraftProgress) nextChunk(draft string) (int64, recording.CaptureChunk, error) {
	if progress.directory == draft {
		info, err := os.Stat(draft)
		if err == nil && os.SameFile(progress.info, info) && info.ModTime().Equal(progress.info.ModTime()) {
			matches, err := storedCaptureChunkMatches(draft, progress.last)
			if err != nil {
				return 0, recording.CaptureChunk{}, err
			}
			if matches {
				return progress.last.Sequence + 1, progress.last, nil
			}
		}
		*progress = captureDraftProgress{}
	}
	chunks, err := readCaptureChunks(draft)
	if err != nil || len(chunks) == 0 {
		return 0, recording.CaptureChunk{}, err
	}
	return int64(len(chunks)), chunks[len(chunks)-1], nil
}

func (progress *captureDraftProgress) remember(draft string, last recording.CaptureChunk) {
	if info, err := os.Stat(draft); err == nil && info.IsDir() {
		*progress = captureDraftProgress{directory: draft, info: info, last: last}
	}
}

func storedCaptureChunkMatches(draft string, chunk recording.CaptureChunk) (bool, error) {
	info, err := os.Lstat(filepath.Join(draft, captureChunkName(chunk)))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular() && info.Size() == chunk.Samples*recording.PCMBytesPerSample, nil
}

func openCaptureDirectory(parent, draft string) error {
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	if _, err := os.Stat(draft); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	if len(entries) >= maxOpenCaptures {
		remaining, err := pruneDiscardedCaptures(parent, entries)
		if err != nil {
			return err
		}
		if remaining >= maxOpenCaptures {
			return &recording.AudioFailure{Code: recording.CodeCaptureQuota, Message: "未完成的录音草稿已达上限，请先保存或删除已有草稿。"}
		}
	}
	if err := os.Mkdir(draft, 0700); err != nil {
		return err
	}
	for _, directory := range []string{filepath.Dir(parent), filepath.Dir(filepath.Dir(parent))} {
		if err := syncCaptureDirectory(directory); err != nil {
			return err
		}
	}
	return syncCaptureDirectory(parent)
}

// A process can exit after persisting a discard marker but before removing its draft.
func pruneDiscardedCaptures(parent string, entries []os.DirEntry) (int, error) {
	remaining := len(entries)
	for _, entry := range entries {
		if !entry.IsDir() || !recording.SHA256(entry.Name()) {
			continue
		}
		discarded, err := hasAudioErasureMarker(filepath.Dir(parent), entry.Name())
		if err != nil {
			return 0, err
		}
		if !discarded {
			continue
		}
		if err := removeAudioDraft(parent, filepath.Join(parent, entry.Name())); err != nil {
			return 0, err
		}
		remaining--
	}
	return remaining, nil
}

func publishAudioChunk(draft, name string, data []byte) error {
	stage, err := os.CreateTemp(draft, ".incoming-")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	if _, err = stage.Write(data); err == nil {
		err = stage.Sync()
	}
	if closeErr := stage.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(stage.Name(), filepath.Join(draft, name)); err != nil {
		return err
	}
	return syncCaptureDirectory(draft)
}

func captureChunkName(chunk recording.CaptureChunk) string {
	return fmt.Sprintf("%04d-%s.pcm", chunk.Sequence, chunk.SHA256)
}

func readCaptureChunks(draft string) ([]recording.CaptureChunk, error) {
	files, err := os.ReadDir(draft)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	receipts := make([]recording.CaptureChunk, 0, len(files))
	for _, file := range files {
		if (file.IsDir() && file.Name() == previewDirectory) || strings.HasPrefix(file.Name(), ".incoming-") || file.Name() == firstChunkReceiptName ||
			file.Name() == captureCheckpointNames[0] || file.Name() == captureCheckpointNames[1] {
			continue
		}
		sequence := int64(len(receipts))
		name := file.Name()
		if !file.Type().IsRegular() || len(name) != 73 {
			return nil, fmt.Errorf("invalid stored capture chunk")
		}
		info, err := file.Info()
		if err != nil {
			return nil, err
		}
		chunk := recording.CaptureChunk{Sequence: sequence, Offset: sequence * recording.CaptureChunkSamples, Samples: info.Size() / recording.PCMBytesPerSample, SHA256: name[5:69]}
		if info.Size()%recording.PCMBytesPerSample != 0 || name != captureChunkName(chunk) ||
			!chunk.Valid(recording.MaxCaptureDurationMS*recording.PCMSampleRate/1000) ||
			(sequence > 0 && receipts[sequence-1].Samples != recording.CaptureChunkSamples) {
			return nil, fmt.Errorf("invalid stored capture sequence")
		}
		receipts = append(receipts, chunk)
	}
	return receipts, nil
}

func (s *Store) PrepareCapture(ctx context.Context, tenant, owner, id string, complete recording.CompleteCapture) (recording.Audio, error) {
	if !complete.Valid(s.captureSampleLimit()) {
		return recording.Audio{}, &recording.AudioFailure{Code: recording.CodeInvalidInput, Message: "录音长度、分段数量或标题无效。"}
	}
	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return recording.Audio{}, err
	}
	_, draft, final, key := s.captureDirectories(tenant, owner, id)
	if err := erasedAudio(filepath.Dir(final), key); err != nil {
		return recording.Audio{}, err
	}
	if manifest, err := readCaptureManifest(final); err == nil {
		if !manifest.Complete.SameSubmission(complete) {
			return recording.Audio{}, captureConflict("该录音的结束信息已经保存。")
		}
		if err := ensurePreparedCaptureWAV(ctx, draft, final, key, manifest); err != nil {
			return recording.Audio{}, err
		}
		return manifest.Audio, syncCaptureDirectory(filepath.Dir(final))
	} else if !errors.Is(err, os.ErrNotExist) {
		return recording.Audio{}, err
	}
	receipts, err := readCaptureChunks(draft)
	if err != nil {
		return recording.Audio{}, err
	}
	if int64(len(receipts)) != complete.Blocks || receipts[len(receipts)-1].Offset+receipts[len(receipts)-1].Samples != complete.Samples {
		return recording.Audio{}, captureConflict("录音仍有分段未收到，请补传后再保存。")
	}
	return buildCaptureAudio(ctx, draft, final, id, complete, receipts)
}

func (s *Store) CaptureTimeline(tenant, owner, key string) (recording.CaptureTimeline, error) {
	directory, err := s.readableAudioDirectory(tenant, owner, key)
	if err != nil {
		return recording.CaptureTimeline{}, err
	}
	manifest, err := readCaptureManifest(directory)
	if err != nil {
		return recording.CaptureTimeline{}, err
	}
	if manifest.Audio.StorageKey != key || !manifest.Complete.Timeline.Valid(manifest.Complete.Samples) {
		return recording.CaptureTimeline{}, errors.New("invalid stored capture timeline")
	}
	return manifest.Complete.Timeline, nil
}

func buildCaptureAudio(ctx context.Context, draft, final, id string, complete recording.CompleteCapture, chunks []recording.CaptureChunk) (recording.Audio, error) {
	firstReceived, err := firstChunkReceivedAt(draft)
	if err != nil {
		return recording.Audio{}, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(final), ".audio-")
	if err != nil {
		return recording.Audio{}, err
	}
	defer os.RemoveAll(stage)
	hashText, err := writeCaptureWAV(ctx, draft, filepath.Join(stage, "normalized.wav"), complete.Samples, chunks)
	if err != nil {
		return recording.Audio{}, err
	}
	if err := copyPreviewHistory(draft, stage, chunks); err != nil {
		return recording.Audio{}, err
	}
	size := complete.Samples*recording.PCMBytesPerSample + recording.WAVHeaderBytes
	audio := recording.Audio{
		StorageKey: captureStorageKey(id), OriginalFormat: recording.AudioMIME, SourceSHA: hashText, SourceBytes: size,
		WAVSHA: hashText, WAVBytes: size, DurationMS: (complete.Samples*1000 + recording.PCMSampleRate - 1) / recording.PCMSampleRate,
	}
	manifest, err := json.Marshal(captureManifest{CaptureID: id, Complete: complete, Chunks: chunks, Audio: audio, FirstChunkReceivedAt: firstReceived})
	if err != nil {
		return recording.Audio{}, err
	}
	if _, _, err := writeSource(filepath.Join(stage, "capture.json"), bytes.NewReader(manifest), int64(len(manifest))); err != nil {
		return recording.Audio{}, err
	}
	if err := syncCaptureDirectory(stage); err != nil {
		return recording.Audio{}, err
	}
	if err := os.Rename(stage, final); err != nil {
		return recording.Audio{}, err
	}
	return audio, syncCaptureDirectory(filepath.Dir(final))
}

func writeCaptureWAV(ctx context.Context, draft, path string, samples int64, chunks []recording.CaptureChunk) (string, error) {
	wav, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer wav.Close()
	hash := sha256.New()
	writer := io.MultiWriter(wav, hash)
	if _, err := writer.Write(captureWAVHeader(samples)); err != nil {
		return "", err
	}
	for _, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := copyAudioChunk(writer, filepath.Join(draft, captureChunkName(chunk)), chunk.Samples*recording.PCMBytesPerSample, chunk.SHA256, recording.CodeCaptureChecksum); err != nil {
			return "", err
		}
	}
	if err := wav.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyAudioChunk(w io.Writer, path string, size int64, expectedHash, errorCode string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(w, hash), io.LimitReader(file, size+1))
	if err != nil {
		return err
	}
	if written != size || hex.EncodeToString(hash.Sum(nil)) != expectedHash {
		return &recording.AudioFailure{Code: errorCode, Message: "服务端音频分段校验失败。"}
	}
	return nil
}

// The caller has verified the replay body and matched it to the stored receipt.
// Restore damaged bytes before returning a receipt the client can discard against.
func repairReplayedAudioChunk(directory, name string, data []byte, checksum, failureCode string) error {
	err := copyAudioChunk(io.Discard, filepath.Join(directory, name), int64(len(data)), checksum, failureCode)
	var failure *recording.AudioFailure
	if errors.As(err, &failure) && failure.Code == failureCode {
		return publishAudioChunk(directory, name, data)
	}
	return err
}

func captureWAVHeader(samples int64) []byte {
	header := make([]byte, recording.WAVHeaderBytes)
	size := uint32(samples * recording.PCMBytesPerSample)
	copy(header, "RIFF")
	binary.LittleEndian.PutUint32(header[4:], size+36)
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], recording.PCMSampleRate)
	binary.LittleEndian.PutUint32(header[28:], recording.PCMBytesPerSecond)
	binary.LittleEndian.PutUint16(header[32:], recording.PCMBytesPerSample)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], size)
	return header
}

func readCaptureManifest(final string) (captureManifest, error) {
	var manifest captureManifest
	data, err := os.ReadFile(filepath.Join(final, "capture.json"))
	if err != nil {
		return manifest, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}

func (s *Store) ClearCapture(tenant, owner, id string) error {
	defer s.lockCaptures(tenant, owner)()
	parent, draft, _, _ := s.captureDirectories(tenant, owner, id)
	return removeAudioDraft(parent, draft)
}

func (s *Store) PreparedCaptureKeysAtCapacity(ctx context.Context, tenant, owner, id string) ([]string, error) {
	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parent, draft, final, key := s.captureDirectories(tenant, owner, id)
	for _, existing := range []string{draft, final} {
		if _, err := os.Lstat(existing); !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if deleted, err := hasAudioErasureMarker(filepath.Dir(parent), key); err != nil || deleted {
		return nil, err
	}
	entries, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || len(entries) < maxOpenCaptures {
		return nil, err
	}
	var keys []string
	for _, entry := range entries {
		key := entry.Name()
		if !entry.IsDir() || !recording.SHA256(key) {
			continue
		}
		manifest, err := os.Lstat(filepath.Join(filepath.Dir(parent), key, "capture.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if manifest.Mode().IsRegular() {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// The caller has verified the owner's committed audio asset through Runtime.
func (s *Store) ReclaimCommittedCaptureDraft(ctx context.Context, tenant, owner, key string) (bool, error) {
	if !recording.SHA256(key) {
		return false, errors.New("invalid committed capture key")
	}
	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	parent, _, _, _ := s.captureDirectories(tenant, owner, "")
	draft := filepath.Join(parent, key)
	info, err := os.Lstat(draft)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.IsDir() {
		return false, err
	}
	final, err := s.readableAudioDirectory(tenant, owner, key)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	manifest, err := readCaptureManifest(final)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || manifest.Audio.StorageKey != key {
		return false, err
	}
	err = verifyPreparedCaptureWAV(ctx, final, key, manifest)
	if errors.Is(err, errInvalidAudioBytes) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := removeAudioDraft(parent, draft); err != nil {
		return false, err
	}
	return true, nil
}

func syncCaptureDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func captureConflict(message string) error {
	return &recording.AudioFailure{Code: recording.CodeCaptureSequence, Message: message}
}
