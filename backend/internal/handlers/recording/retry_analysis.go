package recording

import (
	"context"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type RetryAnalysisCapabilities interface {
	LoadState(context.Context) (recording.AnalysisState, error)
	QueueRetry(context.Context, recording.AnalysisState) error
}

func RetryAnalysis(ctx context.Context, caps RetryAnalysisCapabilities, request recording.RetryAnalysisRequest, worker string, now time.Time) (recording.AnalysisOutcome, error) {
	current, err := caps.LoadState(ctx)
	if err != nil {
		return recording.AnalysisOutcome{}, err
	}
	next, err := current.Requeue(request.ExpectedAttempt, worker, now)
	if err != nil {
		return recording.AnalysisOutcome{}, err
	}
	if err := caps.QueueRetry(ctx, next); err != nil {
		return recording.AnalysisOutcome{}, err
	}
	return recording.AnalysisOutcome{Status: next.Status}, nil
}
