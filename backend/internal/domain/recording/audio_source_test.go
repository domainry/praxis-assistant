package recording

import "testing"

func TestUnifiedAudioSourceAndFrameSequenceN01(t *testing.T) {
	for _, kind := range []AudioSourceKind{AudioSourceMicrophone, AudioSourceFileUpload, AudioSourceClipDevice, AudioSourceReSpeaker} {
		src := AudioSource{Kind: kind, SampleRateHz: 16000, Channels: 1, BitsPerSample: 16}
		if err := src.Validate(); err != nil {
			t.Fatalf("expected %s to be valid, got %v", kind, err)
		}
	}
	bad := AudioSource{Kind: AudioSourceClipDevice, SampleRateHz: 48000, Channels: 2, BitsPerSample: 16}
	if err := bad.Validate(); err == nil {
		t.Fatalf("expected non-16kHz stereo source to be rejected")
	}

	frames := []AudioFrame{
		{Sequence: 0, StartMS: 0, DurationMS: 1000, PCM: make([]byte, 32000)},
		{Sequence: 1, StartMS: 1200, DurationMS: 1000, GapBeforeMS: 200, PCM: make([]byte, 32000), EndOfStream: true},
	}
	if err := ValidateFrameSequence(frames); err != nil {
		t.Fatalf("expected valid frame sequence, got %v", err)
	}
	overlap := []AudioFrame{
		{Sequence: 0, StartMS: 0, DurationMS: 1000, PCM: make([]byte, 32000)},
		{Sequence: 1, StartMS: 800, DurationMS: 1000, PCM: make([]byte, 32000)},
	}
	if err := ValidateFrameSequence(overlap); err == nil {
		t.Fatalf("expected overlapping frame timestamps to be rejected")
	}
}
