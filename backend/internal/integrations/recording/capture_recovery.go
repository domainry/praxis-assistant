package recording

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

var captureCheckpointNames = [2]string{".recovery-0.json", ".recovery-1.json"}

type captureCheckpoint struct {
	ID       string                    `json:"id"`
	Chunk    recording.CaptureChunk    `json:"chunk"`
	Complete recording.CompleteCapture `json:"complete"`
}

func writeCaptureCheckpoint(draft, id string, chunk recording.CaptureChunk, complete recording.CompleteCapture) error {
	if complete.Timeline.EndReason == "" {
		complete.Timeline.EndReason = recording.CaptureDraftEnded
	}
	data, err := json.Marshal(captureCheckpoint{ID: id, Chunk: chunk, Complete: complete})
	if err != nil {
		return err
	}
	return publishAudioChunk(draft, captureCheckpointNames[chunk.Sequence%2], data)
}

func readCaptureCheckpoint(draft string, chunk recording.CaptureChunk) (captureCheckpoint, error) {
	var checkpoint captureCheckpoint
	data, err := os.ReadFile(filepath.Join(draft, captureCheckpointNames[chunk.Sequence%2]))
	if err != nil {
		return checkpoint, err
	}
	if err := json.Unmarshal(data, &checkpoint); err != nil {
		return checkpoint, err
	}
	if checkpoint.Chunk != chunk || checkpoint.Complete.Samples != chunk.Offset+chunk.Samples ||
		checkpoint.Complete.Blocks != chunk.Sequence+1 {
		return captureCheckpoint{}, os.ErrNotExist
	}
	return checkpoint, nil
}

func captureRecoveryRevision(complete recording.CompleteCapture, chunks []recording.CaptureChunk) (string, error) {
	data, err := json.Marshal(captureManifest{Complete: complete, Chunks: chunks})
	if err != nil {
		return "", err
	}
	return digest("recorder-capture-recovery-v1", string(data)), nil
}

func requireCaptureRecoveryRevision(complete recording.CompleteCapture, chunks []recording.CaptureChunk, expected string) error {
	revision, err := captureRecoveryRevision(complete, chunks)
	if err != nil {
		return err
	}
	if revision != expected {
		return changedCaptureRecovery()
	}
	return nil
}

func (s *Store) CaptureRecoveries(ctx context.Context, tenant, owner string) (recording.CaptureRecoveryList, error) {
	defer s.lockCaptures(tenant, owner)()
	parent, _, _, _ := s.captureDirectories(tenant, owner, "")
	result := recording.CaptureRecoveryList{Items: []recording.CaptureRecovery{}}
	entries, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return recording.CaptureRecoveryList{}, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return recording.CaptureRecoveryList{}, err
		}
		if !entry.IsDir() || !recording.SHA256(entry.Name()) {
			continue
		}
		deleted, err := hasAudioErasureMarker(filepath.Dir(parent), entry.Name())
		if err != nil {
			return recording.CaptureRecoveryList{}, err
		}
		if deleted {
			continue
		}
		item, err := captureRecoveryEntry(parent, entry.Name())
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			// A damaged checkpoint belongs to one draft. Keep the PCM in place
			// so an upload replay can repair it without blocking other recoveries.
			result.Unavailable++
			continue
		}
		result.Items = append(result.Items, item)
	}
	items := result.Items
	sort.Slice(items, func(i, j int) bool {
		if items[i].RecordedAt != items[j].RecordedAt {
			return items[i].RecordedAt > items[j].RecordedAt
		}
		return items[i].ID < items[j].ID
	})
	return result, nil
}

