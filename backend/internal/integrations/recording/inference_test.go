package recording

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/domainry/domainry-foundation/telemetry"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const sampleTranscript = `{
  "version":1, "model":"asr", "model_revision":"v1", "processing_ms":170,
  "parameters":{"components":{"model":["asr","v1"],"vad_model":["vad","v1"],"punc_model":["punc","v1"],"spk_model":["speaker","v1"]},
  "speaker_clustering":"spectral","batch_size_s":60,"sentence_timestamp":true,"return_spk_res":true},
  "segments":[{"start_ms":1200,"end_ms":2000,"text":"第二句。","speaker_local_id":"1","confidence":0.8},
  {"start_ms":0,"end_ms":900,"text":"第一句。","speaker_local_id":"0","confidence":null}]
}`

const silentReceipt = `{
  "version":1, "model":"asr", "model_revision":"v1", "processing_ms":53,
  "parameters":{"components":{"model":["asr","v1"],"vad_model":["vad","v1"],"punc_model":["punc","v1"],"spk_model":["speaker","v1"]},
  "speaker_clustering":"spectral","batch_size_s":60,"sentence_timestamp":true,"return_spk_res":true},
  "segments":[]
}`

func TestVoiceReviewUsesAnonymousGroupsAndDistinctRecordings(t *testing.T) {
	refs := []recording.VoiceMatchReference{
		{ContactID: "a", RecordingID: "first", QualityRevision: "v"},
		{ContactID: "b", RecordingID: "first", QualityRevision: "v"},
		{ContactID: "a", RecordingID: "second", QualityRevision: "v"},
		{ContactID: "b", RecordingID: "third", QualityRevision: "v"},
	}
	if !slices.Equal(reviewGroups(refs, "v"), []int{0, 1, 0, 1}) || reviewGroups(refs[:3], "v") != nil || reviewGroups(refs, "other") != nil {
		t.Fatal("review grouping mixed people, sources or quality versions")
	}
	refs[2].RecordingID = "first"
	if reviewGroups(refs, "v") != nil {
		t.Fatal("multiple utterances from one recording cannot stand in for independent sources")
	}
}

func TestSilentTranscriptionRequiresAValidQuietWindowReceipt(t *testing.T) {
	for _, test := range []struct{ name, body, code string }{
		{"valid silence", `{"code":"no_speech","receipt":` + silentReceipt + `}`, recording.CodeNoSpeech},
		{"unversioned silence", `{"code":"no_speech"}`, recording.CodeInvalidTranscript},
		{"silence with speech", `{"code":"no_speech","receipt":` + sampleTranscript + `}`, recording.CodeInvalidTranscript},
		{"bad WAV", `{"code":"invalid_wav"}`, recording.CodeInvalidAudio},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := decodeTranscriptionFailure(strings.NewReader(test.body), 2000)
			expectInferenceCode(t, err, test.code)
			if test.code == recording.CodeNoSpeech && (result.Model.ID != "asr" ||
				result.Configuration.VAD.Revision != "v1" || result.ProcessingMS != 53 || len(result.Segments) != 0) {
				t.Fatalf("silent window lost its configuration: %+v", result)
			}
		})
	}
}

func TestInferenceRetryStopsOnCancellationAndTerminalFailures(t *testing.T) {
	busy := inferenceFailure(recording.CodeInferenceBusy, "busy")
	if err := waitInferenceRetry(t.Context(), inferenceAttemptLimit, busy); err != busy {
		t.Fatalf("expected final busy response, got %v", err)
	}
	unauthorized := inferenceAuthFailure(http.StatusUnauthorized)
	if err := waitInferenceRetry(t.Context(), 1, unauthorized); err != unauthorized {
		t.Fatalf("authentication failure was retried: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := waitInferenceRetry(ctx, 1, busy); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled retry should stop, got %v", err)
	}
}

func TestTranscriptionWaitsForStartupBeforeResendingTheWindow(t *testing.T) {
	const samples = 2 * recording.PCMSampleRate
	pcm := pcmRecording{source: bytes.NewReader(make([]byte, samples*recording.PCMBytesPerSample)), samples: samples}
	var posts, polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"status":"loading"}`)
				return
			}
			_, _ = io.WriteString(w, `{"status":"ok"}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/transcribe" || err != nil || len(body) != samples*recording.PCMBytesPerSample+recording.WAVHeaderBytes {
			t.Errorf("unexpected transcription request %s, %d bytes, %v", r.URL.Path, len(body), err)
		}
		if posts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"code":"model_loading"}`)
			return
		}
		if polls.Load() < 2 {
			t.Error("sent audio again before the model was ready")
		}
		_, _ = io.WriteString(w, sampleTranscript)
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	window := inferenceWindow{window: analysisWindow{LastSample: samples, ReadTo: samples}}
	result, err := pcm.transcribeWindow(t.Context(), inference, window)
	if err != nil || result.Transcript == nil || posts.Load() != 2 {
		t.Fatalf("expected one resend and a completed window, got %d posts and %v", posts.Load(), err)
	}
}

