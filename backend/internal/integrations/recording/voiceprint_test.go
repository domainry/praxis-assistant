package recording

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestPreferVoiceMeasurementKeepsNormallyQualifiedCandidate(t *testing.T) {
	regular := recording.VoiceMeasurement{VoicedMS: 2000, Quality: 0.6}
	rescued := recording.VoiceMeasurement{VoicedMS: 9000, Quality: 0.9, LowLevel: true}
	for _, refining := range []bool{false, true} {
		if preferVoiceMeasurement(rescued, regular, refining) || !preferVoiceMeasurement(regular, rescued, refining) {
			t.Fatalf("a gain-assisted measurement displaced a normally qualified candidate (refining: %t)", refining)
		}
	}
}

func TestVoiceMeasurementOnlyFallsBackAfterFourQualityRejections(t *testing.T) {
	const samples = 32 * recording.PCMSampleRate
	pcm := pcmRecording{source: bytes.NewReader(make([]byte, samples*recording.PCMBytesPerSample)), samples: samples}
	var probes []recording.VoiceProbe
	for index, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		start := int64(index * 4000)
		probes = append(probes, recording.VoiceProbe{SegmentID: id, StartMS: start, EndMS: start + 3500})
	}
	for _, tc := range []struct {
		name    string
		pass    []int
		want    int
		queries int32
		refine  bool
	}{
		{"qualified fourth skips reserves", []int{4, 8}, 4, 4, false},
		{"first batch still refines", []int{1, 5}, 1, 5, true},
		{"rank second batch independently", []int{5, 7}, 7, 8, false},
		{"qualified final utterance", []int{8}, 8, 8, false},
		{"all rejected", nil, 0, 8, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := int(calls.Add(1))
				response := map[string]any{"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "fixture"}
				if !slices.Contains(tc.pass, n) {
					response["code"] = "voice_sample_overlap"
					w.WriteHeader(http.StatusUnprocessableEntity)
				} else {
					vector := make([]float64, recording.VoiceprintDimensions)
					vector[0] = 1
					response["embedding"], response["voiced_ms"], response["quality"] = vector, 2000+n, 1
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			input := recording.VoiceprintInput{AnalysisInput: recording.AnalysisInput{DurationMS: 32000},
				SpeakerClustering: "fixture", Probes: probes}
			if tc.refine {
				input.ConfirmedProbe = recording.VoiceProbe{SegmentID: "confirmed", StartMS: 500, EndMS: 3000}
			}
			got, err := pcm.measureVoiceCandidates(t.Context(), inference, "batch", input)
			var want recording.VoiceProbe
			if tc.want == 0 {
				expectInferenceCode(t, err, recording.VoiceSampleOverlap)
			} else if err != nil {
				t.Fatal(err)
			} else if tc.refine {
				want = input.ConfirmedProbe
			} else {
				want = probes[tc.want-1]
			}
			if got.Probe != want || calls.Load() != tc.queries {
				t.Fatalf("got %+v in %d requests, want %+v in %d", got.Probe, calls.Load(), want, tc.queries)
			}
		})
	}
}

