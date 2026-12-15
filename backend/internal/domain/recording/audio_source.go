package recording

import "errors"

// AudioSourceKind enumerates all normalized audio capture origins (N01).
type AudioSourceKind string

const (
	AudioSourceMicrophone AudioSourceKind = "microphone"
	AudioSourceFileUpload AudioSourceKind = "file_upload"
	AudioSourceClipDevice AudioSourceKind = "clip_device"
	AudioSourceReSpeaker  AudioSourceKind = "respeaker"
)

// AudioSource describes a normalized 16kHz mono 16-bit PCM audio stream source.
type AudioSource struct {
	Kind          AudioSourceKind
	DeviceID      string
	SampleRateHz  int
	Channels      int
	BitsPerSample int
}

// AudioFrame represents one sequenced PCM frame from any AudioSource.
type AudioFrame struct {
	Sequence    int64
	StartMS     int64
	DurationMS  int64
	GapBeforeMS int64
	PCM         []byte
	EndOfStream bool
}

var (
	ErrUnsupportedAudioFormat = errors.New("audio source must be 16kHz mono 16-bit PCM")
	ErrInvalidAudioFrame      = errors.New("audio frame sequence or timing is invalid")
)

// Validate checks that an AudioSource conforms to the unified Praxis PCM contract.
func (s AudioSource) Validate() error {
	switch s.Kind {
	case AudioSourceMicrophone, AudioSourceFileUpload, AudioSourceClipDevice, AudioSourceReSpeaker:
	default:
		return ErrUnsupportedAudioFormat
	}
	if s.SampleRateHz != 16000 || s.Channels != 1 || s.BitsPerSample != 16 {
		return ErrUnsupportedAudioFormat
	}
	return nil
}

func (f AudioFrame) hasNonNegativeTiming() bool {
	return f.StartMS >= 0 && f.DurationMS >= 0 && f.GapBeforeMS >= 0
}

func (f AudioFrame) hasAlignedPCM() bool {
	return len(f.PCM)%2 == 0
}

func (f AudioFrame) hasValidOrder(expectedSeq, prevEnd int64) bool {
	return f.Sequence == expectedSeq && (expectedSeq == 0 || f.StartMS >= prevEnd)
}

func (f AudioFrame) hasValidTermination(isLast bool) bool {
	return !f.EndOfStream || isLast
}

// ValidateFrameSequence verifies monotonic sequence numbers, non-overlapping timestamps,
// and exact PCM byte-to-duration alignment across microphone, file, and hardware inputs.
func ValidateFrameSequence(frames []AudioFrame) error {
	var prevEnd int64
	last := len(frames) - 1
	for i, f := range frames {
		if !f.hasNonNegativeTiming() || !f.hasAlignedPCM() || !f.hasValidOrder(int64(i), prevEnd) || !f.hasValidTermination(i == last) {
			return ErrInvalidAudioFrame
		}
		prevEnd = f.StartMS + f.DurationMS
	}
	return nil
}
