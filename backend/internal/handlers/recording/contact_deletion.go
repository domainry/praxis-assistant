package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type RequestContactDeletionCapabilities interface {
	BeginContactDeletion(context.Context, string, int64) (recording.ContactDeletionReceipt, error)
}

func RequestContactDeletion(ctx context.Context, caps RequestContactDeletionCapabilities, input recording.ContactDeletionRequest) (recording.ContactDeletionReceipt, error) {
	if !recording.ValidDeletionRequest(input.Confirm, input.RetrySequence) {
		return recording.ContactDeletionReceipt{}, recording.ErrContactDeletionConfirm
	}
	if !recording.ValidReference(input.ContactID) {
		return recording.ContactDeletionReceipt{}, recording.ErrInvalidReference
	}
	return caps.BeginContactDeletion(ctx, input.ContactID, input.RetrySequence)
}

type AdvanceContactDeletionCapabilities interface {
	LoadContactDeletion(context.Context) (recording.ContactDeletionState, error)
	CleanContactDeletion(context.Context, recording.ContactDeletionState) (more, done bool, err error)
	SaveContactDeletion(context.Context, recording.ContactDeletionState) error
}

func AdvanceContactDeletion(ctx context.Context, caps AdvanceContactDeletionCapabilities, job recording.DeletionJob) (recording.ContactDeletionReceipt, error) {
	state, err := caps.LoadContactDeletion(ctx)
	if err != nil {
		return recording.ContactDeletionReceipt{}, err
	}
	if state.Complete || state.Sequence != job.Sequence {
		return state.Receipt(), nil
	}
	more, done, err := caps.CleanContactDeletion(ctx, state)
	if err != nil {
		return recording.ContactDeletionReceipt{}, err
	}
	if !more {
		state.Step++
	}
	state.Sequence++
	state.Complete = done
	return state.Receipt(), caps.SaveContactDeletion(ctx, state)
}
