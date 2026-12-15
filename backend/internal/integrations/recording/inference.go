package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/telemetry"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const (
	maxTranscriptResponse = 16 << 20
	inferenceURL          = "http://127.0.0.1:8000"
	inferenceAttemptLimit = 3
	// Match the CPU model start period in deploy/inference.compose.yml.
	inferenceStartupWait  = 90 * time.Second
	inferenceHealthPeriod = 2 * time.Second
)

type Inference struct {
	endpoint     string
	token        string
	client       *http.Client
	matchProfile *recording.VoiceMatchProfile
	speechSlot   chan struct{}
}

func InferenceFromEnvironment() (*Inference, error) {
	raw := strings.TrimSpace(os.Getenv("RECORDER_INFERENCE_URL"))
	if raw == "" {
		raw = inferenceURL
	}
	token, err := inferenceTokenFromEnvironment()
	if err != nil {
		return nil, err
	}
	inference, err := newInference(raw, token)
	if err != nil {
		return nil, err
	}
	inference.matchProfile, err = matchProfileFromEnvironment()
	return inference, err
}

func inferenceTokenFromEnvironment() (string, error) {
	token := strings.TrimSpace(os.Getenv("RECORDER_INFERENCE_TOKEN"))
	path := strings.TrimSpace(os.Getenv("RECORDER_INFERENCE_TOKEN_FILE"))
	if path == "" {
		return token, nil
	}
	if token != "" {
		return "", errors.New("configure either RECORDER_INFERENCE_TOKEN or RECORDER_INFERENCE_TOKEN_FILE")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("cannot read RECORDER_INFERENCE_TOKEN_FILE")
	}
	token = strings.TrimSpace(string(data))
	clear(data)
	if token == "" {
		return "", errors.New("RECORDER_INFERENCE_TOKEN_FILE is empty")
	}
	return token, nil
}

func newInference(baseURL, token string) (*Inference, error) {
	endpoint, err := url.Parse(baseURL)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.User != nil || endpoint.Fragment != "" || endpoint.RawQuery != "" || endpoint.ForceQuery ||
		(endpoint.Path != "" && endpoint.Path != "/") {
		return nil, fmt.Errorf("RECORDER_INFERENCE_URL must be an HTTP(S) service origin")
	}
	if strings.ContainsAny(token, "\r\n") {
		return nil, fmt.Errorf("RECORDER_INFERENCE_TOKEN must not contain a line break")
	}
	endpoint.Path = "/v1/transcribe"
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := telemetry.InstrumentHTTPClientWithOptions(&http.Client{
		Transport:     transport,
		Timeout:       20 * time.Minute,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}, inferenceTracer, telemetry.HTTPClientInstrumentationOptions{DisableDiagnosticContent: true})
	return &Inference{endpoint: endpoint.String(), token: token, client: client, speechSlot: make(chan struct{}, 1)}, nil
}

// Finishing a recording must not spend its final-analysis retries on its
// own preview. Only the model call waits, never the recording save.
func (i *Inference) Transcribe(ctx context.Context, jobID string, audio io.Reader, bytes, durationMS int64) (recording.Transcript, error) {
	if i.speechSlot != nil {
		select {
		case i.speechSlot <- struct{}{}:
			defer func() { <-i.speechSlot }()
		case <-ctx.Done():
			return recording.Transcript{}, ctx.Err()
		}
	}
	return i.transcribe(ctx, jobID, audio, bytes, durationMS)
}

func (i *Inference) PreviewSpeech(ctx context.Context, jobID string, audio io.Reader, bytes, durationMS int64) (recording.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return recording.Transcript{}, err
	}
	select {
	case i.speechSlot <- struct{}{}:
		defer func() { <-i.speechSlot }()
	default:
		return recording.Transcript{}, inferenceFailure(recording.CodeInferenceBusy, "语音模型正在处理整场录音。")
	}
	// The Python model finishes work already accepted even when its HTTP client
	// disconnects. Observe that completion before handing the slot to final ASR.
	call, stop := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer stop()
	return i.transcribe(call, jobID, audio, bytes, durationMS)
}

