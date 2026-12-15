package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func (s *Store) ensurePreparedFileUpload(ctx context.Context, paths fileUploadPaths, manifest fileUploadManifest) error {
	audio := manifest.Audio
	if audio.StorageKey != paths.key || audio.SourceBytes != manifest.Complete.FileBytes ||
		audio.WAVBytes <= recording.WAVHeaderBytes || !recording.SHA256(audio.SourceSHA) || !recording.SHA256(audio.WAVSHA) {
		return errors.New("invalid saved file upload metadata")
	}
	err := checkStoredAudioFile(ctx, filepath.Join(paths.final, "original"), audio.SourceBytes, audio.SourceSHA)
	if errors.Is(err, errInvalidAudioBytes) {
		err = restoreFileUploadOriginal(ctx, paths, manifest)
	}
	if err != nil {
		return err
	}
	err = checkStoredAudioFile(ctx, filepath.Join(paths.final, "normalized.wav"), audio.WAVBytes, audio.WAVSHA)
	if errors.Is(err, errInvalidAudioBytes) {
		return s.restoreFileUploadWAV(ctx, paths, audio)
	}
	return err
}

func preservePreparedFileUploadPart(ctx context.Context, paths fileUploadPaths, chunk recording.FileUploadChunk, data []byte) error {
	original, _, err := openStoredAudioFile(filepath.Join(paths.final, "original"))
	if err == nil {
		defer original.Close()
		offset := chunk.Sequence * recording.FileUploadChunkBytes
		err = checkAudioIntegrity(ctx, io.NewSectionReader(original, offset, chunk.Size()), chunk.Size(), chunk.SHA256)
	}
	if err == nil {
		return syncCaptureDirectory(paths.owner)
	}
	if !errors.Is(err, errInvalidAudioBytes) {
		return err
	}
	if err := openFileUploadDraft(paths); err != nil {
		return err
	}
	return publishAudioChunk(paths.draft, fileUploadChunkName(chunk), data)
}

func restoreFileUploadOriginal(ctx context.Context, paths fileUploadPaths, manifest fileUploadManifest) error {
	expected := manifest.Audio.SourceBytes
	if expected <= 0 || int64(len(manifest.Chunks)) != (expected-1)/recording.FileUploadChunkBytes+1 {
		return errors.New("invalid saved file upload parts")
	}
	originalPath := filepath.Join(paths.final, "original")
	source, _, err := openStoredAudioFile(originalPath)
	if err != nil && !errors.Is(err, errInvalidAudioBytes) {
		return err
	}
	if source != nil {
		defer source.Close()
	}
	stage, err := os.CreateTemp(paths.final, ".original-repair-")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	checksum := sha256.New()
	writer := io.MultiWriter(stage, checksum)
	data := make([]byte, recording.FileUploadChunkBytes)
	var damaged []int64
	for index, chunk := range manifest.Chunks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if chunk.Sequence != int64(index) || chunk.FileBytes != expected || !chunk.Valid(recording.MaxSourceBytes) {
			return errors.New("invalid saved file upload part")
		}
		part := data[:chunk.Size()]
		err := readFileUploadPart(source, part, chunk.Sequence*recording.FileUploadChunkBytes, chunk.SHA256)
		if errors.Is(err, errInvalidAudioBytes) {
			err = readReplacementFileUploadPart(paths.draft, chunk, part)
		}
		if errors.Is(err, errInvalidAudioBytes) {
			damaged = append(damaged, chunk.Sequence)
			writer = io.Discard
			continue
		}
		if err != nil {
			return err
		}
		if _, err := writer.Write(part); err != nil {
			return err
		}
	}
	if len(damaged) != 0 {
		return &recording.FileUploadRepair{Sequences: damaged}
	}
	if hex.EncodeToString(checksum.Sum(nil)) != manifest.Audio.SourceSHA {
		return fileUploadIntegrityFailure()
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	if err := os.Rename(stage.Name(), originalPath); err != nil {
		return err
	}
	return syncCaptureDirectory(paths.final)
}

func readReplacementFileUploadPart(draft string, chunk recording.FileUploadChunk, part []byte) error {
	file, size, err := openStoredAudioFile(filepath.Join(draft, fileUploadChunkName(chunk)))
	if err != nil {
		return err
	}
	defer file.Close()
	if size != chunk.Size() {
		return errInvalidAudioBytes
	}
	return readFileUploadPart(file, part, 0, chunk.SHA256)
}

func readFileUploadPart(file *os.File, data []byte, offset int64, expected string) error {
	if file == nil {
		return errInvalidAudioBytes
	}
	if _, err := file.ReadAt(data, offset); err != nil {
		if errors.Is(err, io.EOF) {
			return errInvalidAudioBytes
		}
		return err
	}
	hash := sha256.Sum256(data)
	if hex.EncodeToString(hash[:]) != expected {
		return errInvalidAudioBytes
	}
	return nil
}

func (s *Store) restoreFileUploadWAV(ctx context.Context, paths fileUploadPaths, audio recording.Audio) error {
	select {
	case s.conversions <- struct{}{}:
		defer func() { <-s.conversions }()
	default:
		return &recording.AudioFailure{Code: recording.CodeAudioStorage, Message: "当前正在处理其他录音，请稍后重试。"}
	}
	stage, err := os.MkdirTemp(paths.owner, ".audio-repair-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	replacement := filepath.Join(stage, "normalized.wav")
	format, duration, err := normalize(ctx, filepath.Join(paths.final, "original"), replacement, s.maxDuration)
	if err != nil {
		return err
	}
	if format != audio.OriginalFormat || duration != audio.DurationMS {
		return fileUploadIntegrityFailure()
	}
	size, checksum, err := fileHash(replacement, true)
	if err != nil {
		return err
	}
	if size != audio.WAVBytes || checksum != audio.WAVSHA {
		return fileUploadIntegrityFailure()
	}
	if err := os.Rename(replacement, filepath.Join(paths.final, "normalized.wav")); err != nil {
		return err
	}
	return syncCaptureDirectory(paths.final)
}

func fileUploadIntegrityFailure() *recording.AudioFailure {
	return &recording.AudioFailure{Code: recording.CodeUploadChecksum, Message: "已保存的文件未通过校验，暂不能确认录音已保存。"}
}
