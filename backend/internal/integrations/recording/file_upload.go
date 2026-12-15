package recording

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const (
	maxFileUploadDrafts = 4
	fileUploadDraftAge  = 24 * time.Hour
)

type fileUploadManifest struct {
	Complete             recording.CompleteFileUpload `json:"complete"`
	Chunks               []recording.FileUploadChunk  `json:"chunks"`
	Audio                recording.Audio              `json:"audio"`
	FirstChunkReceivedAt int64                        `json:"first_chunk_received_at,omitempty"`
}

type fileUploadPaths struct {
	owner, parent, draft, final, key string
}

func (s *Store) fileUploadPaths(tenant, owner, id string) fileUploadPaths {
	base := s.ownerDirectory(tenant, owner)
	key := digest("recorder-file-upload-v1", id)
	if recording.IsClipUpload(id) {
		key = digest("recorder-clip-upload-v1", tenant, owner, id)
	}
	parent := filepath.Join(base, ".file-uploads")
	return fileUploadPaths{owner: base, parent: parent, draft: filepath.Join(parent, key), final: filepath.Join(base, key), key: key}
}

func (s *Store) lockFileUploads(tenant, owner string) func() {
	sum := sha256.Sum256([]byte(tenant + "\x00" + owner))
	lock := &s.fileUploadLocks[int(sum[0])%len(s.fileUploadLocks)]
	lock.Lock()
	return lock.Unlock
}

