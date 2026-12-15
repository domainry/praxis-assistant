package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type RequestDeletionCapabilities interface {
	RequestDeletion(context.Context, string, int64) (recording.DeletionReceipt, error)
}

func RequestDeletion(ctx context.Context, caps RequestDeletionCapabilities, input recording.DeleteRequest) (recording.DeletionReceipt, error) {
	if !recording.ValidDeletionRequest(input.Confirm, input.RetrySequence) {
		return recording.DeletionReceipt{}, recording.ErrDeleteConfirm
	}
	return caps.RequestDeletion(ctx, input.RecordingID, input.RetrySequence)
}

type AdvanceDeletionCapabilities interface {
	LoadDeletion(context.Context) (recording.DeletionState, error)
	CleanDeletionStep(context.Context, recording.DeletionState) (nextStep int64, complete bool, err error)
	SaveDeletionProgress(context.Context, recording.DeletionState, bool) error
}

func AdvanceDeletion(ctx context.Context, caps AdvanceDeletionCapabilities, job recording.DeletionJob) (recording.DeletionReceipt, error) {
	current, err := caps.LoadDeletion(ctx)
	if err != nil {
		return recording.DeletionReceipt{}, err
	}
	if current.Complete || current.Sequence != job.Sequence {
		return current.Receipt(current.Complete), nil
	}
	next, complete, err := caps.CleanDeletionStep(ctx, current)
	if err != nil {
		return recording.DeletionReceipt{}, err
	}
	current.Sequence++
	current.Step = next
	return current.Receipt(complete), caps.SaveDeletionProgress(ctx, current, complete)
}
