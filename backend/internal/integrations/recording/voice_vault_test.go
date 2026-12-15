package recording

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVoiceVectorIsSealedForItsTenantAndEnrollment(t *testing.T) {
	t.Setenv("RECORDER_VOICEPRINT_KEY_FILE", "")
	t.Setenv("RECORDER_VOICEPRINT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	store := &Store{}
	plain := bytes.Repeat([]byte{0, 0, 128, 63}, 192)
	first, err := store.sealVoiceVector("tenant", "enrollment", plain)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.sealVoiceVector("tenant", "enrollment", plain)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || first == base64.StdEncoding.EncodeToString(plain) {
		t.Fatal("stored voiceprint is not uniquely sealed")
	}
	data, err := base64.StdEncoding.DecodeString(first)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := store.voiceCipher.Open(nil, nil, data, []byte("recorder-voiceprint-v1\x00tenant\x00enrollment"))
	if err != nil || !bytes.Equal(decoded, plain) {
		t.Fatal("same enrollment could not open the embedding")
	}
	if _, err := store.voiceCipher.Open(nil, nil, data, []byte("recorder-voiceprint-v1\x00another-tenant\x00enrollment")); err == nil {
		t.Fatal("another tenant could open the embedding")
	}
}

func TestProductionVoiceKeyValidatedBeforeUse(t *testing.T) {
	valid := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	for _, check := range []struct {
		name, value, content, reason string
		setPath, write               bool
	}{
		{name: "missing", reason: "is required"},
		{name: "unreadable file", setPath: true, reason: "cannot read"},
		{name: "empty file", setPath: true, write: true, content: "\n", reason: "is empty"},
		{name: "bad key", value: "invalid-private-value", reason: "32-byte key"},
		{name: "conflicting inputs", value: valid, setPath: true, reason: "configure either"},
		{name: "environment key", value: valid},
		{name: "mounted key", setPath: true, write: true, content: valid + "\n"},
	} {
		t.Run(check.name, func(t *testing.T) {
			directory := t.TempDir()
			path := ""
			if check.setPath {
				path = filepath.Join(directory, "private-voiceprint-key")
			}
			if check.write {
				if err := os.WriteFile(path, []byte(check.content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("APP_ENV", "production")
			t.Setenv("RECORDER_AUDIO_DIR", filepath.Join(directory, "audio"))
			t.Setenv("RECORDER_VOICEPRINT_KEY", check.value)
			t.Setenv("RECORDER_VOICEPRINT_KEY_FILE", path)
			store, err := FromEnvironment()
			if check.reason != "" {
				if err == nil || !strings.Contains(err.Error(), check.reason) {
					t.Fatal("production accepted invalid voiceprint key configuration")
				}
				if strings.Contains(err.Error(), "invalid-private-value") || strings.Contains(err.Error(), "private-voiceprint-key") {
					t.Fatal("voiceprint configuration error exposed private material")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if check.write {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("RECORDER_VOICEPRINT_KEY", "")
			if _, err := store.sealVoiceVector("tenant", "enrollment", []byte{1, 2, 3}); err != nil {
				t.Fatalf("the configured key was not initialized at startup: %v", err)
			}
		})
	}
}

func TestDevelopmentVoiceKeyIsCreatedOnFirstEnrollment(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("APP_ENV", "development")
	t.Setenv("RECORDER_AUDIO_DIR", filepath.Join(directory, "audio"))
	t.Setenv("RECORDER_VOICEPRINT_KEY", "")
	t.Setenv("RECORDER_VOICEPRINT_KEY_FILE", "")
	store, err := FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(directory, ".voiceprint-key")
	if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected development key state before enrollment: %v", err)
	}
	if _, err := store.sealVoiceVector("tenant", "enrollment", []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := readLocalVoiceKey(key); err != nil {
		t.Fatal(err)
	}
}
