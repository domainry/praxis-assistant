package recording

import (
	"math"
	"reflect"
	"testing"
)

func TestVoiceProbesGroupNearbySentencesAndRejectKnownOverlap(t *testing.T) {
	got := VoiceProbes([]VoiceprintSegment{
		{ID: "overlap", Speaker: "0", StartMS: 0, EndMS: 3100},
		{ID: "unlabeled", StartMS: 2900, EndMS: 3200},
		{ID: "clean-start", Speaker: "0", StartMS: 4000, EndMS: 5300},
		{ID: "clean-end", Speaker: "0", StartMS: 5490, EndMS: 7000},
		{ID: "different", Speaker: "1", StartMS: 8000, EndMS: 11000},
		{ID: "short", Speaker: "0", StartMS: 13000, EndMS: 15000},
		{ID: "longest", Speaker: "0", StartMS: 16000, EndMS: 31000},
	}, "0", 31000, nil, CaptureTimeline{})
	want := []VoiceProbe{
		{SegmentID: "longest", StartMS: 16000, EndMS: 28000},
		{SegmentID: "clean-start", StartMS: 4000, EndMS: 7000},
		{SegmentID: "longest", StartMS: 28000, EndMS: 31000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("probes = %+v, want %+v", got, want)
	}
}

func TestVoiceProbesRetainOnlyOnePausedTailOfAnUninterruptedSingleSpeakerGroup(t *testing.T) {
	segments := []VoiceprintSegment{
		{ID: "first", Speaker: "0", StartMS: 990, EndMS: 4330},
		{ID: "second", Speaker: "0", StartMS: 4330, EndMS: 7210},
		{ID: "third", Speaker: "0", StartMS: 7210, EndMS: 9570},
		{ID: "fourth", Speaker: "0", StartMS: 9710, EndMS: 11790},
		{ID: "last", Speaker: "0", StartMS: 11790, EndMS: 12470},
	}
	job := VoiceprintJob{ConfirmationSegmentID: "first", ConfirmationStartMS: 990, ConfirmationEndMS: 4330}
	main := VoiceProbe{SegmentID: "first", StartMS: 990, EndMS: 12470}
	tail := VoiceProbe{SegmentID: "fourth", StartMS: 9710, EndMS: 12470}
	check := func(want ...VoiceProbe) {
		t.Helper()
		match := VoiceProbes(segments, "0", 15000, nil, CaptureTimeline{})
		enrollment := job.OccasionProbes(segments, "0", 15000, nil, CaptureTimeline{})
		if !reflect.DeepEqual(match, want) || !reflect.DeepEqual(enrollment, want) {
			t.Fatalf("got match %+v and enrollment %+v, want %+v", match, enrollment, want)
		}
	}
	check(main, tail)
	segments[2].StartMS += 100
	check(main, tail)
	segments[2].StartMS -= 100
	segments[3].StartMS = 9570
	check(main)
	segments[3].StartMS = 9710
	segments = append(segments, VoiceprintSegment{ID: "unknown", StartMS: 13000, EndMS: 14000})
	check(main)
	segments[len(segments)-1].Speaker = "1"
	check(main)
}

func TestVoiceProbesReachTheEndOfLongSpeechWithinTheProbeLimit(t *testing.T) {
	segments := []VoiceprintSegment{
		{ID: "first", Speaker: "0", StartMS: 0, EndMS: 15000},
		{ID: "middle", Speaker: "0", StartMS: 15000, EndMS: 48000},
		{ID: "tail", Speaker: "0", StartMS: 48000, EndMS: 61000},
		{ID: "separate", Speaker: "0", StartMS: 63000, EndMS: 66500},
	}
	want := []VoiceProbe{
		{SegmentID: "first", StartMS: 0, EndMS: 12000},
		{SegmentID: "separate", StartMS: 63000, EndMS: 66500},
		{SegmentID: "tail", StartMS: 49000, EndMS: 61000},
		{SegmentID: "first", StartMS: 12000, EndMS: 24000},
	}
	if got := VoiceProbes(segments, "0", 66500, nil, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("bounded probes should keep a separate utterance and reach the tail: got %+v, want %+v", got, want)
	}
}

func TestVoiceProbeFallbackOnlyUsesOtherEligibleUtterances(t *testing.T) {
	// The first four utterances may all contain cross-talk. Windows from
	// the long first utterance must not fill the reserve batch.
	segments := []VoiceprintSegment{{ID: "first", Speaker: "a", StartMS: 0, EndMS: 48000}}
	for i, id := range []string{"b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		start := int64(50000 + i*6000)
		segments = append(segments, VoiceprintSegment{ID: id, Speaker: "a", StartMS: start, EndMS: start + 5000})
	}
	job := VoiceprintJob{ConfirmationSegmentID: "first", ConfirmationStartMS: 0, ConfirmationEndMS: 48000}
	assertSegments := func(probes []VoiceProbe, expected ...string) {
		t.Helper()
		var ids []string
		for _, probe := range probes {
			ids = append(ids, probe.SegmentID)
		}
		if !reflect.DeepEqual(ids, expected) {
			t.Fatalf("got %v, want %v", ids, expected)
		}
	}
	assertSegments(VoiceProbes(segments, "a", 104000, nil, CaptureTimeline{}),
		"first", "b", "c", "d", "e", "f", "g", "h")
	ranges := []OccasionRange{{ID: "later", StartMS: 80000, EndMS: 104000}}
	timeline := CaptureTimeline{Gaps: []CaptureGap{{AfterSamples: 69000 * 16, Kind: CapturePaused, DurationMS: 1000}}}
	assertSegments(job.OccasionProbes(segments, "a", 104000, ranges, timeline), "first", "b", "c", "d", "f")
	assertSegments(job.OccasionProbes(segments[:4], "a", 104000, nil, CaptureTimeline{}), "first", "b", "c", "d")
}

func TestVoiceProbesDoNotReuseTheFirstWindowToPadAShortRemainder(t *testing.T) {
	segments := []VoiceprintSegment{
		{ID: "long", Speaker: "0", StartMS: 8110, EndMS: 20165},
	}
	want := []VoiceProbe{{SegmentID: "long", StartMS: 8110, EndMS: 20110}}
	if got := VoiceProbes(segments, "0", 24000, nil, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("55 ms of fresh audio should yield no additional candidate: got %+v, want %+v", got, want)
	}
}

func TestVoiceProbesDoNotExtendShortUtteranceAfterAnotherSpeaker(t *testing.T) {
	// REAL-T EVAL2 506a0efde6b4c52b. Both quality models missed 200 ms of
	// annotated overlap when the short utterance was extended by 60 ms.
	confirmed := VoiceprintSegment{ID: "confirmed", Speaker: "1", StartMS: 19550, EndMS: 21690}
	segments := []VoiceprintSegment{
		{ID: "prior", Speaker: "4", StartMS: 15690, EndMS: 19310}, confirmed,
	}
	const durationMS = 22130
	job := VoiceprintJob{ConfirmationSegmentID: confirmed.ID, ConfirmationStartMS: confirmed.StartMS, ConfirmationEndMS: confirmed.EndMS}
	if probes := VoiceProbes(segments, confirmed.Speaker, durationMS, nil, CaptureTimeline{}); len(probes) != 0 {
		t.Fatalf("voice match extended the confirmed span: %+v", probes)
	}
	if probes := job.OccasionProbes(segments, confirmed.Speaker, durationMS, nil, CaptureTimeline{}); len(probes) != 0 {
		t.Fatalf("voiceprint enrollment extended the confirmed span: %+v", probes)
	}
}

func TestVoiceProbesSkipOnlyWindowsWithKnownOverlap(t *testing.T) {
	segments := []VoiceprintSegment{
		{ID: "long", Speaker: "0", StartMS: 0, EndMS: 36000},
		{ID: "other", Speaker: "1", StartMS: 13000, EndMS: 17000},
		{ID: "unlabeled", StartMS: 16000, EndMS: 18000},
	}
	want := []VoiceProbe{
		{SegmentID: "long", StartMS: 0, EndMS: 12000},
		{SegmentID: "long", StartMS: 24000, EndMS: 36000},
	}
	if got := VoiceProbes(segments, "0", 36000, nil, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("each candidate should be checked against the overlapping spans: got %+v, want %+v", got, want)
	}
}

func TestOccasionProbesRecoverContiguousSpeechOutsideKnownOverlap(t *testing.T) {
	confirmed := VoiceprintSegment{ID: "confirmed", Speaker: "0", StartMS: 0, EndMS: 7000}
	segments := []VoiceprintSegment{confirmed, {ID: "other", Speaker: "1", StartMS: 2250, EndMS: 4350}}
	job := VoiceprintJob{ConfirmationSegmentID: confirmed.ID, ConfirmationEndMS: confirmed.EndMS}
	want := []VoiceProbe{{SegmentID: confirmed.ID, StartMS: 4450, EndMS: 7000}}
	if got := job.OccasionProbes(segments, "0", 12000, nil, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("probes = %+v, want %+v", got, want)
	}
	if got := job.ConfirmedProbe(segments, "0", 12000, nil, CaptureTimeline{}); got != (VoiceProbe{}) {
		t.Fatalf("the confirmed utterance still contains competing speech: %+v", got)
	}
	timeline := CaptureTimeline{Gaps: []CaptureGap{{AfterSamples: 80000}}}
	if got := job.OccasionProbes(segments, "0", 12000, nil, timeline); len(got) != 0 {
		t.Fatalf("the fallback must respect capture gaps: %+v", got)
	}
	segments = append(segments, VoiceprintSegment{ID: "clean", Speaker: "0", StartMS: 9000, EndMS: 12000})
	want = []VoiceProbe{{SegmentID: "clean", StartMS: 9000, EndMS: 12000}}
	if got := job.OccasionProbes(segments, "0", 12000, nil, CaptureTimeline{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("an ordinary candidate takes priority: got %+v, want %+v", got, want)
	}
}

func TestVoiceProbesKeepCandidatesOnEachSideOfCaptureGap(t *testing.T) {
	timeline := CaptureTimeline{Gaps: []CaptureGap{{AfterSamples: 80001}}}
	segments := []VoiceprintSegment{
		{ID: "left", Speaker: "0", StartMS: 2000, EndMS: 5001},
		{ID: "right", Speaker: "0", StartMS: 5001, EndMS: 8001},
		{ID: "alternative", Speaker: "0", StartMS: 8500, EndMS: 10800},
	}
	want := []VoiceProbe{
		{SegmentID: "left", StartMS: 2000, EndMS: 5001},
		{SegmentID: "right", StartMS: 5001, EndMS: 8001},
		{SegmentID: "alternative", StartMS: 8500, EndMS: 10800},
	}
	if got := VoiceProbes(segments, "0", 12000, nil, timeline); !reflect.DeepEqual(got, want) {
		t.Fatalf("adjacent candidates must stay independent: got %+v, want %+v", got, want)
	}
	merged := []VoiceprintSegment{{ID: "merged", Speaker: "0", StartMS: 2000, EndMS: 8001}, segments[2]}
	job := VoiceprintJob{ConfirmationStartMS: 2000, ConfirmationEndMS: 8001}
	if got := job.OccasionProbes(merged, "0", 12000, nil, timeline); !reflect.DeepEqual(got, want[2:]) {
		t.Fatalf("cross-gap edit must leave the valid alternative: got %+v", got)
	}
}

func TestVoiceprintConfirmationMatchesTheExactLabeledSpan(t *testing.T) {
	job := VoiceprintJob{ConfirmationSegmentID: "source-segment", ConfirmationStartMS: 0, ConfirmationEndMS: 2600}
	segment := VoiceprintSegment{ID: "source-segment", Speaker: "0", StartMS: 0, EndMS: 2600}
	if !job.Confirms(segment, "0") || job.Confirms(segment, "1") {
		t.Fatal("confirmation should match only the original speaker")
	}
	segment.EndMS = 2000
	if job.Confirms(segment, "0") {
		t.Fatal("changed span matched the confirmation")
	}
	segment.EndMS, segment.ID = 2600, "replacement-segment"
	if job.Confirms(segment, "0") {
		t.Fatal("different segment matched the confirmation")
	}
}

func TestConfirmedProbeKeepsOnlyTheLabeledUtterance(t *testing.T) {
	confirmed := VoiceprintSegment{ID: "confirmed", Speaker: "0", StartMS: 3100, EndMS: 5900}
	prior := VoiceprintSegment{ID: "prior", Speaker: "0", StartMS: 1000, EndMS: 3000}
	next := VoiceprintSegment{ID: "next", Speaker: "0", StartMS: 6000, EndMS: 9000}
	overlap := VoiceprintSegment{ID: "unknown", StartMS: 4800, EndMS: 6700}
	job := VoiceprintJob{ConfirmationSegmentID: confirmed.ID, ConfirmationStartMS: confirmed.StartMS, ConfirmationEndMS: confirmed.EndMS}
	want := VoiceProbe{SegmentID: confirmed.ID, StartMS: confirmed.StartMS, EndMS: confirmed.EndMS}
	if got := job.ConfirmedProbe([]VoiceprintSegment{prior, confirmed, next}, "0", 10000, nil, CaptureTimeline{}); got != want {
		t.Fatalf("confirmed probe = %+v, want %+v", got, want)
	}
	if got := job.ConfirmedProbe([]VoiceprintSegment{prior, confirmed, overlap, next}, "0", 10000, nil, CaptureTimeline{}); got != (VoiceProbe{}) {
		t.Fatalf("a known competing span should block refinement: %+v", got)
	}
	timeline := CaptureTimeline{Gaps: []CaptureGap{{AfterSamples: 80000}}}
	if got := job.ConfirmedProbe([]VoiceprintSegment{prior, confirmed, next}, "0", 10000, nil, timeline); got != (VoiceProbe{}) {
		t.Fatalf("confirmation crossing a capture gap should not qualify: %+v", got)
	}
}

func TestOnsetProbeNeedsConfirmedSourceAndAnotherSpeakerInTheSameContinuousOccasion(t *testing.T) {
	source := VoiceprintSegment{ID: "marked", Speaker: "a", StartMS: 2000, EndMS: 3900}
	next := VoiceprintSegment{ID: "next", Speaker: "a", StartMS: 3900, EndMS: 5000}
	other := VoiceprintSegment{ID: "reply", Speaker: "b", StartMS: 6100, EndMS: 8400}
	segments := []VoiceprintSegment{source, next, other}
	job := VoiceprintJob{ConfirmationSegmentID: source.ID, ConfirmationStartMS: source.StartMS, ConfirmationEndMS: source.EndMS}
	gap := func(ms int64) CaptureTimeline {
		return CaptureTimeline{Gaps: []CaptureGap{{AfterSamples: ms * PCMSampleRate / 1000}}}
	}
	want := VoiceProbe{SegmentID: source.ID, StartMS: 2300, EndMS: 5000}
	for _, tc := range []struct {
		name     string
		segments []VoiceprintSegment
		ranges   []OccasionRange
		timeline CaptureTimeline
		want     VoiceProbe
	}{
		{"merged confirmed start", segments, nil, CaptureTimeline{}, want},
		{"only one speaker", segments[:2], nil, CaptureTimeline{}, VoiceProbe{}},
		{"other occasion", segments, []OccasionRange{{ID: "second", StartMS: 5500, EndMS: 8500}}, CaptureTimeline{}, VoiceProbe{}},
		{"lead crosses occasion", segments, []OccasionRange{{ID: "meeting", StartMS: 1900, EndMS: 8500}}, CaptureTimeline{}, VoiceProbe{}},
		{"lead crosses pause", segments, nil, gap(1800), VoiceProbe{}},
		{"reply after interruption", segments, nil, gap(5900), VoiceProbe{}},
		{"stale confirmation", []VoiceprintSegment{{ID: source.ID, Speaker: "a", StartMS: 2000, EndMS: 3800}, next, other}, nil, CaptureTimeline{}, VoiceProbe{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probes := job.OccasionProbes(tc.segments, "a", 9000, tc.ranges, tc.timeline)
			if got := job.OnsetProbe(tc.segments, "a", 9000, tc.ranges, tc.timeline, probes); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	parent := VoiceProbe{SegmentID: source.ID, StartMS: 2000, EndMS: 5000}
	for _, invalid := range []VoiceProbe{
		{SegmentID: next.ID, StartMS: 2300, EndMS: 5000},
		{SegmentID: source.ID, StartMS: 2301, EndMS: 5000},
		{SegmentID: source.ID, StartMS: 2300, EndMS: 4999},
	} {
		if parent.CanTrimOnset(invalid) {
			t.Fatalf("accepted invalid onset %+v", invalid)
		}
	}
	parent.EndMS, want.EndMS = 4999, 4999
	if parent.CanTrimOnset(want) {
		t.Fatal("trimmed more than a tenth of the sample")
	}
}

func TestTrimVoiceProbesUsesTheSourceOfTheRetainedSoloSpeech(t *testing.T) {
	transcript := []VoiceprintSegment{
		{ID: "first", Speaker: "a", StartMS: 0, EndMS: 1800},
		{ID: "retained", Speaker: "a", StartMS: 1800, EndMS: 6500},
		{ID: "other", Speaker: "b", StartMS: 7000, EndMS: 9400},
		{ID: "anchor", Speaker: "a", StartMS: 9800, EndMS: 12300},
	}
	activity := []VoiceprintSegment{
		{Speaker: "x", StartMS: 0, EndMS: 6500},
		{Speaker: "y", StartMS: 0, EndMS: 2600},
		{Speaker: "y", StartMS: 7000, EndMS: 9400},
		{Speaker: "x", StartMS: 9800, EndMS: 12300},
	}
	got := TrimVoiceProbes(transcript, activity, "a", []VoiceProbe{{SegmentID: "first", StartMS: 0, EndMS: 6500}}, 12500)
	want := []VoiceProbe{{SegmentID: "retained", StartMS: 2700, EndMS: 6400}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("probes = %+v, want %+v", got, want)
	}
}

func TestTrimVoiceProbesRequiresAnIndependentAnchorToTheSameTrack(t *testing.T) {
	probe := VoiceProbe{SegmentID: "source", StartMS: 0, EndMS: 6000}
	for _, test := range []struct {
		name   string
		anchor VoiceprintSegment
	}{
		{name: "only the candidate supports the track"},
		{name: "a different track fits outside the candidate", anchor: VoiceprintSegment{Speaker: "other", StartMS: 7000, EndMS: 9100}},
	} {
		t.Run(test.name, func(t *testing.T) {
			transcript := []VoiceprintSegment{
				{ID: "source", Speaker: "a", StartMS: 0, EndMS: 6000},
				{ID: "independent", Speaker: "a", StartMS: 7000, EndMS: 9100},
			}
			activity := []VoiceprintSegment{
				{Speaker: "candidate", StartMS: 0, EndMS: 6000},
				{Speaker: "overlap", StartMS: 0, EndMS: 1100},
				test.anchor,
			}
			if got := TrimVoiceProbes(transcript, activity, "a", []VoiceProbe{probe}, 9500); len(got) != 0 {
				t.Fatalf("probe without an independent anchor to its track yielded candidates: %+v", got)
			}
		})
	}
}

func TestTrimVoiceProbesRejectsAmbiguousOrSharedTrack(t *testing.T) {
	t.Run("two tracks fit one transcript speaker", func(t *testing.T) {
		transcript := []VoiceprintSegment{{ID: "source", Speaker: "a", StartMS: 0, EndMS: 6000}}
		activity := []VoiceprintSegment{{Speaker: "x", StartMS: 0, EndMS: 3000}, {Speaker: "y", StartMS: 3000, EndMS: 6000}}
		if got := TrimVoiceProbes(transcript, activity, "a", []VoiceProbe{{SegmentID: "source", StartMS: 0, EndMS: 6000}}, 6000); len(got) != 0 {
			t.Fatalf("ambiguous speaker yielded candidates: %+v", got)
		}
	})
	t.Run("one track fits two transcript speakers", func(t *testing.T) {
		transcript := []VoiceprintSegment{
			{ID: "source", Speaker: "a", StartMS: 0, EndMS: 2400},
			{ID: "other", Speaker: "b", StartMS: 2500, EndMS: 6000},
		}
		activity := []VoiceprintSegment{{Speaker: "x", StartMS: 0, EndMS: 6000}}
		if got := TrimVoiceProbes(transcript, activity, "a", []VoiceProbe{{SegmentID: "source", StartMS: 0, EndMS: 2400}}, 6000); len(got) != 0 {
			t.Fatalf("shared track yielded candidates: %+v", got)
		}
	})
}

func TestVoiceMeasurementRejectsWrongDimensionOrNorm(t *testing.T) {
	probe := VoiceProbe{StartMS: 1_000, EndMS: 4_000}
	vector := make([]float64, VoiceprintDimensions)
	vector[0] = 1
	measurement := VoiceMeasurement{
		Model: ModelSnapshot{ID: "CAM++", Revision: "test"}, QualityRevision: "test", Quality: 0.8, VoicedMS: 2400, Coefficients: vector,
	}
	if !measurement.ValidFor(probe) {
		t.Fatal("unit-norm voiceprint rejected")
	}
	vector[0] = 0.2
	if measurement.ValidFor(probe) {
		t.Fatal("non-normalized voiceprint accepted")
	}
	vector[0] = math.NaN()
	if measurement.ValidFor(probe) {
		t.Fatal("non-finite voiceprint accepted")
	}
	measurement.Coefficients = vector[:len(vector)-1]
	if measurement.ValidFor(probe) {
		t.Fatal("wrong-dimensional voiceprint accepted")
	}
}
