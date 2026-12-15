package recording

import (
	"context"
	"errors"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type QueueNoteGenerationCapabilities interface {
	CurrentNoteGeneration(context.Context) (recording.NoteGenerationState, error)
	QueueNoteGeneration(context.Context, recording.NoteGenerationJob) error
}

func QueueNoteGeneration(ctx context.Context, caps QueueNoteGenerationCapabilities, input recording.NoteGenerationRequest, worker string) (recording.NoteGenerationState, error) {
	if !input.Confirmed || input.ExpectedAttempt < 0 {
		return recording.NoteGenerationState{}, recording.ErrNoteInvalid
	}
	current, err := caps.CurrentNoteGeneration(ctx)
	if err != nil {
		return current, err
	}
	if input.ExpectedAttempt != current.Attempt {
		return current, recording.ErrNoteConflict
	}
	now := time.Now().UnixMilli()
	job := recording.NoteGenerationJob{
		Attempt:  current.Attempt + 1,
		Template: recording.NormalizeNoteTemplate(input.Template),
	}
	if input.Resume {
		if !current.CanResume(worker, now) {
			return current, recording.ErrNoteConflict
		}
		// Resume with the same guidance used to produce the checkpoint.
		job.Template = recording.NormalizeNoteTemplate(current.Template)
		job.Batch = current.NextBatch
	} else if current.Status == string(recording.Queued) {
		if current.CanResume(worker, now) {
			return current, recording.ErrNoteConflict
		}
		if !current.Expired(now) {
			return current, nil
		}
	}
	err = caps.QueueNoteGeneration(ctx, job)
	return recording.NoteGenerationState{Status: string(recording.Queued), Attempt: job.Attempt, NextBatch: job.Batch}, err
}

type GenerateNoteDraftsCapabilities interface {
	LoadNoteGeneration(context.Context, recording.NoteGenerationJob) (recording.NoteTranscriptInput, recording.NoteGenerationProgress, recording.NoteGenerationState, error)
	GenerateNoteBatch(context.Context, recording.NoteGenerationJob, recording.NoteTranscriptInput, string) (recording.GeneratedNoteBatch, error)
	FinishNoteBatch(context.Context, recording.NoteGenerationJob, recording.NoteGenerationState, recording.NoteGenerationProgress, []string) (recording.NoteGenerationState, error)
}

func GenerateNoteDrafts(ctx context.Context, caps GenerateNoteDraftsCapabilities, job recording.NoteGenerationJob) (recording.NoteGenerationState, error) {
	input, progress, current, err := caps.LoadNoteGeneration(ctx, job)
	if current.Attempt != job.Attempt || current.NextBatch != job.Batch || current.Status != string(recording.Queued) {
		return current, err
	}
	state := recording.NoteGenerationState{Status: string(recording.Succeeded), Attempt: job.Attempt}
	if err == nil {
		var batch recording.GeneratedNoteBatch
		batch, err = caps.GenerateNoteBatch(ctx, job, input, progress.ModelKey)
		if err == nil {
			err = progress.Add(input, batch)
			if err == nil {
				state.NextBatch = job.Batch + 1
				if state.NextBatch < batch.Total {
					state.Status = string(recording.Queued)
				}
			}
		}
	}
	if ctx.Err() != nil {
		return current, ctx.Err()
	}
	if err != nil {
		var failure *recording.NoteGenerationFailure
		if !errors.As(err, &failure) {
			return current, err
		}
		state.Status, state.FailureCode = string(recording.Failed), failure.Code
		if failure.Temporary && progress.ModelKey != "" {
			state.NextBatch = job.Batch
		}
	}
	return caps.FinishNoteBatch(ctx, job, state, progress, input.ContactIDs())
}