type startupHealthTransport struct{ readyAt time.Time }

func (s startupHealthTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.Path != "/healthz" {
		return nil, errors.New("unexpected audio request during startup")
	}
	status, body := http.StatusServiceUnavailable, `{"status":"loading"}`
	if !time.Now().Before(s.readyAt) {
		status, body = http.StatusOK, `{"status":"ok"}`
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestStartupWaitCoversColdCPUModelLoadAndRemainsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		loading := inferenceFailure(recording.CodeInferenceLoading, "loading")
		for _, test := range []struct {
			readyAfter, expectedWait time.Duration
			wantErr                  error
		}{
			{55 * time.Second, 56 * time.Second, nil},
			{2 * time.Minute, 90 * time.Second, loading},
		} {
			start := time.Now()
			client := &http.Client{Transport: startupHealthTransport{readyAt: start.Add(test.readyAfter)}}
			inference := &Inference{endpoint: inferenceURL + "/v1/transcribe", client: client}
			waited := false
			err := inference.waitForRetry(t.Context(), 1, loading, &waited)
			if err != test.wantErr || time.Since(start) != test.expectedWait || !waited {
				t.Fatalf("startup after %s waited %s, got %v", test.readyAfter, time.Since(start), err)
			}
		}
	})
}

func TestStartupWaitStopsOnPermanentFailureOrCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"status":"unavailable"}`)
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	loading := inferenceFailure(recording.CodeInferenceLoading, "loading")
	waited := false
	expectInferenceCode(t, inference.waitForRetry(t.Context(), 1, loading, &waited), recording.CodeInferenceUnavailable)
	if err := inference.waitForRetry(t.Context(), 2, loading, &waited); err != loading {
		t.Fatalf("expected the original failure after using the startup wait, got %v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	waited = false
	if err := inference.waitForRetry(cancelled, 1, loading, &waited); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestInferencePostsWAVAndReturnsOrderedTranscript(t *testing.T) {
	audio := bytes.Repeat([]byte{123}, 80)
	callIDs := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/transcribe" || r.Header.Get("Content-Type") != recording.AudioMIME ||
			r.ContentLength != int64(len(audio)) || r.Header.Get("Authorization") != "Bearer test" ||
			r.Header.Get(inferenceJobHeader) != digest("recorder-inference-job", "recording-job")[:32] ||
			r.Header.Get(recordingSessionHeader) != digest("recorder-log-session-v1", "session")[:32] {
			t.Error("unexpected inference request")
		}
		callIDs <- r.Header.Get(inferenceCallHeader)
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(body, audio) {
			t.Error("inference did not receive the original WAV bytes")
		}
		_, _ = io.WriteString(w, sampleTranscript)
	}))
	defer server.Close()
	tokenPath := filepath.Join(t.TempDir(), "inference-token")
	if err := os.WriteFile(tokenPath, []byte("test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RECORDER_INFERENCE_URL", server.URL)
	t.Setenv("RECORDER_INFERENCE_TOKEN", "")
	t.Setenv("RECORDER_INFERENCE_TOKEN_FILE", tokenPath)
	t.Setenv("RECORDER_VOICE_MATCH_PROFILE_FILE", "")
	inference, err := InferenceFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := inference.client.Transport.(telemetry.HTTPTransport)
	if !ok || !transport.DisableDiagnosticContent {
		t.Fatal("inference request and response content must stay disabled in diagnostic logging")
	}
	ctx := withInferenceRecording(t.Context(), "session")
	result, err := inference.Transcribe(ctx, "recording-job", bytes.NewReader(audio), int64(len(audio)), 2000)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Segments) != 2 || result.Segments[0].Text != "第一句。" || result.Segments[0].Confidence != nil ||
		result.Segments[1].Speaker == nil || *result.Segments[1].Speaker != "1" || result.Configuration.Speaker.ID != "speaker" {
		t.Fatalf("unexpected transcript: %+v", result)
	}
	if _, err := inference.Transcribe(ctx, "recording-job", bytes.NewReader(audio), int64(len(audio)), 2000); err != nil {
		t.Fatal(err)
	}
	first, second := <-callIDs, <-callIDs
	if len(first) != 26 || len(second) != 26 || first == second {
		t.Fatal("separate HTTP attempts must have distinct call IDs")
	}
}

func TestInferenceRejectsInvalidTokenFileConfiguration(t *testing.T) {
	for _, check := range []struct {
		name, token, content, reason string
		write                        bool
	}{
		{name: "conflicting inputs", token: "secret-input", reason: "configure either"},
		{name: "unreadable file", reason: "cannot read"},
		{name: "empty file", content: "\n", reason: "is empty", write: true},
		{name: "multiple lines", content: "secret-input\nsecond line", reason: "line break", write: true},
	} {
		t.Run(check.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "private-token-file")
			if check.write {
				if err := os.WriteFile(path, []byte(check.content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("RECORDER_INFERENCE_TOKEN", check.token)
			t.Setenv("RECORDER_INFERENCE_TOKEN_FILE", path)
			_, err := InferenceFromEnvironment()
			if err == nil || !strings.Contains(err.Error(), check.reason) {
				t.Fatal("expected a deployment configuration error")
			}
			if strings.Contains(err.Error(), "private-token-file") || strings.Contains(err.Error(), "secret-input") {
				t.Fatal("deployment configuration error exposes private material")
			}
		})
	}
}

func TestInferenceRejectsMismatchedResponse(t *testing.T) {
	for name, payload := range map[string]string{
		"version":            strings.Replace(sampleTranscript, `"version":1`, `"version":2`, 1),
		"missing start":      strings.Replace(sampleTranscript, `"start_ms":0,`, "", 1),
		"beyond WAV":         strings.Replace(sampleTranscript, `"end_ms":2000`, `"end_ms":2001`, 1),
		"speaker identifier": strings.Replace(sampleTranscript, `"speaker_local_id":"0"`, `"speaker_local_id":"-1"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := decodeTranscript(strings.NewReader(payload), 2000, false)
			expectInferenceCode(t, err, recording.CodeInvalidTranscript)
		})
	}
}

