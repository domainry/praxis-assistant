package recording

import (
	"context"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type analyzeStartProbe struct {
	input      recording.AnalysisInput
	inferences int
	writes     int
	nextWindow int
}

func (p *analyzeStartProbe) LoadAnalysis(context.Context, recording.AnalysisRequest) (recording.AnalysisInput, error) {
	return p.input, nil
}

func (p *analyzeStartProbe) Transcribe(_ context.Context, request recording.AnalysisRequest, _ recording.AnalysisInput) (recording.AnalysisStep, error) {
	p.inferences++
	return recording.AnalysisStep{NextWindow: request.Window + 1}, nil
}

func (p *analyzeStartProbe) FinishAnalysis(_ context.Context, _ recording.AnalysisRequest, status recording.AnalysisOutcome, step recording.AnalysisStep) (recording.AnalysisOutcome, error) {
	p.writes++
	p.nextWindow = step.NextWindow
	return status, nil
}

func TestBeginAnalysisStagesRunningAndFirstWindowBeforeInference(t *testing.T) {
	probe := &analyzeStartProbe{input: recording.AnalysisInput{Status: recording.Queued, Attempts: 4}}
	request := recording.AnalysisRequest{JobID: "job-a", Attempt: 4, Begin: true}
	status, err := Analyze(t.Context(), probe, request)
	if err != nil || status.Status != recording.Running || probe.writes != 1 || probe.inferences != 0 || probe.nextWindow != 0 {
		t.Fatalf("begin must stage running and window zero, got %+v, %v, %+v", status, err, probe)
	}

	probe.input.Status = recording.Running
	status, err = Analyze(t.Context(), probe, request)
	if err != nil || status.Status != recording.Running || probe.writes != 1 || probe.inferences != 0 {
		t.Fatalf("replayed begin must leave the active attempt alone, got %+v, %v, %+v", status, err, probe)
	}

	request.Begin = false
	status, err = Analyze(t.Context(), probe, request)
	if err != nil || status.Status != recording.Running || probe.writes != 2 || probe.inferences != 1 || probe.nextWindow != 1 {
		t.Fatalf("first actual window must infer and schedule the next, got %+v, %v, %+v", status, err, probe)
	}
}

func TestStaleBeginDoesNotStartTheNewAttempt(t *testing.T) {
	probe := &analyzeStartProbe{input: recording.AnalysisInput{Status: recording.Queued, Attempts: 5}}
	status, err := Analyze(t.Context(), probe, recording.AnalysisRequest{JobID: "job-a", Attempt: 4, Begin: true})
	if err != nil || status.Status != recording.Queued || probe.writes != 0 || probe.inferences != 0 {
		t.Fatalf("old attempt touched the retry, got %+v, %v, %+v", status, err, probe)
	}
}
