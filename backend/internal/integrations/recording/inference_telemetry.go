package recording

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-foundation/telemetry"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/observability"
)

const (
	inferenceTracer        = "recorder.inference"
	transcribeOperation    = inferenceTracer + ".transcribe"
	voiceprintOperation    = inferenceTracer + ".voiceprint"
	voiceMatchOperation    = inferenceTracer + ".voice_match"
	inferenceJobHeader     = "X-Job-ID"
	inferenceCallHeader    = "X-Inference-Call-ID"
	recordingSessionHeader = "X-Recording-Session-ID"
)

type inferenceRecordingKey struct{}

func withInferenceRecording(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, inferenceRecordingKey{}, id)
}

func (i *Inference) newRequest(ctx context.Context, operation, url, job, contentType string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(telemetry.WithHTTPClientOperation(ctx, operation), http.MethodPost, url, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json")
	request.Header.Set(inferenceJobHeader, digest("recorder-inference-job", job)[:32])
	request.Header.Set(inferenceCallHeader, rand.Text())
	if id, _ := ctx.Value(inferenceRecordingKey{}).(string); id != "" {
		request.Header.Set(recordingSessionHeader, digest("recorder-log-session-v1", id)[:32])
	}
	if request.Header.Get("traceparent") == "" {
		if tc, ok := observability.HTTPTraceFromContext(ctx); ok && len(tc.TraceID) == 32 && len(tc.SpanID) == 16 {
			request.Header.Set("traceparent", "00-"+tc.TraceID+"-"+tc.SpanID+"-01")
		}
	}
	if i.token != "" {
		request.Header.Set("Authorization", "Bearer "+i.token)
	}
	return request, nil
}

func inferenceCallFinished(request *http.Request, operation, job string, started time.Time, err error) {
	fields := []zap.Field{
		zap.String("operation", operation), zap.String("job_id", job),
		zap.String("inference_job_id", request.Header.Get(inferenceJobHeader)),
		zap.String("inference_call_id", request.Header.Get(inferenceCallHeader)),
		zap.Int64("duration_ms", time.Since(started).Milliseconds()),
	}
	if id, _ := request.Context().Value(inferenceRecordingKey{}).(string); id != "" {
		fields = append(fields, zap.String("recording_id", id), zap.String("recording_session_id", request.Header.Get(recordingSessionHeader)))
	}
	if window, ok := request.Context().Value(inferenceWindowKey{}).(inferenceWindow); ok {
		fields = append(fields, window.fields()...)
		fields = append(fields, zap.Int("inference_attempt", window.try))
	}
	logger := logging.FromContext(request.Context())
	if err == nil {
		logger.Info("recording_inference_call_finished", append(fields, zap.String("outcome", "success"))...)
		return
	}
	failure := recording.InferenceFailureNotice(err)
	outcome := "failed"
	switch failure.Code {
	case recording.CodeInferenceCancelled:
		outcome = "cancelled"
	case recording.CodeNoSpeech, recording.VoiceSampleQuality, recording.VoiceSampleOverlap, recording.VoiceSampleTurn:
		outcome = "no_result"
	}
	logger.Info("recording_inference_call_finished", append(fields,
		zap.String("outcome", outcome), zap.String("error_code", failure.Code),
	)...)
}