func (i *Inference) transcribe(ctx context.Context, jobID string, audio io.Reader, bytes, durationMS int64) (_ recording.Transcript, err error) {
	if audio == nil || bytes <= 44 || bytes > recording.MaxDurationMS*recording.PCMBytesPerSecond/1000+4096 ||
		durationMS < 1 || durationMS > recording.MaxDurationMS {
		return recording.Transcript{}, inferenceFailure(recording.CodeInvalidAudio, "推理所需的标准音频无效。")
	}
	request, err := i.newRequest(ctx, transcribeOperation, i.endpoint, jobID, recording.AudioMIME, io.NopCloser(audio))
	if err != nil {
		return recording.Transcript{}, err
	}
	request.ContentLength = bytes
	if window, ok := ctx.Value(inferenceWindowKey{}).(inferenceWindow); ok {
		request.Header.Set("X-Recording-Duration-MS", strconv.FormatInt(window.recordingMS, 10))
	}
	started := time.Now()
	defer func() { inferenceCallFinished(request, transcribeOperation, jobID, started, err) }()
	response, err := i.sendAudioRequest(request, http.StatusUnprocessableEntity)
	if err != nil {
		return recording.Transcript{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnprocessableEntity {
		return decodeTranscriptionFailure(response.Body, durationMS)
	}
	return decodeTranscript(response.Body, durationMS, false)
}

func (i *Inference) sendAudioRequest(request *http.Request, acceptedStatus ...int) (*http.Response, error) {
	response, err := i.client.Do(request)
	if err != nil {
		var urlErr *url.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &urlErr) && urlErr.Timeout()) {
			return nil, inferenceFailure(recording.CodeInferenceTimeout, "语音推理超时，可以重试。")
		}
		if err := request.Context().Err(); err != nil {
			return nil, err
		}
		return nil, inferenceFailure(recording.CodeInferenceUnavailable, "暂时无法连接语音推理服务。")
	}
	if response.StatusCode != http.StatusOK && !slices.Contains(acceptedStatus, response.StatusCode) {
		defer response.Body.Close()
		return nil, decodeInferenceFailure(response.StatusCode, response.Body)
	}
	return response, nil
}

type inferenceResult struct {
	Version       int    `json:"version"`
	Model         string `json:"model"`
	ModelRevision string `json:"model_revision"`
	ProcessingMS  *int64 `json:"processing_ms"`
	Parameters    struct {
		Components struct {
			ASR         []string `json:"model"`
			VAD         []string `json:"vad_model"`
			Punctuation []string `json:"punc_model"`
			Speaker     []string `json:"spk_model"`
		} `json:"components"`
		SpeakerClustering string `json:"speaker_clustering"`
		BatchSeconds      int64  `json:"batch_size_s"`
		SentenceTimestamp bool   `json:"sentence_timestamp"`
		ReturnSpeaker     bool   `json:"return_spk_res"`
	} `json:"parameters"`
	Segments []struct {
		StartMS    *int64   `json:"start_ms"`
		EndMS      *int64   `json:"end_ms"`
		Text       string   `json:"text"`
		Speaker    *string  `json:"speaker_local_id"`
		Confidence *float64 `json:"confidence"`
	} `json:"segments"`
}