func TestVoiceprintRefinementRequiresAnAlreadyQualifiedParent(t *testing.T) {
	const durationMS = 8000
	parent := recording.VoiceProbe{SegmentID: "parent", StartMS: 1000, EndMS: 5000}
	confirmed := recording.VoiceProbe{SegmentID: "confirmed", StartMS: 2500, EndMS: 4900}
	sameSource := recording.VoiceProbe{SegmentID: parent.SegmentID, StartMS: parent.StartMS, EndMS: 3400}
	disjoint := recording.VoiceProbe{SegmentID: "other", StartMS: 5500, EndMS: 7900}
	for _, tc := range []struct {
		name                           string
		optional                       recording.VoiceProbe
		parentStatus, refinementStatus int
		want                           recording.VoiceProbe
		wantCalls                      []string
	}{
		{"qualified refinement", confirmed, 200, 200, confirmed, []string{"16000:80000", "40000:78400"}},
		{"overlap in refinement", confirmed, 200, 422, parent, []string{"16000:80000", "40000:78400"}},
		{"inference busy during refinement", confirmed, 200, 503, parent, []string{"16000:80000", "40000:78400"}},
		{"rejected parent", confirmed, 422, 200, recording.VoiceProbe{}, []string{"16000:80000"}},
		{"disjoint confirmation", disjoint, 200, 200, parent, []string{"16000:80000"}},
		{"sample starts on the confirmed utterance", sameSource, 200, 200, parent, []string{"16000:80000"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requestLock sync.Mutex
			var requests []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				bounds := r.Header.Get("X-Voice-Probe")
				requestLock.Lock()
				requests = append(requests, bounds)
				requestLock.Unlock()
				status, voiced := tc.parentStatus, 3500
				if bounds != "16000:80000" {
					status, voiced = tc.refinementStatus, 2000
				}
				response := map[string]any{"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "fixture"}
				switch status {
				case 422:
					response["code"] = "voice_sample_overlap"
				case 503:
					response["code"] = "model_busy"
				default:
					vector := make([]float64, recording.VoiceprintDimensions)
					vector[0] = 1
					response["embedding"], response["voiced_ms"], response["quality"] = vector, voiced, 1
				}
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			const samples = durationMS * recording.PCMSampleRate / 1000
			pcm := pcmRecording{source: bytes.NewReader(make([]byte, samples*recording.PCMBytesPerSample)), samples: samples}
			input := recording.VoiceprintInput{
				AnalysisInput:     recording.AnalysisInput{DurationMS: durationMS},
				SpeakerClustering: "fixture",
				Probes:            []recording.VoiceProbe{parent},
				ConfirmedProbe:    tc.optional,
			}
			sample, err := pcm.measureVoiceCandidates(t.Context(), inference, "sample-refinement", input)
			if tc.parentStatus == 422 {
				expectInferenceCode(t, err, recording.VoiceSampleOverlap)
			} else if err != nil {
				t.Fatal(err)
			}
			requestLock.Lock()
			defer requestLock.Unlock()
			if sample.Probe != tc.want || !slices.Equal(requests, tc.wantCalls) {
				t.Fatalf("selected %+v via %v, want %+v via %v", sample.Probe, requests, tc.want, tc.wantCalls)
			}
		})
	}
}

func TestEnrollmentOnsetRequiresActivityAndTwoIndependentQualityPasses(t *testing.T) {
	parent := recording.VoiceProbe{SegmentID: "marked", StartMS: 1000, EndMS: 4200}
	trimmed := recording.VoiceProbe{SegmentID: "marked", StartMS: 1300, EndMS: 4200}
	const samples = 8000 * recording.PCMSampleRate / 1000
	for _, tc := range []struct {
		name                string
		quietAtMS           int
		rejectCall, lowCall int32
		wantCalls           int32
		want                recording.VoiceProbe
	}{
		{"continuous onset", 0, 0, 0, 2, trimmed},
		{"pause immediately before", 980, 0, 0, 1, parent},
		{"pause immediately after", 1000, 0, 0, 1, parent},
		{"original rejected", 0, 1, 0, 1, recording.VoiceProbe{}},
		{"shorter rejected", 0, 2, 0, 2, parent},
		{"gain-assisted parent", 0, 0, 1, 1, parent},
		{"gain-assisted refinement", 0, 0, 2, 2, parent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				bounds := r.Header.Get("X-Voice-Probe")
				if n == 1 && bounds != "16000:67200" || n == 2 && bounds != "20800:67200" {
					t.Errorf("call %d sent %s", n, bounds)
				}
				response := map[string]any{"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "fixture"}
				if n == tc.rejectCall {
					response["code"] = "voice_sample_overlap"
					w.WriteHeader(http.StatusUnprocessableEntity)
				} else {
					vector := make([]float64, recording.VoiceprintDimensions)
					vector[n] = 1
					response["embedding"], response["voiced_ms"], response["quality"], response["low_level"] = vector, 2300, 1, n == tc.lowCall
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			const offset = 44
			data := make([]byte, offset+samples*recording.PCMBytesPerSample)
			for i := offset; i < len(data); i += 2 {
				binary.LittleEndian.PutUint16(data[i:], 180)
			}
			at := offset + tc.quietAtMS*32
			clear(data[at : at+20*32])
			pcm := pcmRecording{source: bytes.NewReader(data), offset: offset, samples: samples}
			input := recording.VoiceprintInput{AnalysisInput: recording.AnalysisInput{DurationMS: 8000}, SpeakerClustering: "fixture",
				Probes: []recording.VoiceProbe{parent}, ConfirmedProbe: parent, OnsetProbe: trimmed}
			sample, err := pcm.measureVoiceCandidates(t.Context(), inference, "onset", input)
			if tc.rejectCall == 1 {
				expectInferenceCode(t, err, recording.VoiceSampleOverlap)
			} else if err != nil {
				t.Fatal(err)
			} else if (sample.Measurement.Coefficients[2] == 1) != (tc.want == trimmed) {
				t.Fatal("selected interval did not use its own embedding")
			}
			if calls.Load() != tc.wantCalls || sample.Probe != tc.want {
				t.Fatalf("got %+v in %d calls, want %+v in %d", sample.Probe, calls.Load(), tc.want, tc.wantCalls)
			}
		})
	}
}

func TestMergedVoiceProbeRequiresAcousticEvidenceForItsTail(t *testing.T) {
	parent := recording.VoiceProbe{SegmentID: "start", StartMS: 500, EndMS: 7000}
	tail := recording.VoiceProbe{SegmentID: "end", StartMS: 4300, EndMS: 7000}
	for _, tc := range []struct {
		name, parentRejection string
		quiet, separated      bool
		want                  recording.VoiceProbe
		wantFailure           string
		calls                 int32
	}{
		{"separated", "voice_sample_overlap", true, true, tail, "", 2},
		{"unverified parent", "voice_sample_overlap", true, true, recording.VoiceProbe{}, recording.VoiceSampleOverlap, 1},
		{"ordinary pass", "voice_sample_overlap", false, false, recording.VoiceProbe{}, recording.VoiceSampleOverlap, 2},
		{"no pause", "voice_sample_overlap", true, false, recording.VoiceProbe{}, recording.VoiceSampleOverlap, 2},
		{"invalid evidence", "voice_sample_overlap", false, true, recording.VoiceProbe{}, recording.VoiceSampleOverlap, 2},
		{"turn", "voice_sample_speaker_turn", true, true, recording.VoiceProbe{}, recording.VoiceSampleTurn, 1},
		{"no voice", "voice_sample_quiet", true, true, recording.VoiceProbe{}, recording.VoiceSampleQuality, 1},
		{"already qualified", "", true, true, parent, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				request := calls.Add(1)
				if (r.Header.Get("X-Voice-Check-Parent") == "1") != (request == 1) {
					t.Error("only the merged parent requires whole-context verification")
				}
				response := map[string]any{"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "fixture"}
				if request == 1 && tc.parentRejection != "" {
					response["code"] = tc.parentRejection
					response["tail_check_allowed"] = tc.name != "unverified parent"
					w.WriteHeader(http.StatusUnprocessableEntity)
				} else {
					vector := make([]float64, recording.VoiceprintDimensions)
					vector[0] = 1
					response["embedding"], response["voiced_ms"], response["quality"] = vector, 2400, 1
					if request > 1 {
						if r.Header.Get("X-Voice-Probe") != "68800:112000" {
							t.Error("tail must preserve recording context and sentence boundaries")
						}
						response["low_level"], response["isolated_prior_overlap"] = tc.quiet, tc.separated
					}
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			const samples = 8 * recording.PCMSampleRate
			pcm := pcmRecording{source: bytes.NewReader(make([]byte, samples*recording.PCMBytesPerSample)), samples: samples}
			input := recording.VoiceprintInput{AnalysisInput: recording.AnalysisInput{DurationMS: 8000},
				Probes: []recording.VoiceProbe{parent, tail}, SpeakerClustering: "fixture"}
			sample, err := pcm.measureVoiceCandidates(t.Context(), inference, "merged", input)
			if tc.wantFailure != "" {
				expectInferenceCode(t, err, tc.wantFailure)
			} else if err != nil {
				t.Fatal(err)
			}
			if sample.Probe != tc.want || calls.Load() != tc.calls {
				t.Fatalf("got %+v in %d requests", sample.Probe, calls.Load())
			}
		})
	}
}

func TestVoiceInferenceDoesNotReadAcrossCaptureGap(t *testing.T) {
	const tenant, owner = "test-tenant", "test-owner"
	store := &Store{root: t.TempDir()}
	key := digest("capture-with-gap")
	dir := filepath.Join(store.ownerDirectory(tenant, owner), key)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	left := bytes.Repeat([]byte{16, 0}, 80001)
	right := bytes.Repeat([]byte{32, 0}, 47999)
	wav := append(append(captureWAVHeader(128000), left...), right...)
	if err := os.WriteFile(filepath.Join(dir, "normalized.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) < recording.WAVHeaderBytes {
			t.Error("missing voice context WAV", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		probe := r.Header.Get("X-Voice-Probe")
		requests.Add(1)
		switch probe {
		case "16000:80001":
			if !bytes.Equal(body[recording.WAVHeaderBytes:], left) {
				t.Error("left context contains audio from the other side")
			}
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"code":"voice_sample_overlap","version":1,"model":"cam++","model_revision":"v1","quality_version":"fixture"}`)
			return
		case "15:40015":
			if !bytes.Equal(body[recording.WAVHeaderBytes:], right) {
				t.Error("right context contains audio from the other side")
			}
		default:
			t.Errorf("unexpected probe spanning the gap: %s", probe)
		}
		vector := make([]float64, recording.VoiceprintDimensions)
		vector[0] = 1
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "fixture",
			"quality": 1, "voiced_ms": 2000, "embedding": vector,
		})
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.VoiceprintInput{
		AnalysisInput:     recording.AnalysisInput{Source: recording.SourceMicrophone, AudioOwner: owner, StorageKey: key, WAVBytes: int64(len(wav)), DurationMS: 8000},
		Timeline:          recording.CaptureTimeline{Gaps: []recording.CaptureGap{{Kind: recording.CapturePaused, AfterSamples: 80001, DurationMS: 60000}}},
		SpeakerClustering: "funasr-spectral-short-v1",
		Probes: []recording.VoiceProbe{
			{SegmentID: "crossing", StartMS: 1000, EndMS: 6500},
			{SegmentID: "left", StartMS: 1000, EndMS: 5001},
			{SegmentID: "right", StartMS: 5001, EndMS: 7501},
		},
	}
	result, err := store.measureVoiceprint(t.Context(), inference, tenant, "capture-gap", input)
	if err != nil || result.Probe.SegmentID != "right" || result.Measurement.QualityRevision != "capture-span-v1+selection-v13-16ecc2857d740be302c548bdcb9a63d0" {
		t.Fatalf("expected the eligible sample from the second span: %+v (%v)", result.Probe, err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("expected two non-crossing requests, got %d", got)
	}

	manifest, err := json.Marshal(captureManifest{
		Complete: recording.CompleteCapture{Samples: 128000, Timeline: input.Timeline},
		Audio:    recording.Audio{StorageKey: key},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "capture.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = store.VoiceprintSampleAudio(tenant, input.AnalysisInput, input.Probes[0])
	expectInferenceCode(t, err, recording.VoiceMatchStale)
	for _, fixture := range []struct {
		probe      recording.VoiceProbe
		start, end int
	}{
		{input.Probes[1], 16000, 80001},
		{result.Probe, 80016, 120016},
	} {
		clip, err := store.VoiceprintSampleAudio(tenant, input.AnalysisInput, fixture.probe)
		if err != nil {
			t.Fatal(err)
		}
		start := recording.WAVHeaderBytes + fixture.start*recording.PCMBytesPerSample
		end := recording.WAVHeaderBytes + fixture.end*recording.PCMBytesPerSample
		if !bytes.Equal(clip[:recording.WAVHeaderBytes], captureWAVHeader(int64(fixture.end-fixture.start))) ||
			!bytes.Equal(clip[recording.WAVHeaderBytes:], wav[start:end]) {
			t.Fatalf("preview doesn't match the exact probe %s: %d wav bytes", fixture.probe.SegmentID, len(clip))
		}
	}
}

func TestMeasureVoiceprintUsesContextAndContinuesAfterARejectedProbe(t *testing.T) {
	const tenant, owner, job = "test-tenant", "test-owner", "test-job"
	store := &Store{root: t.TempDir()}
	key := digest("overlapping-probe-audio")
	dir := filepath.Join(store.ownerDirectory(tenant, owner), key)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const samples = 4 * recording.PCMSampleRate
	wav := make([]byte, recording.WAVHeaderBytes+samples*recording.PCMBytesPerSample)
	copy(wav, captureWAVHeader(samples))
	if err := os.WriteFile(filepath.Join(dir, "normalized.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	var soloCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/voiceprint" {
			t.Errorf("unexpected inference route: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.ContentLength != int64(len(wav)) {
			t.Errorf("expected full four-second context, got %d bytes", r.ContentLength)
		}
		switch r.Header.Get("X-Voice-Probe") {
		case "8000:64000":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"code":"voice_sample_speaker_turn","version":1,"model":"cam++","model_revision":"v1","quality_version":"v1"}`)
			return
		case "9600:64000":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"code":"voice_sample_overlap","version":1,"model":"cam++","model_revision":"v1","quality_version":"v1"}`)
			return
		case "0:48000":
			body, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(body, wav) {
				t.Error("retry did not use the same probe audio", err)
			}
			if soloCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"code":"model_busy"}`)
				return
			}
		default:
			t.Errorf("unexpected probe: %s", r.Header.Get("X-Voice-Probe"))
		}
		embedding := make([]float64, recording.VoiceprintDimensions)
		embedding[0] = 1
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": 1, "model": "cam++", "model_revision": "v1", "quality_version": "v1",
			"quality": 0.8, "voiced_ms": 1800, "embedding": embedding,
		})
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.VoiceprintInput{
		AnalysisInput:     recording.AnalysisInput{AudioOwner: owner, StorageKey: key, WAVBytes: int64(len(wav)), DurationMS: 4000},
		Probes:            []recording.VoiceProbe{{SegmentID: "mixed", StartMS: 500, EndMS: 4000}},
		SpeakerClustering: "funasr-spectral-short-v1",
	}
	_, err = store.measureVoiceprint(t.Context(), inference, tenant, job, input)
	expectInferenceCode(t, err, recording.VoiceSampleTurn)
	input.Probes[0].StartMS = 600
	_, err = store.measureVoiceprint(t.Context(), inference, tenant, job, input)
	expectInferenceCode(t, err, recording.VoiceSampleOverlap)
	input.Probes = append(input.Probes, recording.VoiceProbe{SegmentID: "turn", StartMS: 500, EndMS: 4000})
	for range 2 {
		_, err = store.measureVoiceprint(t.Context(), inference, tenant, job, input)
		expectInferenceCode(t, err, recording.VoiceSampleOverlapAndTurn)
		input.Probes[0], input.Probes[1] = input.Probes[1], input.Probes[0]
	}
	_, err = store.MatchVoice(t.Context(), inference, tenant, job, recording.VoiceMatchInput{
		VoiceprintInput: input,
		References:      []recording.VoiceMatchReference{{Model: recording.ModelSnapshot{ID: "cam++", Revision: "v1"}}},
	})
	expectInferenceCode(t, err, recording.VoiceSampleOverlapAndTurn)
	input.Probes = append(input.Probes, recording.VoiceProbe{SegmentID: "solo", StartMS: 0, EndMS: 3000})
	result, err := store.measureVoiceprint(t.Context(), inference, tenant, job, input)
	if err != nil || result.Probe.SegmentID != "solo" {
		t.Fatalf("expected isolated speech after rejected probe, got %v (%v)", result.Probe, err)
	}
	if soloCalls.Load() != 2 {
		t.Fatalf("expected one retry of the busy probe, got %d calls", soloCalls.Load())
	}
	match, err := store.MatchVoice(t.Context(), inference, tenant, job, recording.VoiceMatchInput{
		VoiceprintInput: input,
		References: []recording.VoiceMatchReference{{
			Model: recording.ModelSnapshot{ID: "cam++", Revision: "older"},
		}},
	})
	if err != nil || match.Status != recording.VoiceUnknown || match.FailureCode != recording.VoiceMatchModelMismatch {
		t.Fatalf("expected incompatible model result without scoring, got %q / %q (%v)", match.Status, match.FailureCode, err)
	}
}

