package recording

import (
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestOverlapReviewStaysWithinOneCaptureSpan(t *testing.T) {
	const frame = recording.PCMSampleRate / 1000
	timeline := recording.CaptureTimeline{Gaps: []recording.CaptureGap{{
		AfterSamples: 14_000*frame + 8, DurationMS: 3000, Kind: recording.CaptureInterrupted,
	}}}
	for _, trial := range []struct{ at, start, end int64 }{
		{0, 0, 12_000},
		{13_000, 2000, 14_000},
		{14_001, 14_001, 26_001},
		{27_000, 21_000, 33_000},
		{40_000, 28_000, 40_000},
	} {
		start, end := overlapReviewBounds(trial.at, 40_000*frame, timeline)
		if start != trial.start*frame || end != trial.end*frame {
			t.Errorf("position %d: got samples %d–%d, want %d–%d", trial.at, start, end, trial.start*frame, trial.end*frame)
		}
	}
}