func captureRecoveryEntry(parent, key string) (recording.CaptureRecovery, error) {
	draft := filepath.Join(parent, key)
	manifest, err := readCaptureManifest(filepath.Join(filepath.Dir(parent), key))
	prepared := err == nil
	switch {
	case prepared:
		if err := validatePreparedCaptureRecovery(key, manifest); err != nil {
			return recording.CaptureRecovery{}, err
		}
	case errors.Is(err, os.ErrNotExist):
		chunks, err := readCaptureChunks(draft)
		if err != nil {
			return recording.CaptureRecovery{}, err
		}
		if len(chunks) == 0 {
			return recording.CaptureRecovery{}, os.ErrNotExist
		}
		checkpoint, err := readCaptureCheckpoint(draft, chunks[len(chunks)-1])
		if err != nil {
			return recording.CaptureRecovery{}, err
		}
		if checkpoint.ID == "" || captureStorageKey(checkpoint.ID) != key || !checkpoint.Complete.Valid(recording.MaxCaptureDurationMS*recording.PCMSampleRate/1000) {
			return recording.CaptureRecovery{}, errors.New("invalid stored capture checkpoint")
		}
		manifest = captureManifest{CaptureID: checkpoint.ID, Complete: checkpoint.Complete, Chunks: chunks}
	default:
		return recording.CaptureRecovery{}, err
	}
	complete := manifest.Complete
	revision, err := captureRecoveryRevision(complete, manifest.Chunks)
	if err != nil {
		return recording.CaptureRecovery{}, err
	}
	return recording.CaptureRecovery{
		ID: manifest.CaptureID, Title: complete.Title, RecordedAt: complete.RecordedAt, Samples: complete.Samples,
		Revision: revision, Prepared: prepared, StorageKey: manifest.Audio.StorageKey,
	}, nil
}

func validatePreparedCaptureRecovery(key string, manifest captureManifest) error {
	if manifest.CaptureID == "" || captureStorageKey(manifest.CaptureID) != key || manifest.Audio.StorageKey != key {
		return errors.New("prepared capture does not belong to this directory")
	}
	complete := manifest.Complete
	const maxSamples = recording.MaxCaptureDurationMS * recording.PCMSampleRate / 1000
	if !complete.Valid(maxSamples) || int64(len(manifest.Chunks)) != complete.Blocks {
		return errors.New("invalid stored capture completion")
	}
	for index, chunk := range manifest.Chunks {
		remaining := complete.Samples - int64(index)*recording.CaptureChunkSamples
		if !chunk.Valid(maxSamples) || chunk.Sequence != int64(index) || chunk.Samples != min(remaining, recording.CaptureChunkSamples) {
			return errors.New("invalid prepared capture chunk receipts")
		}
	}
	return nil
}

func (s *Store) PrepareCaptureRecovery(ctx context.Context, tenant, owner, id, revision string) (recording.CompleteCapture, recording.Audio, error) {
	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return recording.CompleteCapture{}, recording.Audio{}, err
	}
	_, draft, final, key := s.captureDirectories(tenant, owner, id)
	if err := erasedAudio(filepath.Dir(final), key); err != nil {
		return recording.CompleteCapture{}, recording.Audio{}, err
	}
	if manifest, err := readCaptureManifest(final); err == nil {
		if err := validatePreparedCaptureRecovery(key, manifest); err != nil {
			return recording.CompleteCapture{}, recording.Audio{}, err
		}
		if err := requireCaptureRecoveryRevision(manifest.Complete, manifest.Chunks, revision); err != nil {
			return recording.CompleteCapture{}, recording.Audio{}, err
		}
		if err := ensurePreparedCaptureWAV(ctx, draft, final, key, manifest); err != nil {
			return recording.CompleteCapture{}, recording.Audio{}, err
		}
		return manifest.Complete, manifest.Audio, syncCaptureDirectory(filepath.Dir(final))
	} else if !errors.Is(err, os.ErrNotExist) {
		return recording.CompleteCapture{}, recording.Audio{}, err
	}
	complete, chunks, err := readCaptureRecovery(draft, id, revision)
	if err != nil {
		return recording.CompleteCapture{}, recording.Audio{}, err
	}
	audio, err := buildCaptureAudio(ctx, draft, final, id, complete, chunks)
	return complete, audio, err
}

