package recording

import (
	"context"
	"log/slog"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/observability"
)

type RetryAnalysisCapabilities interface {
	LoadState(context.Context) (recording.AnalysisState, error)
	QueueRetry(context.Context, recording.AnalysisState) error
}

func RetryAnalysis(ctx context.Context, caps RetryAnalysisCapabilities, request recording.RetryAnalysisRequest, worker string, now time.Time) (recording.AnalysisOutcome, error) {
	started := time.Now()
	current, err := caps.LoadState(ctx)
	if err != nil {
		observability.LogBizEvent(ctx, nil, slog.LevelError, "praxis-assistant", "recording.retry.failed", map[string]any{
			"worker":      worker,
			"attempt":     request.ExpectedAttempt,
			"stage":       "load_state",
			"error_code":  err.Error(),
			"duration_ms": time.Since(started).Milliseconds(),
			"retryable":   true,
		})
		return recording.AnalysisOutcome{}, err
	}
	next, err := current.Requeue(request.ExpectedAttempt, worker, now)
	if err != nil {
		observability.LogBizEvent(ctx, nil, slog.LevelWarn, "praxis-assistant", "recording.retry.failed", map[string]any{
			"worker":      worker,
			"attempt":     request.ExpectedAttempt,
			"status":      string(current.Status),
			"stage":       "requeue_transition",
			"error_code":  err.Error(),
			"duration_ms": time.Since(started).Milliseconds(),
			"retryable":   false,
		})
		return recording.AnalysisOutcome{}, err
	}
	if err := caps.QueueRetry(ctx, next); err != nil {
		observability.LogBizEvent(ctx, nil, slog.LevelError, "praxis-assistant", "recording.retry.failed", map[string]any{
			"worker":      worker,
			"attempt":     request.ExpectedAttempt,
			"status":      string(next.Status),
			"stage":       "queue_retry",
			"error_code":  err.Error(),
			"duration_ms": time.Since(started).Milliseconds(),
			"retryable":   true,
		})
		return recording.AnalysisOutcome{}, err
	}
	observability.LogBizEvent(ctx, nil, slog.LevelInfo, "praxis-assistant", "recording.retry.enqueued", map[string]any{
		"worker":      worker,
		"attempt":     request.ExpectedAttempt,
		"status":      string(next.Status),
		"duration_ms": time.Since(started).Milliseconds(),
	})
	return recording.AnalysisOutcome{Status: next.Status}, nil
}
