package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const previewDirectory = ".preview"

type previewTranscriber interface {
	PreviewSpeech(context.Context, string, io.Reader, int64, int64) (recording.Transcript, error)
}

func previewName(block int64) string { return fmt.Sprintf("%04d.json", block) }

// A preview can only read an already acknowledged block in the caller's
// open draft. Never hold the capture lock across a model call.
func (s *Store) PreviewChunk(ctx context.Context, inference previewTranscriber, tenant, owner, id string, sequence int64) (recording.PreviewResult, error) {
	empty := recording.PreviewResult{}
	if sequence < 0 || sequence >= s.captureSampleLimit()/recording.CaptureChunkSamples {
		return empty, &recording.AudioFailure{Code: recording.CodeInvalidInput, Message: "录音分段编号无效。"}
	}
	_, draft, final, key := s.captureDirectories(tenant, owner, id)
	var wav bytes.Buffer

	chunk, err := func() (recording.CaptureChunk, error) {
		defer s.lockCaptures(tenant, owner)()
		if err := previewOpen(final, key); err != nil {
			return recording.CaptureChunk{}, err
		}
		chunks, err := readCaptureChunks(draft)
		if err != nil {
			return recording.CaptureChunk{}, err
		}
		if sequence >= int64(len(chunks)) || chunks[sequence].Samples != recording.CaptureChunkSamples {
			return recording.CaptureChunk{}, &recording.AudioFailure{Code: recording.CodeCaptureMissing, Message: "没有可预览的完整录音分段。"}
		}
		chunk := chunks[sequence]
		wav.Grow(int(chunk.Samples*recording.PCMBytesPerSample + recording.WAVHeaderBytes))
		wav.Write(captureWAVHeader(chunk.Samples))
		return chunk, copyAudioChunk(&wav, filepath.Join(draft, captureChunkName(chunk)), chunk.Samples*recording.PCMBytesPerSample, chunk.SHA256, recording.CodeCaptureChecksum)
	}()
	if err != nil {
		return empty, err
	}
	job := digest("preview", tenant, owner, id, previewName(sequence))
	transcript, err := inference.PreviewSpeech(ctx, job, bytes.NewReader(wav.Bytes()), int64(wav.Len()), recording.PreviewBlockMS)
	if err != nil && recording.InferenceFailureNotice(err).Code != recording.CodeNoSpeech {
		return empty, err
	}
	result, history, err := recording.PreviewTranscript(chunk, transcript)
	if err != nil {
		return empty, err
	}
	data, err := json.Marshal(history)
	if err != nil {
		return empty, err
	}

	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := previewOpen(final, key); err != nil {
		return empty, err
	}
	matches, err := storedCaptureChunkMatches(draft, chunk)
	if err != nil {
		return empty, err
	}
	if !matches {
		return empty, captureConflict("录音草稿已更改。")
	}
	dir := filepath.Join(draft, previewDirectory)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return empty, err
	}
	name := previewName(sequence)
	// A retried or concurrent call must not silently rewrite the provenance
	// of text already shown by another tab.
	previous, err := os.ReadFile(filepath.Join(dir, name))
	if err == nil {
		if !bytes.Equal(data, previous) {
			return empty, captureConflict("这个分段已经生成过不同的预览。")
		}
		return result, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return empty, err
	}
	if err := publishAudioChunk(dir, name, data); err != nil {
		return empty, err
	}
	return result, nil
}

func previewOpen(final, key string) error {
	if err := erasedAudio(filepath.Dir(final), key); err != nil {
		return err
	}
	if _, err := os.Lstat(final); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return captureConflict("录音已保存，请查看整场转录。")
}

// Freeze only the model's timing, temporary labels and content fingerprints
// with the audio. The draft text is never a second searchable transcript.
func copyPreviewHistory(draft, stage string, chunks []recording.CaptureChunk) error {
	dir := filepath.Join(draft, previewDirectory)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	dest := filepath.Join(stage, previewDirectory)
	if err := os.Mkdir(dest, 0700); err != nil {
		return err
	}
	for _, chunk := range chunks {
		name := previewName(chunk.Sequence)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var block recording.PreviewBlock
		if json.Unmarshal(data, &block) != nil || block.AudioSHA != chunk.SHA256 || block.Block != chunk.Sequence || len(block.Turns) > recording.MaxPreviewTurns {
			continue
		}
		if _, _, err := writeSource(filepath.Join(dest, name), bytes.NewReader(data), int64(len(data))); err != nil {
			return err
		}
	}
	return syncCaptureDirectory(dest)
}

func (s *Store) PreviewHistory(tenant, owner, key string, first, last int64) (recording.PreviewHistory, error) {
	directory, err := s.readableAudioDirectory(tenant, owner, key)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(directory, previewDirectory)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	history := recording.PreviewHistory{}
	for i := max(first, 0); i <= last && i < recording.MaxCaptureDurationMS/recording.PreviewBlockMS; i++ {
		data, err := os.ReadFile(filepath.Join(dir, previewName(i)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var block recording.PreviewBlock
		if json.Unmarshal(data, &block) != nil || block.Block != i || len(block.Turns) > recording.MaxPreviewTurns || !recording.SHA256(block.AudioSHA) {
			return nil, recording.ErrInvalidTranscript
		}
		history[i] = block
	}
	return history, nil
}
