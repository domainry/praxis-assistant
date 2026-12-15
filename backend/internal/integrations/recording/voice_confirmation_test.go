package recording

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestVoiceConfirmationChecksOnlyDisjointEnrollmentFallbacks(t *testing.T) {
	anchor := recording.VoiceProbe{SegmentID: "confirmed", StartMS: 14330, EndMS: 16210}
	brief := recording.VoiceProbe{SegmentID: "syllable", StartMS: 14400, EndMS: 14640}
	parent := recording.VoiceProbe{SegmentID: "confirmed", StartMS: 14330, EndMS: 26330}
	candidate := recording.VoiceProbe{SegmentID: "other", StartMS: 2770, EndMS: 8570}
	const samples = 28 * recording.PCMSampleRate
	raw := make([]byte, recording.WAVHeaderBytes+samples*2)
	for i := range samples {
		binary.LittleEndian.PutUint16(raw[recording.WAVHeaderBytes+2*i:], uint16(i))
	}
	pcm := pcmRecording{source: bytes.NewReader(raw), offset: recording.WAVHeaderBytes, samples: samples}
	for _, tc := range []struct {
		name, rejection string
		confirmation    recording.VoiceProbe
		enabled         bool
		conflict        any
		wantCalls       int32
		wantFailure     string
	}{
		{"different speakers", "voice_sample_overlap", anchor, true, true, 1, recording.VoiceConfirmationConflict},
		{"same speaker", "voice_sample_speaker_turn", anchor, true, false, 1, ""},
		{"missing decision", "voice_sample_overlap", anchor, true, nil, 1, recording.VoiceExtractionFailed},
		{"changed model", "voice_sample_overlap", anchor, true, "changed", 1, recording.CodeVoiceConfigurationChanged},
		{"missing review revision", "voice_sample_overlap", anchor, true, "unversioned", 1, recording.CodeVoiceConfigurationChanged},
		{"short utterance outside all candidates", "", anchor, true, true, 1, recording.VoiceConfirmationConflict},
		{"240 ms conflicting annotation", "", brief, true, true, 1, recording.VoiceConfirmationConflict},
		{"240 ms consistent annotation", "", brief, true, false, 1, ""},
		{"without native guard", "voice_sample_quiet", anchor, false, true, 0, ""},
		{"match without a label", "voice_sample_overlap", recording.VoiceProbe{}, true, true, 0, ""},
		{"confirmation inside selected sample", "voice_sample_speaker_turn", candidate, true, true, 0, ""},
		{"partial intersection", "voice_sample_overlap", recording.VoiceProbe{SegmentID: "partial", StartMS: 8400, EndMS: 16700}, true, true, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				result := map[string]any{"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "fixture"}
				switch r.URL.Path {
				case "/v1/voiceprint":
					if r.ContentLength == recording.WAVHeaderBytes+12000*32 {
						w.WriteHeader(http.StatusUnprocessableEntity)
						result["code"] = tc.rejection
					} else {
						vector := make([]float64, recording.VoiceprintDimensions)
						vector[0] = 1
						result["embedding"], result["voiced_ms"], result["quality"] = vector, 4000, 1
						result["confirmation_guard"] = tc.enabled
					}
				case "/v1/voice-confirmation":
					calls.Add(1)
					start, end := tc.confirmation.StartMS*16, tc.confirmation.EndMS*16
					if r.Header.Get("X-Voice-Confirmation-Samples") != strconv.FormatInt(end-start, 10) || r.Header.Get("Authorization") != "Bearer secret" {
						t.Error("missing confirmation length or authorization")
					}
					data, err := io.ReadAll(r.Body)
					source := raw[recording.WAVHeaderBytes:]
					want := append(bytes.Clone(source[start*2:end*2]), source[3170*32:8170*32]...)
					if err != nil || len(data) != len(want)+recording.WAVHeaderBytes || !bytes.Equal(data[recording.WAVHeaderBytes:], want) {
						t.Error("confirmation included context, padding or the wrong sample")
					}
					result["conflict"] = tc.conflict
					if tc.conflict == "unversioned" {
						result["conflict"] = false
					} else {
						result["confirmation_revision"] = 2
					}
					if tc.conflict == "changed" {
						result["conflict"], result["model_revision"] = false, "v2"
					}
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(result)
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "secret")
			if err != nil {
				t.Fatal(err)
			}
			input := recording.VoiceprintInput{AnalysisInput: recording.AnalysisInput{DurationMS: 28000},
				Probes: []recording.VoiceProbe{candidate, parent}, Confirmation: tc.confirmation, SpeakerClustering: "fixture"}
			if tc.rejection == "" {
				input.Probes = input.Probes[:1]
			}
			result, err := pcm.measureVoiceCandidates(t.Context(), inference, "enroll", input)
			if tc.wantFailure != "" {
				expectInferenceCode(t, err, tc.wantFailure)
				if result.Probe.SegmentID != "" || len(result.Measurement.Coefficients) > 0 || result.Vector != "" {
					t.Fatal("rejected result exposed the earlier candidate")
				}
			} else if err != nil || result.Probe != candidate {
				t.Fatalf("expected original automatic selection, got %v, %v", result.Probe, err)
			}
			if calls.Load() != tc.wantCalls {
				t.Fatalf("confirmation calls %d, want %d", calls.Load(), tc.wantCalls)
			}
		})
	}
}

func TestVoiceConfirmationNeverReadsOutsideOneContinuousSpan(t *testing.T) {
	pcm := pcmRecording{samples: 12000 * 16}
	input := recording.VoiceprintInput{AnalysisInput: recording.AnalysisInput{DurationMS: 12000},
		Timeline: recording.CaptureTimeline{Gaps: []recording.CaptureGap{{AfterSamples: 8000*16 - 3}}}}
	best := recording.VoiceprintSample{Measurement: recording.VoiceMeasurement{ConfirmationGuard: true},
		Probe: recording.VoiceProbe{SegmentID: "other", StartMS: 0, EndMS: 5000}}
	for _, tc := range []struct {
		start, end, samples int64
	}{
		{5000, 5240, 3840}, {5000, 5239, 0}, {4999, 5500, 0},
		{7400, 8000, 600*16 - 3}, {7760, 8000, 0}, {7500, 8400, 0},
		{8000, 8700, 700 * 16}, {10000, 12001, 0},
	} {
		input.Confirmation = recording.VoiceProbe{SegmentID: "short", StartMS: tc.start, EndMS: tc.end}
		got, ok := pcm.confirmationBounds(input, best)
		if ok != (tc.samples > 0) || ok && (got.end-got.start != tc.samples || got.start != tc.start*16) {
			t.Errorf("range %+v produced %+v, %v", tc, got, ok)
		}
	}
}