func decodeTranscript(body io.Reader, durationMS int64, silent bool) (recording.Transcript, error) {
	var decoded inferenceResult
	data, err := io.ReadAll(io.LimitReader(body, maxTranscriptResponse+1))
	if err != nil || len(data) > maxTranscriptResponse || json.Unmarshal(data, &decoded) != nil ||
		decoded.Version != 1 || decoded.ProcessingMS == nil || decoded.Segments == nil ||
		(len(decoded.Segments) == 0) != silent || len(decoded.Segments) > recording.MaxWindowSegments {
		return recording.Transcript{}, invalidTranscript()
	}
	model := recording.ModelSnapshot{ID: decoded.Model, Revision: decoded.ModelRevision}
	parameters := decoded.Parameters
	if snapshot(parameters.Components.ASR) != model {
		return recording.Transcript{}, invalidTranscript()
	}
	transcript := recording.Transcript{
		Model: model, ProcessingMS: *decoded.ProcessingMS,
		Configuration: recording.TranscriptConfiguration{
			VAD: snapshot(parameters.Components.VAD), Punctuation: snapshot(parameters.Components.Punctuation),
			Speaker: snapshot(parameters.Components.Speaker), SpeakerClustering: parameters.SpeakerClustering,
			BatchSeconds: parameters.BatchSeconds, SentenceTimestamp: parameters.SentenceTimestamp, ReturnSpeaker: parameters.ReturnSpeaker,
		},
		Segments: make([]recording.SpeechSegment, 0, len(decoded.Segments)),
	}
	for _, segment := range decoded.Segments {
		if segment.StartMS == nil || segment.EndMS == nil {
			return recording.Transcript{}, invalidTranscript()
		}
		transcript.Segments = append(transcript.Segments, recording.SpeechSegment{
			StartMS: *segment.StartMS, EndMS: *segment.EndMS, Text: segment.Text, Speaker: segment.Speaker, Confidence: segment.Confidence,
		})
	}
	if err := transcript.PrepareWindow(durationMS); err != nil {
		return recording.Transcript{}, invalidTranscript()
	}
	return transcript, nil
}

func decodeTranscriptionFailure(body io.Reader, durationMS int64) (recording.Transcript, error) {
	var failure struct {
		Code    string          `json:"code"`
		Receipt json.RawMessage `json:"receipt"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 4096)).Decode(&failure); err != nil {
		return recording.Transcript{}, invalidTranscript()
	}
	status := http.StatusUnprocessableEntity
	if failure.Code != "no_speech" {
		return recording.Transcript{}, inferenceResponseFailure(status, failure.Code)
	}
	result, err := decodeTranscript(bytes.NewReader(failure.Receipt), durationMS, true)
	if err != nil {
		return recording.Transcript{}, err
	}
	return result, inferenceResponseFailure(status, failure.Code)
}

func snapshot(value []string) recording.ModelSnapshot {
	if len(value) != 2 {
		return recording.ModelSnapshot{}
	}
	return recording.ModelSnapshot{ID: value[0], Revision: value[1]}
}

func invalidTranscript() error {
	return inferenceFailure(recording.CodeInvalidTranscript, recording.ErrInvalidTranscript.Error())
}

func inferenceFailure(code, message string) error {
	return &recording.InferenceFailure{Code: code, Message: message}
}

func waitInferenceRetry(ctx context.Context, attempt int, err error) error {
	var failure *recording.InferenceFailure
	if attempt >= inferenceAttemptLimit || !errors.As(err, &failure) ||
		(failure.Code != recording.CodeInferenceBusy && failure.Code != recording.CodeInferenceUnavailable) {
		return err
	}
	timer := time.NewTimer(time.Duration(attempt) * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return ctx.Err()
}

func (i *Inference) waitForRetry(ctx context.Context, attempt int, cause error, waitedForStartup *bool) error {
	var failure *recording.InferenceFailure
	if !errors.As(cause, &failure) || failure.Code != recording.CodeInferenceLoading {
		return waitInferenceRetry(ctx, attempt, cause)
	}
	if *waitedForStartup {
		return cause
	}
	*waitedForStartup = true
	// Poll readiness during a single bounded startup window. The retry reuses
	// the original audio range, and no further WAVs are sent while waiting.
	startup, cancel := context.WithTimeout(ctx, inferenceStartupWait)
	defer cancel()
	ticker := time.NewTicker(inferenceHealthPeriod)
	defer ticker.Stop()
	for {
		switch i.modelReadiness(startup) {
		case "ok":
			return ctx.Err()
		case "unavailable":
			notice := recording.PublicFailure(recording.CodeInferenceUnavailable)
			return &notice
		}
		select {
		case <-startup.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return cause
		case <-ticker.C:
		}
	}
}

func (i *Inference) modelReadiness(ctx context.Context) string {
	probe, cancel := context.WithTimeout(ctx, inferenceHealthPeriod)
	defer cancel()
	address := strings.TrimSuffix(i.endpoint, "/v1/transcribe") + "/healthz"
	request, err := http.NewRequestWithContext(probe, http.MethodGet, address, nil)
	if err != nil {
		return ""
	}
	if i.token != "" {
		request.Header.Set("Authorization", "Bearer "+i.token)
	}
	response, err := i.client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	var result struct {
		Status string `json:"status"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result) != nil {
		return ""
	}
	if (response.StatusCode == http.StatusOK && result.Status == "ok") ||
		(response.StatusCode == http.StatusServiceUnavailable && result.Status == "unavailable") {
		return result.Status
	}
	return ""
}