func TestInferencePreservesStandaloneDiarizationFailure(t *testing.T) {
	err := decodeInferenceFailure(http.StatusBadGateway, strings.NewReader(`{"code":"speaker_diarization_failed","message":"private provider diagnostic"}`))
	expectInferenceCode(t, err, recording.CodeSpeakerDiarizationFailed)
	if got := recording.InferenceFailureNotice(err); got != recording.PublicFailure(recording.CodeSpeakerDiarizationFailed) ||
		strings.Contains(err.Error(), "private provider diagnostic") {
		t.Fatalf("unexpected public diarization failure: %+v", got)
	}
}

func TestVoiceInferencePreservesTimeoutCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/voice-match" {
			t.Error("only the comparison call should reach the service")
		}
		w.WriteHeader(http.StatusGatewayTimeout)
		_, _ = io.WriteString(w, "private upstream response")
	}))
	defer server.Close()
	inference, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = inference.compareVoice(t.Context(), "job", []float64{1}, [][]float64{{1}}, nil)
	expectInferenceCode(t, err, recording.CodeInferenceTimeout)
	if strings.Contains(err.Error(), "private upstream response") {
		t.Fatal("provider response leaked into the product error")
	}
	expired, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	_, err = inference.compareVoice(expired, "job", []float64{1}, [][]float64{{1}}, nil)
	expectInferenceCode(t, err, recording.CodeInferenceTimeout)
	_, err = inference.measureVoice(expired, "job", strings.NewReader(""), 0, 0, 1, false)
	expectInferenceCode(t, err, recording.CodeInferenceTimeout)
}

