package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

var errInvalidAudioBytes = errors.New("saved audio failed integrity verification")

func openStoredAudioFile(path string) (*os.File, int64, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, errInvalidAudioBytes
	}
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errInvalidAudioBytes
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, errInvalidAudioBytes
	}
	return file, info.Size(), err
}

func checkStoredAudioFile(ctx context.Context, path string, size int64, expected string) error {
	file, actual, err := openStoredAudioFile(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if actual != size {
		return errInvalidAudioBytes
	}
	return checkAudioIntegrity(ctx, file, size, expected)
}

type audioIntegrityReader struct {
	ctx    context.Context
	source io.Reader
}

func (r audioIntegrityReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}

func checkAudioIntegrity(ctx context.Context, source io.Reader, size int64, expected string) error {
	sum := sha256.New()
	read, err := io.Copy(sum, io.LimitReader(audioIntegrityReader{ctx: ctx, source: source}, size+1))
	if err != nil {
		return err
	}
	if read != size || hex.EncodeToString(sum.Sum(nil)) != expected {
		return errInvalidAudioBytes
	}
	return nil
}
