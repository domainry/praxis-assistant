package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

// Freeze the automatic selections from the whole meeting. Re-transcribing
// isolated windows changes the clusters and may bypass the disjoint check.
func TestVoiceConfirmationWithAISHELL4(t *testing.T) {
	path := os.Getenv("RECORDER_TEST_AISHELL4_MEETING")
	if path == "" {
		t.Skip("set RECORDER_TEST_AISHELL4_MEETING to the 16 kHz mono M_R003S04C01 WAV")
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(hash.Sum(nil)) != "df811ea83cc66a68dbd92be87e6f22ed1a33fc566af18fd7662fa79eb3279b00" {
		t.Fatal("unexpected AISHELL-4 source WAV")
	}
	meeting, err := openPCMRecording(file, size)
	if err != nil {
		t.Fatal(err)
	}
	inference, err := InferenceFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	// Fixed utterance bounds from two speaker tracks in the full meeting.
	// The annotator identified a different sentence from the selected one.
	for _, tc := range []struct {
		name      string
		anchor    [2]int64
		intervals [][2]int64
		winner    int
	}{
		{"seventh utterance", [2]int64{16180, 18300}, [][2]int64{
			{49750, 61750}, {185640, 197640}, {341970, 353970}, {860800, 872800},
			{904270, 916270}, {919100, 931100}, {1222270, 1234270}, {1873040, 1885040},
		}, 6},
		{"eighth utterance", [2]int64{173400, 176240}, [][2]int64{
			{173000, 185000}, {662390, 674390}, {609880, 621540}, {542140, 550610},
			{886530, 894250}, {622460, 629540}, {564510, 570810}, {1741350, 1746150},
		}, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := recording.VoiceprintInput{
				AnalysisInput:     recording.AnalysisInput{DurationMS: sampleMillis(meeting.samples)},
				SpeakerClustering: "aishell4-whole-meeting",
				Confirmation:      recording.VoiceProbe{SegmentID: "anchor", StartMS: tc.anchor[0], EndMS: tc.anchor[1]},
			}
			for i, bounds := range tc.intervals {
				input.Probes = append(input.Probes, recording.VoiceProbe{
					SegmentID: fmt.Sprintf("utterance-%d", i), StartMS: bounds[0], EndMS: bounds[1],
				})
			}
			sample, err := meeting.measureVoiceCandidates(t.Context(), inference, "aishell4-fallback", input)
			defer clear(sample.Measurement.Coefficients)
			if err != nil || !sample.Measurement.ConfirmationGuard || sample.Probe != input.Probes[tc.winner] {
				t.Fatalf("expected the independently confirmed speaker, got %+v (%v)", sample.Probe, err)
			}
		})
	}
	for _, tc := range []struct {
		name                       string
		offset, anchor, start, end int64
		conflict                   bool
	}{
		{"same speaker", 1020000, 8860, 24630, 28530, false},
		{"different speakers", 1170000, 14400, 23230, 29490, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := meeting
			window.offset += tc.offset * recording.PCMSampleRate / 1000 * recording.PCMBytesPerSample
			window.samples = 30 * recording.PCMSampleRate
			candidate := recording.VoiceProbe{SegmentID: "sample", StartMS: tc.start, EndMS: tc.end}
			input := recording.VoiceprintInput{
				AnalysisInput:     recording.AnalysisInput{DurationMS: 30000},
				Probes:            []recording.VoiceProbe{candidate},
				Confirmation:      recording.VoiceProbe{SegmentID: "utterance", StartMS: tc.anchor, EndMS: tc.anchor + 240},
				SpeakerClustering: "aishell4-whole-meeting",
			}
			sample, err := window.measureVoiceCandidates(t.Context(), inference, "aishell4-confirmation", input)
			defer clear(sample.Measurement.Coefficients)
			if tc.conflict {
				expectInferenceCode(t, err, recording.VoiceConfirmationConflict)
				if sample.Probe.SegmentID != "" || len(sample.Measurement.Coefficients) != 0 {
					t.Fatal("conflicting enrollment returned a candidate")
				}
			} else if err != nil || !sample.Measurement.ConfirmationGuard || sample.Probe != candidate {
				t.Fatalf("expected the original selection with the native guard enabled, got %v, %v", sample.Probe, err)
			}
		})
	}
}
