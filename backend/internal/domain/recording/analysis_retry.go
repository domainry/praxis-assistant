package recording

import (
	"errors"
	"time"
)

const (
	RetryAnalysis            = "recording.retry_analysis"
	RetryAnalysisAudit       = "recorder.recording_analysis_requeued"
	RetryAnalysisRevision    = "5"
	FieldAnalysisWorker      = "analysis_worker"
	FieldAnalysisUpdatedAt   = "analysis_updated_at"
	CodeAnalysisNotRetryable = "recorder.analysis_not_retryable"
)

const analysisRetryGrace = 30 * time.Minute

var ErrAnalysisNotRetryable = errors.New("转录状态已变化，请刷新后重试。")

type AnalysisState struct {
	Status    Status
	Attempt   int64
	Worker    string
	UpdatedAt time.Time
}

type workerID string

func (id workerID) replacedBy(worker string) bool {
	return id != "" && worker != "" && string(id) != worker
}

func (s AnalysisState) stalled(now time.Time) bool {
	return !s.UpdatedAt.IsZero() && now.Sub(s.UpdatedAt) >= analysisRetryGrace
}

func (s AnalysisState) CanRetry(worker string, now time.Time) bool {
	switch s.Status {
	case Failed:
		return true
	case Queued, Running:
		return workerID(s.Worker).replacedBy(worker) || s.stalled(now)
	default:
		return false
	}
}

func (s AnalysisState) Requeue(expected int64, worker string, now time.Time) (AnalysisState, error) {
	if s.Attempt != expected || !s.CanRetry(worker, now) {
		return AnalysisState{}, ErrAnalysisNotRetryable
	}
	return AnalysisState{Status: Queued, Attempt: s.Attempt + 1, Worker: worker, UpdatedAt: now}, nil
}
