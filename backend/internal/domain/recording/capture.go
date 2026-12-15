package recording

import (
	"slices"
	"sort"
)

const (
	PCMSampleRate       = 16_000
	PCMBytesPerSample   = 2
	CaptureChunkSamples = 30 * PCMSampleRate
	WAVHeaderBytes      = 44
	CodeCaptureSequence = "recorder.capture_sequence_conflict"
	CodeCaptureChecksum = "recorder.capture_checksum_invalid"
	CodeCaptureMissing  = "recorder.capture_draft_missing"
	CodeCaptureQuota    = "recorder.capture_draft_limit"
	MaxCaptureGaps      = 4096
)

type CaptureChunk struct {
	Sequence int64  `json:"sequence"`
	Offset   int64  `json:"offset"`
	Samples  int64  `json:"samples"`
	SHA256   string `json:"sha256"`
}

func (c CaptureChunk) Valid(maxSamples int64) bool {
	return c.aligned(maxSamples) && c.fits(maxSamples) && SHA256(c.SHA256)
}

func (c CaptureChunk) aligned(maxSamples int64) bool {
	return c.Sequence >= 0 && c.Sequence <= maxSamples/CaptureChunkSamples && c.Offset == c.Sequence*CaptureChunkSamples
}

func (c CaptureChunk) fits(maxSamples int64) bool {
	return c.Samples > 0 && c.Samples <= CaptureChunkSamples && c.Offset+c.Samples <= maxSamples
}

type CaptureGapKind string

const (
	CapturePaused      CaptureGapKind = "pause"
	CaptureInterrupted CaptureGapKind = "interruption"
)

type CaptureEndReason string

const (
	CaptureDeviceEnded  CaptureEndReason = "device_ended"
	CaptureFailed       CaptureEndReason = "capture_failed"
	CaptureStorageEnded CaptureEndReason = "storage_ended"
	CaptureLocalLimit   CaptureEndReason = "local_limit"
	CaptureDraftEnded   CaptureEndReason = "draft_ended"
	CaptureGapLimit     CaptureEndReason = "gap_limit"
)

type CaptureGap struct {
	AfterSamples int64          `json:"after_samples"`
	DurationMS   int64          `json:"duration_ms"`
	Kind         CaptureGapKind `json:"kind"`
}

type CaptureTimeline struct {
	Gaps      []CaptureGap     `json:"gaps"`
	EndReason CaptureEndReason `json:"end_reason,omitempty"`
}

func (t CaptureTimeline) gapAfter(startMS int64) int {
	start := startMS * (PCMSampleRate / 1000)
	return sort.Search(len(t.Gaps), func(i int) bool { return t.Gaps[i].AfterSamples > start })
}

// CrossesGap uses the same rounded boundary as the transcript window. A
// fragment ending exactly at that boundary belongs to the earlier span.
func (t CaptureTimeline) CrossesGap(startMS, endMS int64) bool {
	gap := t.gapAfter(startMS)
	const samplesPerMS = PCMSampleRate / 1000
	return gap < len(t.Gaps) && (endMS-1)*samplesPerMS >= t.Gaps[gap].AfterSamples
}

func (t CaptureTimeline) ContinuousSampleBounds(startMS, samples int64) (int64, int64) {
	gap := t.gapAfter(startMS)
	left, right := int64(0), samples
	if gap > 0 {
		left = t.Gaps[gap-1].AfterSamples
	}
	if gap < len(t.Gaps) {
		right = t.Gaps[gap].AfterSamples
	}
	return left, right
}

func (g CaptureGap) follows(previous, samples int64) bool {
	return g.AfterSamples >= previous && g.AfterSamples <= samples
}

func (g CaptureGap) validDuration() bool {
	return g.DurationMS >= 1 && g.DurationMS <= 365*24*60*60*1000
}

func (k CaptureGapKind) valid() bool {
	return k == CapturePaused || k == CaptureInterrupted
}

func (t CaptureTimeline) Valid(samples int64) bool {
	switch t.EndReason {
	case "", CaptureDeviceEnded, CaptureFailed, CaptureStorageEnded, CaptureLocalLimit, CaptureDraftEnded, CaptureGapLimit:
	default:
		return false
	}
	if len(t.Gaps) > MaxCaptureGaps {
		return false
	}
	var previous int64
	for _, gap := range t.Gaps {
		if !gap.follows(previous, samples) || !gap.validDuration() || !gap.Kind.valid() {
			return false
		}
		previous = gap.AfterSamples
	}
	return true
}

type CompleteCapture struct {
	Title      string          `json:"title"`
	OccasionID string          `json:"occasion_id,omitempty"`
	RecordedAt int64           `json:"recorded_at,omitempty"`
	Blocks     int64           `json:"blocks"`
	Samples    int64           `json:"samples"`
	Timeline   CaptureTimeline `json:"timeline"`
}

func (c CompleteCapture) Valid(maxSamples int64) bool {
	return c.hasCompleteBlocks(maxSamples) && c.hasValidMetadata() && c.Timeline.Valid(c.Samples)
}

func (c CompleteCapture) hasCompleteBlocks(maxSamples int64) bool {
	return c.Samples > 0 && c.Samples <= maxSamples &&
		c.Blocks == (c.Samples+CaptureChunkSamples-1)/CaptureChunkSamples
}

func (c CompleteCapture) hasValidMetadata() bool {
	return ValidateIdentity(c.Title, SourceMicrophone) && recordingInstant(c.RecordedAt).valid() && referenceID(c.OccasionID).optional()
}

func (c CompleteCapture) SameSubmission(other CompleteCapture) bool {
	return c.sameMetadata(other) && c.Blocks == other.Blocks && c.Samples == other.Samples && c.Timeline.equal(other.Timeline)
}

func (c CompleteCapture) sameMetadata(other CompleteCapture) bool {
	return c.Title == other.Title && c.OccasionID == other.OccasionID && c.RecordedAt == other.RecordedAt
}

func (t CaptureTimeline) equal(other CaptureTimeline) bool {
	return t.EndReason == other.EndReason && slices.Equal(t.Gaps, other.Gaps)
}

// CaptureRecovery is the recording metadata and length from the last durable PCM receipt.
type CaptureRecovery struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	RecordedAt int64  `json:"recorded_at"`
	Samples    int64  `json:"samples"`
	Revision   string `json:"revision"`
	Prepared   bool   `json:"prepared,omitempty"`
	StorageKey string `json:"-"`
}

type CaptureRecoveryList struct {
	Items       []CaptureRecovery `json:"items"`
	Unavailable int               `json:"unavailable"`
}

type CaptureDraftVersion struct {
	Samples     int64  `json:"samples"`
	Revision    string `json:"revision"`
	Prepared    bool   `json:"prepared,omitempty"`
	Saved       bool   `json:"saved,omitempty"`
	RecordingID string `json:"recording_id,omitempty"`
	StorageKey  string `json:"-"`
}