func decodeInferenceFailure(status int, body io.Reader) error {
	if err := inferenceAuthFailure(status); err != nil {
		return err
	}
	var failure struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(body, 4096)).Decode(&failure)
	return inferenceResponseFailure(status, failure.Code)
}

func inferenceResponseFailure(status int, code string) error {
	switch {
	case status == http.StatusConflict && code == "analysis_configuration_changed":
		notice := recording.PublicFailure(recording.CodeAnalysisConfigurationChanged)
		return &notice
	case status == http.StatusUnprocessableEntity && code == "invalid_alignment_segments":
		return invalidTranscript()
	case status == http.StatusUnprocessableEntity && code == "no_speech":
		return inferenceFailure(recording.CodeNoSpeech, "录音中没有检测到可转录的语音。")
	case status == http.StatusUnprocessableEntity && code == "invalid_wav":
		return inferenceFailure(recording.CodeInvalidAudio, "标准音频损坏，无法转录。")
	case (status == http.StatusUnprocessableEntity && code == "invalid_duration") || status == http.StatusRequestEntityTooLarge:
		return inferenceFailure(recording.CodeAudioTooLong, "录音为空或超过推理时长上限。")
	case status == http.StatusServiceUnavailable && code == "model_busy":
		return inferenceFailure(recording.CodeInferenceBusy, "语音推理正在处理其他录音，请稍后重试。")
	case status == http.StatusServiceUnavailable && code == "model_loading":
		notice := recording.PublicFailure(recording.CodeInferenceLoading)
		return &notice
	case status == http.StatusServiceUnavailable && code == "voice_overlap_unavailable":
		notice := recording.PublicFailure(recording.CodeVoiceOverlapUnavailable)
		return &notice
	case status == http.StatusServiceUnavailable && code == "overlap_review_unavailable":
		notice := recording.PublicFailure(recording.CodeOverlapReviewUnavailable)
		return &notice
	case status == http.StatusServiceUnavailable:
		return inferenceFailure(recording.CodeInferenceUnavailable, "语音推理服务暂时不可用。")
	case status == http.StatusBadGateway && code == "speaker_diarization_failed":
		notice := recording.PublicFailure(recording.CodeSpeakerDiarizationFailed)
		return &notice
	case status == http.StatusBadGateway && (code == "invalid_timestamps" || code == "missing_timestamps" || code == "invalid_model_result"):
		return invalidTranscript()
	default:
		return inferenceFailure(recording.CodeInferenceFailed, "语音推理失败，可以重试。")
	}
}

func inferenceAuthFailure(status int) error {
	if status != http.StatusUnauthorized && status != http.StatusForbidden {
		return nil
	}
	failure := recording.PublicFailure(recording.CodeInferenceAuth)
	return &failure
}