func (s *Store) PutFileUploadChunk(ctx context.Context, tenant, owner, id string, chunk recording.FileUploadChunk, body io.Reader) error {
	if !chunk.Valid(s.SourceLimit()) {
		return &recording.AudioFailure{Code: recording.CodeInvalidInput, Message: "文件分段的序号、大小或校验和无效。"}
	}
	data, err := io.ReadAll(io.LimitReader(body, chunk.Size()+1))
	if err != nil {
		return err
	}
	if int64(len(data)) != chunk.Size() {
		return &recording.AudioFailure{Code: recording.CodeInvalidAudio, Message: "文件分段大小不符。"}
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != chunk.SHA256 {
		return &recording.AudioFailure{Code: recording.CodeUploadChecksum, Message: "文件分段的校验和不一致。"}
	}
	defer s.lockFileUploads(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return err
	}
	paths := s.fileUploadPaths(tenant, owner, id)
	chunks, finalized, err := readFileUploadChunks(paths)
	if err != nil {
		return err
	}
	var next int64
	for _, saved := range chunks {
		if saved.Sequence == next {
			next++
		}
		if saved.Sequence != chunk.Sequence {
			continue
		}
		if saved != chunk {
			return fileUploadConflict("同一分段序号已保存了不同的文件内容。")
		}
		if finalized {
			return preservePreparedFileUploadPart(ctx, paths, chunk, data)
		}
		if err := repairReplayedAudioChunk(paths.draft, fileUploadChunkName(chunk), data, chunk.SHA256, recording.CodeUploadChecksum); err != nil {
			return err
		}
		return syncCaptureDirectory(paths.draft)
	}
	switch {
	case finalized || chunk.Sequence != next:
		return fileUploadConflict("文件分段顺序不符，请从已确认的位置继续上传。")
	case len(chunks) > 0 && chunks[0].FileBytes != chunk.FileBytes:
		return fileUploadConflict("文件大小与已保存的分段不一致。")
	case len(chunks) == 0:
		if err := openFileUploadDraft(paths); err != nil {
			return err
		}
		if err := recordFirstChunkReceipt(paths.draft); err != nil {
			return err
		}
	}
	return publishAudioChunk(paths.draft, fileUploadChunkName(chunk), data)
}

func (s *Store) FileUploadProgress(ctx context.Context, tenant, owner, id string) (recording.FileUploadProgress, error) {
	defer s.lockFileUploads(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return recording.FileUploadProgress{}, err
	}
	paths := s.fileUploadPaths(tenant, owner, id)
	chunks, finalized, err := readFileUploadChunks(paths)
	if err != nil || len(chunks) == 0 {
		return recording.FileUploadProgress{}, err
	}
	directory := paths.draft
	if finalized {
		directory = paths.owner
	}
	if err := syncCaptureDirectory(directory); err != nil {
		return recording.FileUploadProgress{}, err
	}
	return recording.FileUploadProgress{FileBytes: chunks[0].FileBytes, ReceivedBytes: fileUploadReceivedBytes(chunks), Chunks: chunks}, nil
}

func fileUploadReceivedBytes(chunks []recording.FileUploadChunk) int64 {
	var received int64
	for _, chunk := range chunks {
		received += chunk.Size()
	}
	return received
}

func (s *Store) ReviewFileUploadDiscard(ctx context.Context, tenant, owner, id string) (recording.FileUploadDiscardVersion, error) {
	defer s.lockFileUploads(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return recording.FileUploadDiscardVersion{}, err
	}
	version, _, err := fileUploadDiscardVersion(s.fileUploadPaths(tenant, owner, id))
	return version, err
}

func fileUploadDiscardVersion(paths fileUploadPaths) (recording.FileUploadDiscardVersion, bool, error) {
	var version recording.FileUploadDiscardVersion
	discarded, err := hasAudioErasureMarker(paths.owner, paths.key)
	if err != nil {
		return version, false, err
	}
	if discarded {
		version.Revision = digest("recorder-file-upload-discarded-v1", filepath.Base(paths.owner), paths.key)
		return version, true, nil
	}
	chunks, prepared, err := readFileUploadChunks(paths)
	if err != nil {
		return version, false, err
	}
	if !prepared {
		if _, err := os.Lstat(paths.final); err == nil {
			return version, false, errors.New("prepared upload manifest is missing")
		} else if !errors.Is(err, os.ErrNotExist) {
			return version, false, err
		}
	}
	version.ReceivedBytes = fileUploadReceivedBytes(chunks)
	if len(chunks) == 0 {
		chunks = nil
	}
	version.Prepared = prepared
	// Include the state as well as the chunk hashes: preparation can finish without any new chunks.
	data, err := json.Marshal(struct {
		Prepared bool
		Chunks   []recording.FileUploadChunk
	}{prepared, chunks})
	if err != nil {
		return version, false, err
	}
	version.Revision = digest("recorder-file-upload-draft-v1", filepath.Base(paths.owner), paths.key, string(data))
	return version, false, nil
}

func (s *Store) DiscardFileUpload(ctx context.Context, tenant, owner, id, revision string) error {
	defer s.lockFileUploads(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return err
	}
	paths := s.fileUploadPaths(tenant, owner, id)
	current, discarded, err := fileUploadDiscardVersion(paths)
	if err != nil {
		return err
	}
	if !discarded && current.Revision != revision {
		return fileUploadConflict("服务端上传进度已变化，请核对后重新确认。")
	}
	if current.Prepared {
		return removeAudioDraft(paths.parent, paths.draft)
	}
	return s.discardAudioDraft(paths.parent, paths.draft, paths.key)
}

func (s *Store) PrepareFileUpload(ctx context.Context, tenant, owner, id string, complete recording.CompleteFileUpload) (recording.PreparedFileUpload, error) {
	if !complete.Valid(s.SourceLimit()) {
		return recording.PreparedFileUpload{}, &recording.AudioFailure{Code: recording.CodeInvalidInput, Message: "文件大小、录音标题、场合或录制时间无效。"}
	}
	defer s.lockFileUploads(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return recording.PreparedFileUpload{}, err
	}
	paths := s.fileUploadPaths(tenant, owner, id)
	if err := erasedAudio(paths.owner, paths.key); err != nil {
		return recording.PreparedFileUpload{}, err
	}
	manifest, err := readFileUploadManifest(paths.final)
	if err == nil {
		if manifest.Complete != complete {
			return recording.PreparedFileUpload{}, fileUploadConflict("该文件的提交信息已经保存。")
		}
		if err := s.ensurePreparedFileUpload(ctx, paths, manifest); err != nil {
			return recording.PreparedFileUpload{}, err
		}
		if err := syncCaptureDirectory(paths.owner); err != nil {
			return recording.PreparedFileUpload{}, err
		}
		return verifiedFileUpload(manifest.Audio, manifest.Chunks)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return recording.PreparedFileUpload{}, err
	}
	chunks, _, err := readFileUploadChunks(paths)
	if err != nil {
		return recording.PreparedFileUpload{}, err
	}
	count := (complete.FileBytes-1)/recording.FileUploadChunkBytes + 1
	if int64(len(chunks)) != count || chunks[0].FileBytes != complete.FileBytes {
		return recording.PreparedFileUpload{}, fileUploadConflict("文件仍有分段未收到，请补传后再保存。")
	}
	select {
	case s.conversions <- struct{}{}:
		defer func() { <-s.conversions }()
	default:
		return recording.PreparedFileUpload{}, &recording.AudioFailure{Code: recording.CodeAudioStorage, Message: "当前正在处理其他录音，请稍后重试。"}
	}
	audio, err := s.publishFileUpload(ctx, paths, complete, chunks)
	if err != nil {
		return recording.PreparedFileUpload{}, err
	}
	return verifiedFileUpload(audio, chunks)
}

func verifiedFileUpload(audio recording.Audio, chunks []recording.FileUploadChunk) (recording.PreparedFileUpload, error) {
	hashes := make([]string, len(chunks))
	for i, chunk := range chunks {
		hashes[i] = chunk.SHA256
	}
	// Use the browser's existing file-draft fingerprint over ordered part hashes.
	fingerprintInput, err := json.Marshal([3]any{audio.SourceBytes, recording.FileUploadChunkBytes, hashes})
	if err != nil {
		return recording.PreparedFileUpload{}, err
	}
	sum := sha256.Sum256(fingerprintInput)
	return recording.PreparedFileUpload{Audio: audio, Fingerprint: hex.EncodeToString(sum[:])}, nil
}

func (s *Store) publishFileUpload(ctx context.Context, paths fileUploadPaths, complete recording.CompleteFileUpload, chunks []recording.FileUploadChunk) (recording.Audio, error) {
	firstReceived, err := firstChunkReceivedAt(paths.draft)
	if err != nil {
		return recording.Audio{}, err
	}
	stage, err := os.MkdirTemp(paths.owner, ".audio-")
	if err != nil {
		return recording.Audio{}, err
	}
	defer os.RemoveAll(stage)
	original, standard := filepath.Join(stage, "original"), filepath.Join(stage, "normalized.wav")
	sourceHash, err := assembleFileUpload(ctx, paths.draft, original, chunks)
	if err != nil {
		return recording.Audio{}, err
	}
	started := time.Now()
	format, duration, err := normalize(ctx, original, standard, s.maxDuration)
	fields := []zap.Field{zap.Int64("duration_ms", time.Since(started).Milliseconds())}
	if err != nil {
		code := recording.CodeAudioStorage
		var audioFailure *recording.AudioFailure
		if errors.As(err, &audioFailure) {
			code = audioFailure.Code
		}
		failure := recording.PublicFailure(code)
		fields = append(fields, zap.String("error_code", failure.Code), zap.String("error_message", failure.Message))
	}
	logging.FromContext(ctx).Info("recording_audio_transcode_finished", fields...)
	if err != nil {
		return recording.Audio{}, err
	}
	wavBytes, wavHash, err := fileHash(standard, true)
	if err != nil {
		return recording.Audio{}, err
	}
	audio := recording.Audio{StorageKey: paths.key, OriginalFormat: format, SourceSHA: sourceHash, SourceBytes: complete.FileBytes, WAVSHA: wavHash, WAVBytes: wavBytes, DurationMS: duration}
	data, err := json.Marshal(fileUploadManifest{Complete: complete, Chunks: chunks, Audio: audio, FirstChunkReceivedAt: firstReceived})
	if err != nil {
		return recording.Audio{}, err
	}
	if _, _, err := writeSource(filepath.Join(stage, "file-upload.json"), bytes.NewReader(data), int64(len(data))); err != nil {
		return recording.Audio{}, err
	}
	if err := ctx.Err(); err != nil {
		return recording.Audio{}, err
	}
	if err := syncCaptureDirectory(stage); err != nil {
		return recording.Audio{}, err
	}
	if err := os.Rename(stage, paths.final); err != nil {
		return recording.Audio{}, err
	}
	return audio, syncCaptureDirectory(paths.owner)
}

func assembleFileUpload(ctx context.Context, draft, original string, chunks []recording.FileUploadChunk) (string, error) {
	file, err := os.OpenFile(original, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	writer := io.MultiWriter(file, hash)
	var damaged []int64
	for _, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := copyAudioChunk(writer, filepath.Join(draft, fileUploadChunkName(chunk)), chunk.Size(), chunk.SHA256, recording.CodeUploadChecksum); err != nil {
			var failure *recording.AudioFailure
			if !errors.As(err, &failure) || failure.Code != recording.CodeUploadChecksum {
				return "", err
			}
			damaged = append(damaged, chunk.Sequence)
			writer = io.Discard
		}
	}
	if len(damaged) > 0 {
		return "", &recording.FileUploadRepair{Sequences: damaged}
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), file.Close()
}

func fileUploadChunkName(chunk recording.FileUploadChunk) string {
	return fmt.Sprintf("%04d-%d-%s.part", chunk.Sequence, chunk.FileBytes, chunk.SHA256)
}

func readFileUploadChunks(paths fileUploadPaths) ([]recording.FileUploadChunk, bool, error) {
	if err := erasedAudio(paths.owner, paths.key); err != nil {
		return nil, false, err
	}
	if manifest, err := readFileUploadManifest(paths.final); err == nil {
		return manifest.Chunks, true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	files, err := os.ReadDir(paths.draft)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	chunks := make([]recording.FileUploadChunk, 0, len(files))
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".incoming-") || file.Name() == firstChunkReceiptName {
			continue
		}
		pieces := strings.Split(strings.TrimSuffix(file.Name(), ".part"), "-")
		if len(pieces) != 3 || !file.Type().IsRegular() {
			return nil, false, errors.New("invalid stored file upload chunk")
		}
		sequence, err := strconv.ParseInt(pieces[0], 10, 64)
		if err != nil {
			return nil, false, err
		}
		total, err := strconv.ParseInt(pieces[1], 10, 64)
		if err != nil {
			return nil, false, err
		}
		chunk := recording.FileUploadChunk{Sequence: sequence, FileBytes: total, SHA256: pieces[2]}
		// The filename records the accepted chunk. Its bytes are checked during
		// assembly or replay so a truncated part can still be repaired in place.
		if !chunk.Valid(recording.MaxSourceBytes) || file.Name() != fileUploadChunkName(chunk) {
			return nil, false, errors.New("invalid stored file upload sequence")
		}
		if len(chunks) > 0 && (chunks[len(chunks)-1].Sequence >= sequence || chunks[0].FileBytes != total) {
			return nil, false, errors.New("invalid stored file upload sequence")
		}
		chunks = append(chunks, chunk)
	}
	return chunks, false, nil
}

