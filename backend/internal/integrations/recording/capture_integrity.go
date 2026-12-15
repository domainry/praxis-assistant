package recording

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func verifyPreparedCaptureWAV(ctx context.Context, final, key string, manifest captureManifest) error {
	file, err := openPreparedCaptureWAV(final, key, manifest)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return checkAudioIntegrity(ctx, file, manifest.Audio.WAVBytes, manifest.Audio.WAVSHA)
}

func verifyPreparedCaptureChunk(ctx context.Context, final, key string, manifest captureManifest, chunk recording.CaptureChunk) error {
	file, err := openPreparedCaptureWAV(final, key, manifest)
	if err != nil {
		return err
	}
	defer file.Close()
	start := recording.WAVHeaderBytes + chunk.Offset*recording.PCMBytesPerSample
	size := chunk.Samples * recording.PCMBytesPerSample
	return checkAudioIntegrity(ctx, io.NewSectionReader(file, start, size), size, chunk.SHA256)
}

func openPreparedCaptureWAV(final, key string, manifest captureManifest) (*os.File, error) {
	samples := manifest.Complete.Samples
	size := recording.WAVHeaderBytes + samples*recording.PCMBytesPerSample
	if samples <= 0 || samples > recording.MaxCaptureDurationMS*recording.PCMSampleRate/1000 ||
		manifest.Audio.StorageKey != key || manifest.Audio.WAVBytes != size || !recording.SHA256(manifest.Audio.WAVSHA) {
		return nil, errors.New("invalid saved capture WAV metadata")
	}
	file, actual, err := openStoredAudioFile(filepath.Join(final, "normalized.wav"))
	if err != nil {
		return nil, err
	}
	if actual != size {
		file.Close()
		return nil, errInvalidAudioBytes
	}
	var header [recording.WAVHeaderBytes]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		file.Close()
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, errInvalidAudioBytes
		}
		return nil, err
	}
	if !bytes.Equal(header[:], captureWAVHeader(samples)) {
		file.Close()
		return nil, errInvalidAudioBytes
	}
	return file, nil
}

func ensurePreparedCaptureWAV(ctx context.Context, draft, final, key string, manifest captureManifest) error {
	err := verifyPreparedCaptureWAV(ctx, final, key, manifest)
	if errors.Is(err, errInvalidAudioBytes) {
		return restoreCaptureWAV(ctx, draft, final, manifest)
	}
	return err
}

func restoreCaptureWAV(ctx context.Context, draft, final string, manifest captureManifest) error {
	chunks, err := readCaptureChunks(draft)
	if err != nil {
		return err
	}
	if len(chunks) == 0 || !slices.Equal(chunks, manifest.Chunks) {
		return unusableCaptureWAV()
	}
	stage, err := os.MkdirTemp(filepath.Dir(final), ".audio-repair-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	replacement := filepath.Join(stage, "normalized.wav")
	checksum, err := writeCaptureWAV(ctx, draft, replacement, manifest.Complete.Samples, chunks)
	if errors.Is(err, os.ErrNotExist) {
		return unusableCaptureWAV()
	}
	if err != nil {
		return err
	}
	if checksum != manifest.Audio.WAVSHA {
		return unusableCaptureWAV()
	}
	// Publish only a byte-for-byte replacement of the original prepared WAV.
	if err := os.Rename(replacement, filepath.Join(final, "normalized.wav")); err != nil {
		return err
	}
	return syncCaptureDirectory(final)
}

func unusableCaptureWAV() *recording.AudioFailure {
	return &recording.AudioFailure{Code: recording.CodeCaptureChecksum, Message: "已保存的录音文件未通过校验，暂不能确认录音已保存。"}
}