func TestInferenceAuthRejectionStopsAutomaticRetry(t *testing.T) {
	const samples = 2 * recording.PCMSampleRate
	const upstreamDetail = "private upstream response"
	audio := make([]byte, samples*recording.PCMBytesPerSample)
	pcm := pcmRecording{source: bytes.NewReader(audio), samples: samples}
	window := inferenceWindow{window: analysisWindow{LastSample: samples, ReadTo: samples}}
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var rejectedTranscriptions atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if r.Header.Get("Authorization") == "Bearer accepted" && r.URL.Path == "/v1/transcribe" {
					_, _ = io.WriteString(w, sampleTranscript)
					return
				}
				if r.URL.Path == "/v1/transcribe" {
					rejectedTranscriptions.Add(1)
				}
				http.Error(w, upstreamDetail, status)
			}))
			defer server.Close()
			client, err := newInference(server.URL, "rejected")
			if err != nil {
				t.Fatal(err)
			}
			_, transcribeErr := pcm.transcribeWindow(t.Context(), client, window)
			_, extractErr := client.measureVoice(t.Context(), "job", bytes.NewReader(audio), int64(len(audio)), 0, samples, false)
			_, matchErr := client.compareVoice(t.Context(), "job", []float64{1}, [][]float64{{1}}, nil)
			for _, failure := range []error{transcribeErr, extractErr, matchErr} {
				expectInferenceCode(t, failure, recording.CodeInferenceAuth)
				if strings.Contains(failure.Error(), upstreamDetail) {
					t.Fatal("provider response leaked into the product error")
				}
			}
			if count := rejectedTranscriptions.Load(); count != 1 {
				t.Fatalf("authentication rejection triggered %d transcription calls", count)
			}
			recovered, err := newInference(server.URL, "accepted")
			if err != nil {
				t.Fatal(err)
			}
			result, err := pcm.transcribeWindow(t.Context(), recovered, window)
			if err != nil || result.Transcript == nil || len(result.Transcript.Segments) != 2 {
				t.Fatalf("the original WAV could not be transcribed after repairing credentials: %v", err)
			}
		})
	}
}

func TestInferenceWithLocalFunASR(t *testing.T) {
	fixtureDirectory := os.Getenv("RECORDER_INFERENCE_SMOKE_AUDIO_DIR")
	if fixtureDirectory == "" {
		t.Skip("set RECORDER_INFERENCE_SMOKE_AUDIO_DIR to the directory containing single.wav and silence.wav")
	}
	client, err := InferenceFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	loadSample := func(path string) (*os.File, int64) {
		t.Helper()
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		info, err := file.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return file, info.Size()
	}
	speech, size := loadSample(filepath.Join(fixtureDirectory, "single.wav"))
	result, err := client.Transcribe(t.Context(), "smoke-speech", speech, size, 4524)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Segments) == 0 || result.Model.Revision == "" || result.Configuration.Speaker.Revision == "" {
		t.Fatal("FunASR did not return speech segments and pinned model versions")
	}
	silence, size := loadSample(filepath.Join(fixtureDirectory, "silence.wav"))
	_, err = client.Transcribe(t.Context(), "smoke-silence", silence, size, 2000)
	expectInferenceCode(t, err, recording.CodeNoSpeech)
}

func expectInferenceCode(t *testing.T, err error, code string) {
	t.Helper()
	var failure *recording.InferenceFailure
	if !errors.As(err, &failure) || failure.Code != code {
		t.Fatalf("expected inference error %s, got %v", code, err)
	}
}

func TestPreviewReleasesModelBeforeFinalAnalysis(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-time.After(3 * time.Second):
				t.Error("stuck preview")
			}
		}
		_, _ = io.WriteString(w, sampleTranscript)
	}))
	defer server.Close()
	i, err := newInference(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	preview, cancel := context.WithCancel(t.Context())
	defer cancel()
	payload := make([]byte, 96044)
	previewDone, finalDone := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := i.PreviewSpeech(preview, "temporary", bytes.NewReader(payload), int64(len(payload)), 3000)
		previewDone <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no model request")
	}
	cancel()
	_, err = i.PreviewSpeech(t.Context(), "skip-busy", bytes.NewReader(payload), int64(len(payload)), 3000)
	expectInferenceCode(t, err, recording.CodeInferenceBusy)
	go func() {
		_, err := i.Transcribe(t.Context(), "final", bytes.NewReader(payload), int64(len(payload)), 3000)
		finalDone <- err
	}()
	select {
	case err := <-finalDone:
		t.Fatalf("attempted final inference while model busy: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	if calls.Load() != 1 {
		t.Fatal("extra model calls")
	}
	close(release)
	if err := <-previewDone; err != nil {
		t.Fatal(err)
	}
	if err := <-finalDone; err != nil || calls.Load() != 2 {
		t.Fatal("missing final pass", err)
	}
}
