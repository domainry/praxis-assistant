package recording

import (
	"context"
	"errors"
	"testing"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestQueueNoteGenerationResumesOnlyRecoverableAttempts(t *testing.T) {
	for _, test := range []struct {
		name    string
		worker  string
		failed  bool
		attempt int64
		resume  bool
		want    recording.NoteGenerationJob
	}{
		{name: "continues at saved batch", worker: "previous", attempt: 4, resume: true, want: recording.NoteGenerationJob{Attempt: 5, Batch: 2, Template: "lecture"}},
		{name: "continues failed job with a saved batch", failed: true, attempt: 4, resume: true, want: recording.NoteGenerationJob{Attempt: 5, Batch: 2, Template: "lecture"}},
		{name: "can start over after provider failure", failed: true, attempt: 4, want: recording.NoteGenerationJob{Attempt: 5, Template: "general"}},
		{name: "rejects active attempt", worker: "current", attempt: 4, resume: true},
		{name: "rejects stale command", worker: "previous", attempt: 3, resume: true},
		{name: "prevents replacing incomplete batches", worker: "previous", attempt: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			caps := &noteQueueFixture{current: recording.NoteGenerationState{
				Status: string(recording.Queued), Attempt: 4, NextBatch: 2, Template: "lecture", Worker: test.worker, RequestedAt: time.Now().UnixMilli(),
			}}
			if test.failed {
				caps.current.Status = string(recording.Failed)
			}
			state, err := QueueNoteGeneration(t.Context(), caps, recording.NoteGenerationRequest{
				Confirmed: true, ExpectedAttempt: test.attempt, Resume: test.resume,
			}, "current")
			if test.want.Attempt == 0 {
				if !errors.Is(err, recording.ErrNoteConflict) {
					t.Fatalf("expected conflict, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			} else if state.NextBatch != test.want.Batch {
				t.Fatalf("response shows %d completed batches, want %d", state.NextBatch, test.want.Batch)
			}
			if caps.queued != test.want {
				t.Fatalf("queued %+v, want %+v", caps.queued, test.want)
			}
		})
	}
}

func TestNoteBatchFailurePreservesOnlyVerifiedTemporaryProgress(t *testing.T) {
	for _, tc := range []struct {
		name      string
		batch     int64
		model     string
		temporary bool
		wantNext  int64
	}{
		{name: "later temporary error", batch: 2, model: "model-key", temporary: true, wantNext: 2},
		{name: "first batch has no checkpoint", temporary: true},
		{name: "final errors cannot resume", batch: 2, model: "model-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caps := failedNoteBatch{model: tc.model, temporary: tc.temporary}
			state, err := GenerateNoteDrafts(t.Context(), caps, recording.NoteGenerationJob{Attempt: 1, Batch: tc.batch})
			if err != nil || state.Status != string(recording.Failed) || state.NextBatch != tc.wantNext {
				t.Fatalf("failure state %+v, error %v, want batch %d", state, err, tc.wantNext)
			}
			if state.CanResume("worker", 0) != (tc.wantNext > 0) {
				t.Fatalf("unexpected resume eligibility for %+v", state)
			}
		})
	}
}

func TestQueueNoteGenerationPreservesSelectedTemplate(t *testing.T) {
	for _, tmpl := range []string{"general", "memo", "conversation", "lecture", "minutes", "sales", "one_on_one", "interview"} {
		t.Run(tmpl, func(t *testing.T) {
			caps := &noteQueueFixture{current: recording.NoteGenerationState{Status: ""}}
			_, err := QueueNoteGeneration(t.Context(), caps, recording.NoteGenerationRequest{
				Confirmed: true,
				Template:  tmpl,
			}, "worker-1")
			if err != nil {
				t.Fatalf("QueueNoteGeneration(%s): %v", tmpl, err)
			}
			if caps.queued.Template != tmpl {
				t.Fatalf("queued template = %q, want %q", caps.queued.Template, tmpl)
			}
		})
	}
}

type failedNoteBatch struct {
	model     string
	temporary bool
}

func (f failedNoteBatch) LoadNoteGeneration(_ context.Context, job recording.NoteGenerationJob) (recording.NoteTranscriptInput, recording.NoteGenerationProgress, recording.NoteGenerationState, error) {
	return recording.NoteTranscriptInput{}, recording.NoteGenerationProgress{ModelKey: f.model},
		recording.NoteGenerationState{Status: string(recording.Queued), Attempt: job.Attempt, NextBatch: job.Batch}, nil
}

func (f failedNoteBatch) GenerateNoteBatch(context.Context, recording.NoteGenerationJob, recording.NoteTranscriptInput, string) (recording.GeneratedNoteBatch, error) {
	return recording.GeneratedNoteBatch{}, &recording.NoteGenerationFailure{Code: recording.CodeNoteGenerationUnavailable, Temporary: f.temporary}
}

func (failedNoteBatch) FinishNoteBatch(_ context.Context, _ recording.NoteGenerationJob, state recording.NoteGenerationState, _ recording.NoteGenerationProgress, _ []string) (recording.NoteGenerationState, error) {
	return state, nil
}

type noteQueueFixture struct {
	current recording.NoteGenerationState
	queued  recording.NoteGenerationJob
}

func (fixture *noteQueueFixture) CurrentNoteGeneration(context.Context) (recording.NoteGenerationState, error) {
	return fixture.current, nil
}

func (fixture *noteQueueFixture) QueueNoteGeneration(_ context.Context, job recording.NoteGenerationJob) error {
	fixture.queued = job
	return nil
}