func readCaptureRecovery(draft, id, revision string) (recording.CompleteCapture, []recording.CaptureChunk, error) {
	chunks, err := readCaptureChunks(draft)
	if err != nil {
		return recording.CompleteCapture{}, nil, err
	}
	if len(chunks) == 0 {
		return recording.CompleteCapture{}, nil, missingCaptureRecovery()
	}
	checkpoint, err := readCaptureCheckpoint(draft, chunks[len(chunks)-1])
	if errors.Is(err, os.ErrNotExist) {
		return recording.CompleteCapture{}, nil, missingCaptureRecovery()
	}
	if err != nil {
		return recording.CompleteCapture{}, nil, err
	}
	if checkpoint.ID != id || !checkpoint.Complete.Valid(recording.MaxCaptureDurationMS*recording.PCMSampleRate/1000) {
		return recording.CompleteCapture{}, nil, errors.New("invalid stored capture checkpoint")
	}
	if err := requireCaptureRecoveryRevision(checkpoint.Complete, chunks, revision); err != nil {
		return recording.CompleteCapture{}, nil, err
	}
	return checkpoint.Complete, chunks, nil
}

func (s *Store) CaptureDraftVersion(ctx context.Context, tenant, owner, id string) (recording.CaptureDraftVersion, error) {
	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return recording.CaptureDraftVersion{}, err
	}
	_, draft, final, key := s.captureDirectories(tenant, owner, id)
	base := filepath.Dir(final)
	empty := emptyCaptureDraftVersion(base, key)
	discarded, err := hasAudioErasureMarker(base, key)
	if err != nil || discarded {
		return empty, err
	}
	if manifest, err := readCaptureManifest(final); err == nil {
		if err := verifyPreparedCaptureWAV(ctx, final, key, manifest); err != nil {
			if errors.Is(err, errInvalidAudioBytes) {
				err = unusableCaptureWAV()
			}
			return recording.CaptureDraftVersion{}, err
		}
		revision, err := captureRecoveryRevision(manifest.Complete, manifest.Chunks)
		return recording.CaptureDraftVersion{Samples: manifest.Complete.Samples, Revision: revision, Prepared: true, StorageKey: key}, err
	} else if !errors.Is(err, os.ErrNotExist) {
		return recording.CaptureDraftVersion{}, err
	}
	if err := requireUncommittedCapture(final); err != nil {
		return recording.CaptureDraftVersion{}, err
	}
	return readCaptureDraftVersion(draft, id, empty)
}

func emptyCaptureDraftVersion(base, key string) recording.CaptureDraftVersion {
	return recording.CaptureDraftVersion{Revision: digest("recorder-empty-capture-v1", filepath.Base(base), key)}
}

func readCaptureDraftVersion(draft, id string, empty recording.CaptureDraftVersion) (recording.CaptureDraftVersion, error) {
	chunks, err := readCaptureChunks(draft)
	if err != nil || len(chunks) == 0 {
		return empty, err
	}
	last := chunks[len(chunks)-1]
	checkpoint, err := readCaptureCheckpoint(draft, last)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return recording.CaptureDraftVersion{}, err
	}
	if err == nil && checkpoint.ID != id {
		return recording.CaptureDraftVersion{}, errors.New("capture checkpoint does not belong to this draft")
	}
	revision, err := captureRecoveryRevision(checkpoint.Complete, chunks)
	return recording.CaptureDraftVersion{Samples: last.Offset + last.Samples, Revision: revision}, err
}

func requireUncommittedCapture(final string) error {
	if _, err := os.Lstat(final); err == nil {
		return captureConflict("这条草稿已进入保存流程，请检查录音列表。")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) DiscardCapture(ctx context.Context, tenant, owner, id, revision string) error {
	defer s.lockCaptures(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return err
	}
	parent, draft, final, key := s.captureDirectories(tenant, owner, id)
	base := filepath.Dir(final)
	if err := requireUncommittedCapture(final); err != nil {
		return err
	}
	discarded, err := hasAudioErasureMarker(base, key)
	if err != nil {
		return err
	}
	if !discarded {
		current, err := readCaptureDraftVersion(draft, id, emptyCaptureDraftVersion(base, key))
		if err != nil {
			return err
		}
		if current.Revision != revision {
			if current.Samples == 0 {
				return missingCaptureRecovery()
			}
			return changedCaptureRecovery()
		}
	}
	return s.discardAudioDraft(parent, draft, key)
}

func missingCaptureRecovery() error {
	return &recording.AudioFailure{Code: recording.CodeCaptureMissing, Message: "这条可找回的录音草稿已不存在。"}
}

func changedCaptureRecovery() error {
	return captureConflict("服务端草稿已变化，请核对最新录音后重新确认。")
}
