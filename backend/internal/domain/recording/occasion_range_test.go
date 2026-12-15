package recording

import (
	"reflect"
	"testing"
)

func TestResolveOccasionRange(t *testing.T) {
	ranges := []OccasionRange{{ID: "first", StartMS: 500, EndMS: 2000}, {ID: "second", StartMS: 2000, EndMS: 4500}}
	for _, tc := range []struct {
		name       string
		start, end int64
		id         string
		fits       bool
	}{
		{"default before first range", 0, 500, "", true},
		{"exact first range", 500, 2000, "first", true},
		{"exact second range", 2000, 4500, "second", true},
		{"default after last range", 4500, 5000, "", true},
		{"crossing adjacent ranges", 1900, 2100, "", false},
		{"crossing into default", 4000, 5000, "", false},
		{"covering a whole range", 0, 2400, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, fits := ResolveOccasionRange(ranges, tc.start, tc.end)
			if id != tc.id || fits != tc.fits {
				t.Fatalf("resolved to %q, %v, want %q, %v", id, fits, tc.id, tc.fits)
			}
		})
	}
}

func TestVoiceProbesWithinOccasionsKeepsValidAlternatives(t *testing.T) {
	ranges := []OccasionRange{{ID: "first", StartMS: 0, EndMS: 2300}, {ID: "second", StartMS: 2300, EndMS: 5000}}
	segments := []VoiceprintSegment{
		{ID: "left", Speaker: "A", StartMS: 0, EndMS: 2300},
		{ID: "right", Speaker: "A", StartMS: 2300, EndMS: 4700},
		{ID: "crosses", Speaker: "A", StartMS: 4800, EndMS: 8900},
		{ID: "default", Speaker: "A", StartMS: 9000, EndMS: 11700},
	}
	want := []VoiceProbe{
		{SegmentID: "crosses", StartMS: 5000, EndMS: 11700},
		{SegmentID: "right", StartMS: 2300, EndMS: 5000},
		{SegmentID: "left", StartMS: 0, EndMS: 2300},
	}
	if got := VoiceProbes(segments, "A", 12000, ranges, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("probes = %+v, want %+v", got, want)
	}
}

func TestVoiceprintConfirmationFiltersBeforeRankingAcrossDefaultParts(t *testing.T) {
	ranges := []OccasionRange{{ID: "middle", StartMS: 20000, EndMS: 25000}}
	segments := []VoiceprintSegment{
		{ID: "early-1", Speaker: "A", StartMS: 0, EndMS: 3800},
		{ID: "early-2", Speaker: "A", StartMS: 4500, EndMS: 8200},
		{ID: "early-3", Speaker: "A", StartMS: 9000, EndMS: 12600},
		{ID: "early-4", Speaker: "A", StartMS: 13400, EndMS: 16900},
		{ID: "explicit", Speaker: "A", StartMS: 21000, EndMS: 24700},
		{ID: "confirmed", Speaker: "A", StartMS: 25000, EndMS: 25900},
		{ID: "late", Speaker: "A", StartMS: 26600, EndMS: 29000},
	}
	job := VoiceprintJob{ConfirmationSegmentID: "confirmed", ConfirmationStartMS: 25000, ConfirmationEndMS: 25900}
	want := []VoiceProbe{{SegmentID: "late", StartMS: 26600, EndMS: 29000}}
	if got := job.OccasionProbes(segments, "A", 30000, ranges, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("confirmation was displaced by another part of the recording: %+v", got)
	}
	if got := job.OccasionProbes(segments[:len(segments)-1], "A", 30000, ranges, CaptureTimeline{}); len(got) != 0 {
		t.Fatalf("an insufficient confirmed part borrowed a sample from elsewhere: %+v", got)
	}
}