func TestVoiceCandidatesStopWhenTheOverlapGuardIsUnavailable(t *testing.T) {
	const samples = 4 * recording.PCMSampleRate
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":"voice_overlap_unavailable","message":"private detector path"}`)
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.VoiceprintInput{
		AnalysisInput:     recording.AnalysisInput{DurationMS: 4000},
		SpeakerClustering: "funasr-spectral-short-v1",
		Probes: []recording.VoiceProbe{
			{SegmentID: "first", StartMS: 0, EndMS: 3000}, {SegmentID: "second", StartMS: 1000, EndMS: 4000},
		},
	}
	pcm := pcmRecording{source: bytes.NewReader(make([]byte, samples*recording.PCMBytesPerSample)), samples: samples}
	sample, err := pcm.measureVoiceCandidates(t.Context(), inference, "job", input)
	expectInferenceCode(t, err, recording.CodeVoiceOverlapUnavailable)
	if calls.Load() != 1 || sample.Probe.SegmentID != "" || err.Error() != recording.PublicFailure(recording.CodeVoiceOverlapUnavailable).Message {
		t.Fatalf("expected one call, no selection and a public configuration error, got %d calls, %+v and %v", calls.Load(), sample.Probe, err)
	}
}

func TestMeasureVoiceprintRestartsCandidateSelectionWhenConfigurationChanges(t *testing.T) {
	for _, tc := range []struct {
		name, firstModel, firstQuality string
		rejectFirst, changesAgain      bool
	}{
		{name: "model changes", firstModel: "previous", firstQuality: "current"},
		{name: "quality rules change after rejection", firstModel: "current", firstQuality: "previous", rejectFirst: true},
		{name: "selection does not loop during another change", firstModel: "previous", firstQuality: "current", changesAgain: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const tenant, owner = "tenant-a", "user-a"
			store := &Store{root: t.TempDir()}
			key := digest("configuration-change")
			dir := filepath.Join(store.ownerDirectory(tenant, owner), key)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			const samples = 8 * recording.PCMSampleRate
			wave := append(captureWAVHeader(samples), make([]byte, samples*recording.PCMBytesPerSample)...)
			if err := os.WriteFile(filepath.Join(dir, "normalized.wav"), wave, 0600); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				index := calls.Add(1)
				want := "16000:64000"
				if index%2 == 0 {
					want = "72000:124800"
				}
				if got := r.Header.Get("X-Voice-Probe"); got != want {
					t.Errorf("call %d used probe %s, want %s", index, got, want)
				}
				response := map[string]any{"version": 1, "model": "cam++", "model_revision": "current", "quality_version": "current"}
				if index == 1 {
					response["model_revision"], response["quality_version"] = tc.firstModel, tc.firstQuality
				} else if index == 4 && tc.changesAgain {
					response["quality_version"] = "another"
				}
				if index == 1 && tc.rejectFirst {
					w.WriteHeader(http.StatusUnprocessableEntity)
					response["code"] = "voice_sample_overlap"
				} else {
					vector := make([]float64, recording.VoiceprintDimensions)
					vector[0] = 1
					response["embedding"], response["voiced_ms"], response["quality"] = vector, 2000, float64(index)/10
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			inference, err := newInference(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			input := recording.VoiceprintInput{
				AnalysisInput:     recording.AnalysisInput{AudioOwner: owner, StorageKey: key, WAVBytes: int64(len(wave)), DurationMS: 8000},
				SpeakerClustering: "fixture",
				Probes:            []recording.VoiceProbe{{SegmentID: "first", StartMS: 1000, EndMS: 4000}, {SegmentID: "second", StartMS: 4500, EndMS: 7800}},
			}
			sample, err := store.measureVoiceprint(t.Context(), inference, tenant, "configuration-change", input)
			if tc.changesAgain {
				expectInferenceCode(t, err, recording.CodeVoiceConfigurationChanged)
				if sample.Probe.SegmentID != "" {
					t.Fatalf("selected a candidate from an inconsistent configuration: %+v", sample.Probe)
				}
			} else if err != nil || sample.Probe.SegmentID != "second" || sample.Measurement.Model.Revision != "current" {
				t.Fatalf("expected a candidate selected with the new configuration: %+v (%v)", sample.Probe, err)
			}
			if calls.Load() != 4 {
				t.Fatalf("want two complete selection passes, got %d requests", calls.Load())
			}
		})
	}
}

func TestCalibratedVoiceMatchRequiresTheSameSpeakerClustering(t *testing.T) {
	base := voiceSelectionRevision("fixture-quality", "funasr-spectral-short-v1")
	pilot := voiceSelectionRevision("fixture-quality", "nemotron-local-pilot")
	model := recording.ModelSnapshot{ID: "cam++", Revision: "v1"}
	profile := &recording.VoiceMatchProfile{
		Key: "test-profile", ModelID: model.ID, Revision: model.Revision,
		QualityRevision: base, EvaluationID: "test", Review: 0.3, Candidate: 0.6, MinimumGap: 0.1,
	}
	for _, tc := range []struct{ name, target, source, status string }{
		{"same pipeline", base, base, recording.VoiceCandidate},
		{"target used another pipeline", pilot, base, recording.VoiceReference},
		{"enrollment used another pipeline", base, pilot, recording.VoiceReference},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scores := []recording.VoiceReferenceScore{
				{Score: 0.95, Reference: recording.VoiceMatchReference{ContactID: "contact", Model: model, QualityRevision: tc.source}},
				{Score: 0.2, Reference: recording.VoiceMatchReference{ContactID: "comparison-contact", Model: model, QualityRevision: base}},
			}
			result := recording.RankVoiceScores(scores, recording.VoiceProbe{}, tc.target, profile)
			if result.Status != tc.status || (result.Profile != nil) != (tc.status == recording.VoiceCandidate) {
				t.Fatalf("unexpected voice match status %s", result.Status)
			}
		})
	}
}