func readFileUploadManifest(path string) (fileUploadManifest, error) {
	var manifest fileUploadManifest
	data, err := os.ReadFile(filepath.Join(path, "file-upload.json"))
	if err != nil {
		return manifest, err
	}
	err = json.Unmarshal(data, &manifest)
	return manifest, err
}

func openFileUploadDraft(paths fileUploadPaths) error {
	if err := os.MkdirAll(paths.parent, 0700); err != nil {
		return err
	}
	if _, err := os.Stat(paths.draft); err == nil {
		return syncFileUploadParents(paths)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(paths.parent)
	if err != nil {
		return err
	}
	active := 0
	for _, entry := range entries {
		discarded, err := hasAudioErasureMarker(paths.owner, entry.Name())
		if err != nil {
			return err
		}
		if discarded {
			if err := removeAudioDraft(paths.parent, filepath.Join(paths.parent, entry.Name())); err != nil {
				return err
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if time.Since(info.ModTime()) < fileUploadDraftAge {
			active++
		} else if err := os.RemoveAll(filepath.Join(paths.parent, entry.Name())); err != nil {
			return err
		}
	}
	if active >= maxFileUploadDrafts {
		return &recording.AudioFailure{Code: recording.CodeUploadQuota, Message: "待完成的文件上传已达上限，请先完成或取消已有上传。"}
	}
	if err := os.Mkdir(paths.draft, 0700); err != nil {
		return err
	}
	return syncFileUploadParents(paths)
}

func syncFileUploadParents(paths fileUploadPaths) error {
	for _, path := range []string{paths.parent, paths.owner, filepath.Dir(paths.owner)} {
		if err := syncCaptureDirectory(path); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ClearFileUpload(tenant, owner, id string) error {
	defer s.lockFileUploads(tenant, owner)()
	paths := s.fileUploadPaths(tenant, owner, id)
	return removeAudioDraft(paths.parent, paths.draft)
}

func fileUploadConflict(message string) error {
	return &recording.AudioFailure{Code: recording.CodeUploadSequence, Message: message}
}
