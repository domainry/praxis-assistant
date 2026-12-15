package recording

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestOnlyProcessLocalAudioMetadataCanCreateARecording(t *testing.T) {
	checksum := strings.Repeat("a", 64)
	input := PrepareRecording("测试录音", SourceFile, "", Audio{StorageKey: checksum, OriginalFormat: "wav/pcm_s16le", SourceSHA: checksum,
		SourceBytes: 32044, WAVSHA: checksum, WAVBytes: 32044, DurationMS: 1000}, 0)
	if err := input.Validate(); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var unverified NewRecording
	if err = json.Unmarshal(encoded, &unverified); err != nil {
		t.Fatal(err)
	}
	if err := unverified.Validate(); !errors.Is(err, ErrInvalidRecording) {
		t.Fatalf("serialized metadata re-created trusted audio: %v", err)
	}
}