func TestVoiceContextStaysWithinRecording(t *testing.T) {
	const rate = recording.PCMSampleRate
	for _, test := range []struct{ start, end, wantLeft, wantRight int64 }{
		{0, 3, 0, 10}, {7, 11, 4, 14}, {17, 20, 10, 20}, {3, 15, 3, 15},
	} {
		left, right := voiceContext(20*rate, test.start*rate, test.end*rate)
		if left != test.wantLeft*rate || right != test.wantRight*rate {
			t.Errorf("context for %d–%d: got %d–%d samples", test.start, test.end, left, right)
		}
	}
}

func TestVoiceProfileRequiresTheEvaluatedQualityVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	const profileFields = `"key":"fixture","evaluation_id":"fixture-evaluation","model_id":"cam++","model_revision":"v1",` +
		`"review_threshold":0.55,"candidate_threshold":0.8,"minimum_gap":0.1`
	if err := os.WriteFile(path, []byte(`{`+profileFields+`}`), 0600); err != nil {
		t.Fatal(err)
	}
	if profile, err := loadMatchProfile(path); err == nil || profile != nil {
		t.Fatal("profile without the evaluated quality version must be rejected")
	}
	if err := os.WriteFile(path, []byte(`{`+profileFields+`,"quality_version":"quality-v2"}`), 0600); err != nil {
		t.Fatal(err)
	}
	profile, err := loadMatchProfile(path)
	if err != nil || profile == nil || profile.QualityRevision != "quality-v2" {
		t.Fatalf("failed to load the evaluated quality version: %v", err)
	}
}
