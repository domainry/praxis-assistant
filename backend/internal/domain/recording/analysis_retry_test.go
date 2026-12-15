package recording

import (
	"errors"
	"testing"
	"time"
)

func TestRetryRejectsActiveAndStaleRequestsAndFencesEarlierWindows(t *testing.T) {
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	current := AnalysisState{Status: Running, Attempt: 1, Worker: "worker-a", UpdatedAt: now.Add(-time.Minute)}
	if _, err := current.Requeue(1, "worker-a", now); !errors.Is(err, ErrAnalysisNotRetryable) {
		t.Fatalf("current worker should retain the active attempt: %v", err)
	}
	next, err := current.Requeue(1, "worker-b", now)
	if err != nil || next.Status != Queued || next.Attempt != 2 || next.Worker != "worker-b" {
		t.Fatalf("unexpected interrupted-attempt recovery: %+v, %v", next, err)
	}
	if _, err := next.Requeue(1, "worker-b", now); !errors.Is(err, ErrAnalysisNotRetryable) {
		t.Fatalf("outdated request was accepted: %v", err)
	}
	input := AnalysisInput{Status: next.Status, Attempts: next.Attempt}
	if input.Matches(AnalysisRequest{Attempt: 1, Window: 4}) || !input.Matches(AnalysisRequest{Attempt: 2, Window: 0}) {
		t.Fatal("older window can affect the newer attempt")
	}
}

func TestFailedOrStalledAnalysisCanBeRetriedButSucceededCannot(t *testing.T) {
	now := time.Now()
	stale := now.Add(-analysisRetryGrace)
	for _, sample := range []struct {
		state    AnalysisState
		canRetry bool
	}{
		{AnalysisState{Status: Queued, Worker: "worker-a", UpdatedAt: stale}, true},
		{AnalysisState{Status: Running, Worker: "worker-a", UpdatedAt: stale.Add(time.Second)}, false},
		{AnalysisState{Status: Failed}, true},
		{AnalysisState{Status: Succeeded, Worker: "previous-worker", UpdatedAt: stale}, false},
	} {
		if result := sample.state.CanRetry("worker-a", now); result != sample.canRetry {
			t.Errorf("state %+v: CanRetry() = %t, want %t", sample.state, result, sample.canRetry)
		}
	}
}
