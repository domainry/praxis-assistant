package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const erasedAudioDirectory = ".deleted"

func (s *Store) DeleteStoredAudio(ctx context.Context, tenant, owner, key string) error {
	if tenant == "" || owner == "" || !recording.SHA256(key) {
		return os.ErrInvalid
	}
	defer s.lockCaptures(tenant, owner)()
	defer s.lockFileUploads(tenant, owner)()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	base := s.ownerDirectory(tenant, owner)
	ownerDirectory := filepath.Base(base)
	if err := root.MkdirAll(ownerDirectory, 0700); err != nil {
		return err
	}
	owned, err := root.OpenRoot(ownerDirectory)
	if err != nil {
		return err
	}
	defer owned.Close()

	if err := markAudioErased(owned, base, key); err != nil {
		return err
	}
	for _, entry := range []string{key, filepath.Join(".captures", key), filepath.Join(".file-uploads", key)} {
		if err := owned.RemoveAll(entry); err != nil {
			return err
		}
		if err := syncCaptureDirectory(filepath.Join(base, filepath.Dir(entry))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Keep a durable fence for retried capture and upload IDs. It contains no audio.
func markAudioErased(owned *os.Root, base, key string) error {
	if err := owned.MkdirAll(filepath.Join(erasedAudioDirectory, key), 0700); err != nil {
		return err
	}
	if err := syncCaptureDirectory(filepath.Join(base, erasedAudioDirectory)); err != nil {
		return err
	}
	return syncCaptureDirectory(base)
}

// The caller holds the relevant owner lock and has checked that no audio asset was prepared.
func (s *Store) discardAudioDraft(parent, draft, key string) error {
	base := filepath.Dir(parent)
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	owned, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer owned.Close()
	if err := markAudioErased(owned, base, key); err != nil {
		return err
	}
	if err := syncCaptureDirectory(s.root); err != nil {
		return err
	}
	return removeAudioDraft(parent, draft)
}

func removeAudioDraft(parent, draft string) error {
	if err := os.RemoveAll(draft); err != nil {
		return err
	}
	if err := syncCaptureDirectory(parent); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func hasAudioErasureMarker(base, key string) (bool, error) {
	_, err := os.Lstat(filepath.Join(base, erasedAudioDirectory, key))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func erasedAudio(base, key string) error {
	deleted, err := hasAudioErasureMarker(base, key)
	if err != nil {
		return err
	}
	if deleted {
		return &recording.AudioFailure{Code: recording.CodeRecordingDeleting, Message: "该录音已删除，请重新开始录制或上传。"}
	}
	return nil
}

// CheckClipUpload rejects an archive whose prepared audio was erased between
// upload validation and the save action's lookup of the existing recording.
func (s *Store) CheckClipUpload(tenant, owner, key string) error {
	return erasedAudio(s.ownerDirectory(tenant, owner), key)
}

func (s *Store) readableAudioDirectory(tenant, owner, key string) (string, error) {
	if !recording.SHA256(key) {
		return "", os.ErrNotExist
	}
	base := s.ownerDirectory(tenant, owner)
	deleted, err := hasAudioErasureMarker(base, key)
	if err != nil {
		return "", err
	}
	if deleted {
		return "", os.ErrNotExist
	}
	return filepath.Join(base, key), nil
}
