package recording

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestAnalysisWindowsStopAtCaptureGaps(t *testing.T) {
	const nextSpanSamples = 20 * recording.PCMSampleRate
	gap := int64(analysisWindowSamples + nextSpanSamples + 1)
	samples := gap + nextSpanSamples
	pcm := pcmRecording{source: bytes.NewReader(make([]byte, samples*recording.PCMBytesPerSample)), samples: samples}
	plan := pcm.planWindows([]recording.CaptureGap{
		{AfterSamples: 0}, {AfterSamples: gap}, {AfterSamples: gap}, {AfterSamples: samples},
	})
	if plan.count() != 3 {
		t.Fatalf("duplicate and endpoint gaps must not create windows: %d", plan.count())
	}
	first, err := plan.window(0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := plan.window(1)
	if err != nil {
		t.Fatal(err)
	}
	third, err := plan.window(2)
	if err != nil {
		t.Fatal(err)
	}
	if first.FirstSample != 0 || first.LastSample != second.FirstSample || first.ReadTo <= second.ReadFrom {
		t.Fatalf("continuous audio lost its normal overlap: first=%+v second=%+v", first, second)
	}
	if second.ReadTo != gap || second.LastSample != gap || third.ReadFrom != gap ||
		third.FirstSample != gap || third.LastSample != samples || third.ReadTo != samples {
		t.Fatalf("capture gap changed the timeline or leaked overlap: second=%+v third=%+v", second, third)
	}
}

func TestWholeRecordingSpeakerFailureReusesTranscriptionWindows(t *testing.T) {
	const tenant, owner, job = "tenant", "owner", "whole-job"
	const duration = int64(340_000)
	const samples = duration * recording.PCMSampleRate / 1000
	const configuration = "funasr-nemotron-v3-recording-v2-fixture"
	key := digest("whole-recording")
	store := &Store{root: t.TempDir()}
	folder := filepath.Join(store.ownerDirectory(tenant, owner), key)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	wav := append(captureWAVHeader(samples), make([]byte, samples*recording.PCMBytesPerSample)...)
	if err := os.WriteFile(filepath.Join(folder, "normalized.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	var windows, alignment atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/transcribe":
			if r.Header.Get("X-Recording-Duration-MS") != strconv.FormatInt(duration, 10) {
				t.Error("transcription window did not receive the total recording duration")
			}
			_, _ = io.Copy(io.Discard, r.Body)
			var response inferenceResult
			if err := json.Unmarshal([]byte(sampleTranscript), &response); err != nil {
				t.Error(err)
				return
			}
			response.Parameters.SpeakerClustering = configuration
			if windows.Add(1) == 2 {
				for _, segment := range response.Segments {
					*segment.StartMS += 5000
					*segment.EndMS += 5000
				}
			}
			_ = json.NewEncoder(w).Encode(response)
		case "/v1/recording-speakers":
			metadataBytes, err := strconv.Atoi(r.Header.Get("X-Segment-Metadata-Bytes"))
			if err != nil || metadataBytes <= 0 || r.Header.Get("X-Speaker-Clustering") != configuration {
				t.Error("invalid recording alignment request headers")
				return
			}
			raw := make([]byte, metadataBytes)
			_, err = io.ReadFull(r.Body, raw)
			var metadata []speakerAlignmentSegment
			if err != nil || json.Unmarshal(raw, &metadata) != nil || len(metadata) != 4 ||
				metadata[2].StartMS < 290_000 || bytes.Contains(raw, []byte("第一句")) {
				t.Errorf("expected four absolute intervals without transcript text, got %s", raw)
			}
			audio, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(audio, wav) {
				t.Error("alignment did not receive the original normalized WAV")
			}
			if alignment.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"code":"speaker_diarization_failed"}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"version":1,"speaker_clustering":%q,"processing_ms":123,"labels":["1","1","1","1"]}`, configuration)
		default:
			t.Errorf("unexpected inference path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.AnalysisInput{AudioOwner: owner, StorageKey: key, WAVBytes: int64(len(wav)), DurationMS: duration}
	first, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job, Attempt: 1}, input)
	if err != nil || first.NextWindow != 1 || first.Transcript != nil || alignment.Load() != 0 {
		t.Fatalf("expected the first window to checkpoint before alignment: %+v, %v", first, err)
	}
	failed, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job, Attempt: 1, Window: 1}, input)
	expectInferenceCode(t, err, recording.CodeSpeakerDiarizationFailed)
	if failed.Transcript != nil {
		t.Fatal("alignment failure published a window-only transcript")
	}
	recovered, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job, Attempt: 2}, input)
	if err != nil || recovered.Transcript == nil || windows.Load() != 2 || alignment.Load() != 2 {
		t.Fatalf("retry failed to reuse both windows: %+v, error %v, window count %d", recovered, err, windows.Load())
	}
	if recovered.Transcript.ProcessingMS != 463 || recovered.Transcript.Segments[2].Text != "第一句。" {
		t.Fatalf("unexpected merged transcript: %+v", recovered.Transcript)
	}
	for _, row := range recovered.Transcript.Segments {
		if row.Speaker == nil || *row.Speaker != "1" {
			t.Fatalf("expected a single label across both windows: %+v", row)
		}
	}
}

func TestRetryAfterMixedWindowConfigurationUsesAnIsolatedCache(t *testing.T) {
	t.Run("speech before configuration change", func(t *testing.T) { testRetryAfterConfigurationChange(t, false) })
	t.Run("silence before configuration change", func(t *testing.T) { testRetryAfterConfigurationChange(t, true) })
}

func testRetryAfterConfigurationChange(t *testing.T, silentFirst bool) {
	t.Helper()
	const tenant, owner, job = "tenant", "owner", "job"
	const samples = int64(analysisWindowSamples + 10*recording.PCMSampleRate)
	key := digest("configuration-change")
	store := &Store{root: t.TempDir()}
	directory := filepath.Join(store.ownerDirectory(tenant, owner), key)
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	wav := append(captureWAVHeader(samples), make([]byte, samples*recording.PCMBytesPerSample)...)
	if err := os.WriteFile(filepath.Join(directory, "normalized.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	var first, second atomic.Int32
	const newClustering = "standalone-tracks"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Header.Get(inferenceJobHeader) == digest("recorder-inference-job", job+".0")[:32] && first.Add(1) == 1 {
			if silentFirst {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = io.WriteString(w, `{"code":"no_speech","receipt":`+silentReceipt+`}`)
				return
			}
			_, _ = io.WriteString(w, sampleTranscript)
			return
		}
		if r.Header.Get(inferenceJobHeader) == digest("recorder-inference-job", job+".1")[:32] && second.Add(1) == 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, strings.Replace(sampleTranscript, `"spectral"`, `"`+newClustering+`"`, 1))
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.AnalysisInput{AudioOwner: owner, StorageKey: key, WAVBytes: int64(len(wav)), DurationMS: sampleMillis(samples)}
	analyze := func(attempt int64, window int, generation int64) (recording.AnalysisStep, error) {
		return store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{
			JobID: job, Attempt: attempt, Window: window, CacheGeneration: generation,
		}, input)
	}
	if step, err := analyze(1, 0, 0); err != nil || step.NextWindow != 1 {
		t.Fatalf("the first window did not checkpoint: %+v, %v", step, err)
	}
	failed, err := analyze(1, 1, 0)
	expectInferenceCode(t, err, recording.CodeAnalysisConfigurationChanged)
	if failed.Transcript != nil || failed.FailedWindow == nil || *failed.FailedWindow != 1 || first.Load() != 1 || second.Load() != 1 {
		t.Fatalf("configuration change did not stop at the second window: %+v, calls %d/%d", failed, first.Load(), second.Load())
	}
	step, err := analyze(2, 0, 0)
	if err != nil || step.NextWindow != 1 || step.CacheGeneration != 1 || first.Load() != 2 {
		t.Fatalf("retry did not start from the first window: %+v, %v", step, err)
	}
	_, err = analyze(2, step.NextWindow, step.CacheGeneration)
	expectInferenceCode(t, err, recording.CodeInferenceFailed)
	recovered, err := analyze(3, 0, 0)
	if err != nil || recovered.Transcript == nil || recovered.Transcript.Configuration.SpeakerClustering != newClustering ||
		first.Load() != 2 || second.Load() != 3 {
		t.Fatalf("retry did not reuse the valid first window and finish: %+v, %v, calls %d/%d", recovered, err, first.Load(), second.Load())
	}
	cache := filepath.Join(directory, "."+windowCacheVersion+"-"+digest(job)[:24])
	oldCache, generation, err := selectWindowCache(cache, recording.AnalysisRequest{Attempt: 1, Window: 1})
	if err != nil || oldCache != cache || generation != 0 {
		t.Fatalf("an earlier window could write into the newer cache: %s, %d, %v", oldCache, generation, err)
	}
}

func TestAnalysisRepairsAnEarlierCorruptWindowWithoutRetranscribingLaterWindow(t *testing.T) {
	const tenant, owner, job = "tenant", "owner", "job"
	const samples = int64(analysisWindowSamples + 10*recording.PCMSampleRate)
	const wavBytes = samples*recording.PCMBytesPerSample + recording.WAVHeaderBytes
	key := digest("interrupted-cache")
	store := &Store{root: t.TempDir()}
	media := filepath.Join(store.ownerDirectory(tenant, owner), key)
	cacheRoot := filepath.Join(media, "."+windowCacheVersion+"-"+digest(job)[:24])
	cache := filepath.Join(cacheRoot, "after-attempt-1")
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(media, "normalized.wav"), append(captureWAVHeader(samples), make([]byte, wavBytes-recording.WAVHeaderBytes)...), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(filepath.Join(media, "normalized.wav"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	pcm, err := openPCMRecording(file, wavBytes)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pcm.planWindows(nil).window(1)
	if err != nil {
		t.Fatal(err)
	}
	transcript, err := decodeTranscript(strings.NewReader(sampleTranscript), sampleMillis(second.ReadTo-second.ReadFrom), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeWindowResult(cache, 1, windowResult{Window: second, Transcript: &transcript}); err != nil {
		t.Fatal(err)
	}
	// A repair at window zero must keep the generation selected by this attempt.
	if err := markWindowConfigurationChange(cacheRoot, 2); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	unchanged := read(filepath.Join(cache, "0001.json"))
	first, err := pcm.planWindows(nil).window(0)
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(cache, "0000.json")
	if err := writeWindowResult(cache, 0, windowResult{Window: first, Transcript: &transcript}); err != nil {
		t.Fatal(err)
	}
	original := read(firstPath)
	changed := bytes.Replace(original, []byte(transcript.Segments[0].Text), []byte("缓存中被误改的发言"), 1)
	if !json.Valid(changed) || bytes.Equal(original, changed) {
		t.Fatal("the fixture must change the transcript without breaking JSON")
	}
	if err := os.WriteFile(firstPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Header.Get(inferenceJobHeader) != digest("recorder-inference-job", job+".0")[:32] {
			t.Error("repair sent the later valid audio window to inference")
		}
		_, _ = io.WriteString(w, sampleTranscript)
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.AnalysisInput{AudioOwner: owner, StorageKey: key, WAVBytes: wavBytes, DurationMS: sampleMillis(samples)}
	request := recording.AnalysisRequest{JobID: job, Attempt: 3, Window: 1, CacheGeneration: 1}
	step, err := store.AnalyzeWindow(t.Context(), inference, tenant, request, input)
	if err != nil || !step.Repair || step.NextWindow != 0 || step.CacheGeneration != 1 || step.Transcript != nil || calls.Load() != 0 {
		t.Fatalf("late validation did not request a repair of the earlier window: %+v (%v)", step, err)
	}
	request.Window, request.Repair = step.NextWindow, step.Repair
	step, err = store.AnalyzeWindow(t.Context(), inference, tenant, request, input)
	if err != nil || step.Transcript == nil || calls.Load() != 1 || !bytes.Equal(unchanged, read(filepath.Join(cache, "0001.json"))) {
		t.Fatalf("one earlier-window recomputation should publish the result, got %+v, calls=%d, err=%v", step, calls.Load(), err)
	}
	if err := os.Remove(filepath.Join(cache, "0000.json")); err != nil {
		t.Fatal(err)
	}
	request.Window = 1
	step, err = store.AnalyzeWindow(t.Context(), inference, tenant, request, input)
	expectInferenceCode(t, err, recording.CodeAudioStorage)
	if step.FailedWindow == nil || *step.FailedWindow != 0 || step.Repair || calls.Load() != 1 {
		t.Fatalf("a second lost file should stop with the correct window, got %+v", step)
	}
}

func TestWindowCheckpointRejectsExtraDataAfterSilence(t *testing.T) {
	cache := t.TempDir()
	window := analysisWindow{LastSample: recording.PCMSampleRate, ReadTo: recording.PCMSampleRate}
	transcript, err := decodeTranscript(strings.NewReader(silentReceipt), 1000, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeWindowResult(cache, 0, windowResult{Window: window, Transcript: &transcript}); err != nil {
		t.Fatal(err)
	}
	if result, err := readWindowResult(cache, 0, window); err != nil || result.Transcript == nil || len(result.Transcript.Segments) != 0 {
		t.Fatalf("a saved silent window must remain reusable, got %+v, %v", result, err)
	}
	path := filepath.Join(cache, "0000.json")
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(stored, []byte(`{"extra":true}`)...), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = readWindowResult(cache, 0, window)
	expectInferenceCode(t, err, recording.CodeInvalidTranscript)
}

func TestAnalysisRetainsSuccessfulWindowsAcrossInvocations(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	t.Cleanup(zap.ReplaceGlobals(zap.New(core)))
	root := t.TempDir()
	const tenant, owner, job = "test-tenant", "test-owner", "test-job"
	key := digest("test-audio")
	samples := int64(analysisWindowSamples + 10*recording.PCMSampleRate)
	store := &Store{root: root}
	destination := filepath.Join(store.ownerDirectory(tenant, owner), key)
	if err := os.MkdirAll(destination, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(destination, "normalized.wav"))
	if err != nil {
		t.Fatal(err)
	}
	wavBytes := samples*recording.PCMBytesPerSample + recording.WAVHeaderBytes
	if _, err := file.Write(captureWAVHeader(samples)); err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(wavBytes); err != nil {
		t.Fatal(err)
	}
	plan := (pcmRecording{source: file, offset: recording.WAVHeaderBytes, samples: samples}).planWindows(nil)
	var windows [2]analysisWindow
	for index := range windows {
		windows[index], err = plan.window(index)
		if err != nil {
			t.Fatal(err)
		}
	}
	boundary := sampleMillis(windows[0].LastSample)
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	var first, second atomic.Int32
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n != r.ContentLength || n > 310*recording.PCMBytesPerSecond {
			t.Errorf("invalid in-flight WAV size: %d (%v)", n, err)
		}
		index := 0
		if r.Header.Get("X-Job-ID") == digest("recorder-inference-job", job+".1")[:32] {
			index = 1
			if second.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"code":"model_busy"}`)
				return
			}
		} else {
			first.Add(1)
		}
		start := 1000 + index*2500
		readStart := sampleMillis(windows[index].ReadFrom)
		anchorStart, anchorEnd := boundary-600, boundary+900
		var contextSpeech string
		if index == 1 {
			anchorStart, anchorEnd = boundary-800, boundary+500
			contextSpeech = fmt.Sprintf(`,{"start_ms":%d,"end_ms":%d,"text":"只有后窗认出的发言。","speaker_local_id":"1"}`,
				boundary-1800-readStart, boundary-950-readStart)
		}
		_, _ = fmt.Fprintf(w, `{"version":1,"model":"asr","model_revision":"v1","processing_ms":200,
			"parameters":{"components":{"model":["asr","v1"],"vad_model":["vad","v1"],"punc_model":["punc","v1"],"spk_model":["speaker","v1"]},
			"speaker_clustering":"spectral","batch_size_s":60,"sentence_timestamp":true,"return_spk_res":true},
			"segments":[{"start_ms":%d,"end_ms":%d,"text":"第%d个窗口。","speaker_local_id":"%d"},
			{"start_ms":%d,"end_ms":%d,"text":"核对边界发言。","speaker_local_id":"%d"}%s]}`,
			start, start+500, index+1, index, anchorStart-readStart, anchorEnd-readStart, index, contextSpeech)
	}))
	defer httpServer.Close()
	inference, err := newInference(httpServer.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.AnalysisInput{AudioOwner: owner, StorageKey: key, WAVBytes: wavBytes, DurationMS: sampleMillis(samples)}
	if progress, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job}, input); err != nil || progress.Transcript != nil || progress.NextWindow != 1 || len(progress.WindowBoundsMS) != 0 {
		t.Fatalf("expected an intermediate step: %+v, %v", progress, err)
	}
	store = &Store{root: root}
	step, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job, Attempt: 2}, input)
	if err != nil {
		t.Fatal(err)
	}
	result := step.Transcript
	if result == nil || first.Load() != 1 || second.Load() != 2 || len(result.Segments) != 4 ||
		result.Segments[0].StartMS != 1000 || result.Segments[3].StartMS < boundary {
		t.Fatalf("unexpected retries or merged transcript: %d %d %+v", first.Load(), second.Load(), result)
	}
	wantBounds := []int64{0, boundary, 0, sampleMillis(windows[0].ReadTo),
		boundary, input.DurationMS, sampleMillis(windows[1].ReadFrom), input.DurationMS}
	if !slices.Equal(step.WindowBoundsMS, wantBounds) {
		t.Fatalf("window receipt does not include the reused window and overlap: got %v, want %v", step.WindowBoundsMS, wantBounds)
	}
	oneSided, anchor, closing := result.Segments[1], result.Segments[2], result.Segments[3]
	if oneSided.Text != "只有后窗认出的发言。" || oneSided.StartMS != boundary-1800 || oneSided.EndMS != boundary-950 ||
		oneSided.Speaker == nil || closing.Speaker == nil || *oneSided.Speaker != *closing.Speaker {
		t.Fatalf("single-window utterance lost its source time or speaker during cache replay: %+v", result.Segments)
	}
	if anchor.Text != "核对边界发言。" || anchor.StartMS != boundary-600 || anchor.EndMS != boundary+500 ||
		anchor.Speaker == nil || *anchor.Speaker != *closing.Speaker {
		t.Fatalf("shared utterance lost its source time or speaker during cache replay: %+v", result.Segments)
	}
	corrupt := filepath.Join(destination, "."+windowCacheVersion+"-"+digest(job)[:24], "0001.json")
	if err := os.WriteFile(corrupt, []byte("partial cache"), 0600); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job, Attempt: 3}, input)
	if err != nil || recovered.Transcript == nil || first.Load() != 1 || second.Load() != 3 ||
		len(recovered.Transcript.Segments) != 4 || recovered.Transcript.Segments[1].Text != oneSided.Text {
		t.Fatalf("recovery should only recompute the corrupt window: %d %d %+v, %v", first.Load(), second.Load(), recovered, err)
	}
	if err := os.Remove(corrupt); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(corrupt, 0700); err != nil {
		t.Fatal(err)
	}
	failed, err := store.AnalyzeWindow(t.Context(), inference, tenant, recording.AnalysisRequest{JobID: job, Attempt: 4}, input)
	expectInferenceCode(t, err, recording.CodeAudioStorage)
	if failed.FailedWindow == nil || *failed.FailedWindow != 1 || first.Load() != 1 {
		t.Fatalf("expected failure on the second window after reusing the first: %+v", failed)
	}
	reused := logs.FilterMessage("recording_analysis_windows_reused").FilterField(zap.Int64("attempt", 4))
	if reused.FilterField(zap.Int("first_window", 0)).FilterField(zap.Int("last_window", 0)).Len() != 1 {
		t.Fatalf("expected the reused interval in the attempt: %+v", reused.All())
	}
	incident := logs.FilterMessage("recording_analysis_window_finished").FilterField(zap.Int64("attempt", 4))
	if incident.FilterField(zap.Int("window", 1)).FilterField(zap.String("phase", "write_result")).
		FilterField(zap.String("error_code", recording.CodeAudioStorage)).Len() != 1 {
		t.Fatalf("expected a structured second-window write failure: %+v", incident.All())
	}
	call := logs.FilterMessage("recording_inference_call_finished").FilterField(zap.Int64("attempt", 4))
	if call.FilterField(zap.String("analysis_job_id", job)).FilterField(zap.Int("window", 1)).
		FilterField(zap.Int("inference_attempt", 1)).Len() != 1 {
		t.Fatalf("expected the inference call to identify the same analysis window: %+v", call.All())
	}
}
