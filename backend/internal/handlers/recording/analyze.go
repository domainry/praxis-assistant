package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type AnalyzeCapabilities interface {
	LoadAnalysis(context.Context, recording.AnalysisRequest) (recording.AnalysisInput, error)
	Transcribe(context.Context, recording.AnalysisRequest, recording.AnalysisInput) (recording.AnalysisStep, error)
	FinishAnalysis(context.Context, recording.AnalysisRequest, recording.AnalysisOutcome, recording.AnalysisStep) (recording.AnalysisOutcome, error)
}

func Analyze(ctx context.Context, caps AnalyzeCapabilities, request recording.AnalysisRequest) (recording.AnalysisOutcome, error) {
	input, err := caps.LoadAnalysis(ctx, request)
	if err != nil {
		return recording.AnalysisOutcome{}, err
	}
	if !input.Matches(request) {
		return recording.AnalysisOutcome{Status: input.Status}, nil
	}
	if request.Begin {
		// Commit the running state and the first window together before
		// acquiring audio or waiting on the model.
		return caps.FinishAnalysis(ctx, request, recording.AnalysisOutcome{Status: recording.Running}, recording.AnalysisStep{})
	}
	step, err := caps.Transcribe(ctx, request, input)
	if ctx.Err() != nil {
		return recording.AnalysisOutcome{}, ctx.Err()
	}
	outcome := recording.AnalysisOutcome{Status: recording.Succeeded}
	if err != nil {
		outcome = recording.FailedAnalysis(err)
	} else if step.Transcript == nil {
		outcome.Status = recording.Running
	}
	return caps.FinishAnalysis(ctx, request, outcome, step)
}