func TestVoiceprintConfirmationCrossingAnOccasionBoundaryAllowsBothTouchedParts(t *testing.T) {
	ranges := []OccasionRange{{ID: "interview", StartMS: 3000, EndMS: 6000}, {ID: "review", StartMS: 6000, EndMS: 10000}}
	job := VoiceprintJob{ConfirmationStartMS: 2900, ConfirmationEndMS: 3100}
	for _, test := range []struct {
		name       string
		start, end int64
		allowed    bool
	}{
		{"default before boundary", 100, 3000, true},
		{"explicit after boundary", 3000, 5900, true},
		{"probe straddles boundary", 2000, 4500, false},
		{"untouched explicit part", 6000, 9000, false},
		{"default after another occasion", 10000, 12500, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			probe := VoiceProbe{StartMS: test.start, EndMS: test.end}
			if got := job.AllowsProbeOccasion(probe, 13000, ranges); got != test.allowed {
				t.Fatalf("allowed = %t, want %t", got, test.allowed)
			}
		})
	}
}

func TestVoiceprintEnrollmentSamplesEachSideOfAnOccasionBoundary(t *testing.T) {
	ranges := []OccasionRange{{ID: "second", StartMS: 5000, EndMS: 12000}}
	confirmed := VoiceprintSegment{ID: "label", Speaker: "A", StartMS: 1000, EndMS: 10500}
	job := VoiceprintJob{ConfirmationSegmentID: confirmed.ID, ConfirmationStartMS: confirmed.StartMS, ConfirmationEndMS: confirmed.EndMS}
	want := []VoiceProbe{
		{SegmentID: "label", StartMS: 5000, EndMS: 10500},
		{SegmentID: "label", StartMS: 1000, EndMS: 5000},
	}
	if got := job.OccasionProbes([]VoiceprintSegment{confirmed}, "A", 12000, ranges, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("probes = %+v, want %+v", got, want)
	}
	if got := job.ConfirmedProbe([]VoiceprintSegment{confirmed}, "A", 12000, ranges, CaptureTimeline{}); got != want[0] {
		t.Fatalf("confirmed probe = %+v, want %+v", got, want[0])
	}
}

func TestVoiceprintOccasionClippingKeepsOtherSpeakersAndCaptureGapsAsBlockers(t *testing.T) {
	ranges := []OccasionRange{
		{ID: "middle", StartMS: 5000, EndMS: 9000},
		{ID: "later", StartMS: 11000, EndMS: 14000},
	}
	confirmed := VoiceprintSegment{ID: "label", Speaker: "A", StartMS: 1000, EndMS: 10500}
	segments := []VoiceprintSegment{
		confirmed,
		{ID: "unknown", StartMS: 2000, EndMS: 3500},
		{ID: "unrelated", Speaker: "A", StartMS: 11000, EndMS: 14000},
	}
	job := VoiceprintJob{ConfirmationSegmentID: confirmed.ID, ConfirmationStartMS: confirmed.StartMS, ConfirmationEndMS: confirmed.EndMS}
	want := []VoiceProbe{{SegmentID: "label", StartMS: 5000, EndMS: 9000}}
	if got := job.OccasionProbes(segments, "A", 14000, ranges, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("expected just the clean part of the labeled utterance: %+v", got)
	}
	timeline := CaptureTimeline{Gaps: []CaptureGap{{AfterSamples: 6000 * PCMSampleRate / 1000}}}
	if got := job.OccasionProbes(segments, "A", 14000, ranges, timeline); len(got) != 0 {
		t.Fatalf("an occasion boundary must not bypass capture-gap protection: %+v", got)
	}
}

func TestOccasionRangeAtUsesTheNextRangeAtASharedBoundary(t *testing.T) {
	ranges := []OccasionRange{{ID: "first", StartMS: 1000, EndMS: 3000}, {ID: "second", StartMS: 3000, EndMS: 5000}}
	for at, want := range map[int64]string{999: "", 1000: "first", 2999: "first", 3000: "second", 4999: "second", 5000: ""} {
		if got := OccasionRangeAt(ranges, at); got != want {
			t.Errorf("occasion at %d ms = %q, want %q", at, got, want)
		}
	}
}
