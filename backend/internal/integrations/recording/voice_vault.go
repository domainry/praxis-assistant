package recording

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (s *Store) sealVoiceVector(tenant, enrollment string, vector []byte) (string, error) {
	box, err := s.voiceVectorCipher()
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(box.Seal(nil, nil, vector, voiceVectorScope(tenant, enrollment))), nil
}

func (s *Store) voiceVectorCipher() (cipher.AEAD, error) {
	s.voiceKeyOnce.Do(func() {
		key, err := loadVoiceKey(s.root)
		if err != nil {
			s.voiceKeyError = err
			return
		}
		defer clear(key)
		block, err := aes.NewCipher(key)
		if err != nil {
			s.voiceKeyError = err
			return
		}
		s.voiceCipher, s.voiceKeyError = cipher.NewGCMWithRandomNonce(block)
	})
	return s.voiceCipher, s.voiceKeyError
}

func voiceVectorScope(tenant, enrollment string) []byte {
	return []byte("recorder-voiceprint-v1\x00" + tenant + "\x00" + enrollment)
}

func loadVoiceKey(audioRoot string) ([]byte, error) {
	value := strings.TrimSpace(os.Getenv("RECORDER_VOICEPRINT_KEY"))
	file := strings.TrimSpace(os.Getenv("RECORDER_VOICEPRINT_KEY_FILE"))
	if value != "" && file != "" {
		return nil, errors.New("configure either RECORDER_VOICEPRINT_KEY or RECORDER_VOICEPRINT_KEY_FILE")
	}
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, errors.New("cannot read RECORDER_VOICEPRINT_KEY_FILE")
		}
		value = strings.TrimSpace(string(data))
		clear(data)
		if value == "" {
			return nil, errors.New("RECORDER_VOICEPRINT_KEY_FILE is empty")
		}
	}
	if value != "" {
		key, err := base64.StdEncoding.Strict().DecodeString(value)
		if err != nil || len(key) != 32 {
			clear(key)
			return nil, errors.New("voiceprint key must be a base64-encoded 32-byte key")
		}
		return key, nil
	}
	if os.Getenv("APP_ENV") != "development" {
		return nil, errors.New("RECORDER_VOICEPRINT_KEY or RECORDER_VOICEPRINT_KEY_FILE is required")
	}

	path := filepath.Join(filepath.Dir(audioRoot), ".voiceprint-key")
	key, err := readLocalVoiceKey(path)
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}

	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".voiceprint-key-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(key); err != nil {
		temp.Close()
		return nil, err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return nil, err
	}
	if err := temp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(temp.Name(), path); err != nil {
		clear(key)
		if errors.Is(err, os.ErrExist) {
			return readLocalVoiceKey(path)
		}
		return nil, err
	}
	return key, nil
}

func readLocalVoiceKey(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != 32 {
		return nil, fmt.Errorf("local voiceprint key must be a 32-byte regular file with mode 0600")
	}
	return os.ReadFile(path)
}
