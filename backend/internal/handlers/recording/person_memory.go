package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type CreatePersonMemoryCapabilities interface {
	LockMemorySource(context.Context, string, string) (recording.MemorySource, error)
	WriteNewPersonMemory(context.Context, recording.MemorySource, string) (recording.IdentifiedRecord, error)
}

func CreatePersonMemory(ctx context.Context, caps CreatePersonMemoryCapabilities, input recording.PersonMemoryCreate) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	source, err := caps.LockMemorySource(ctx, input.RecordingID, input.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if source.ContactID != input.ContactID || source.TextSHA != input.ExpectedSourceSHA || source.AssignmentRevision != input.ExpectedAssignmentRevision {
		return recording.IdentifiedRecord{}, recording.ErrMemorySource
	}
	return caps.WriteNewPersonMemory(ctx, source, input.Content)
}

type EditPersonMemoryCapabilities interface {
	LockPersonMemory(context.Context, string) (recording.PersonMemory, error)
	MemoryEvidence(context.Context, recording.PersonMemory) (recording.MemorySource, error)
	LockMemorySource(context.Context, string, string) (recording.MemorySource, error)
	UpdatePersonMemory(context.Context, recording.PersonMemory, string) error
}

func EditPersonMemory(ctx context.Context, caps EditPersonMemoryCapabilities, input recording.PersonMemoryEdit) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	memory, err := caps.LockPersonMemory(ctx, input.MemoryID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := memory.CheckRevision(input.ExpectedRevision); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	saved, err := caps.MemoryEvidence(ctx, memory)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	current, err := caps.LockMemorySource(ctx, saved.RecordingID, saved.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if !current.Matches(saved) {
		return recording.IdentifiedRecord{}, recording.ErrMemorySource
	}
	return recording.IdentifiedRecord{ID: memory.ID}, caps.UpdatePersonMemory(ctx, memory, input.Content)
}

type RemovePersonMemoryCapabilities interface {
	LockPersonMemory(context.Context, string) (recording.PersonMemory, error)
	RemovePersonMemory(context.Context, recording.PersonMemory) error
}

func RemovePersonMemory(ctx context.Context, caps RemovePersonMemoryCapabilities, input recording.PersonMemoryRemove) (recording.IdentifiedRecord, error) {
	if !input.Confirmed || !recording.ValidReference(input.MemoryID) || input.ExpectedRevision < 1 {
		return recording.IdentifiedRecord{}, recording.ErrMemoryInvalid
	}
	memory, err := caps.LockPersonMemory(ctx, input.MemoryID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := memory.CheckRevision(input.ExpectedRevision); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return recording.IdentifiedRecord{ID: memory.ID}, caps.RemovePersonMemory(ctx, memory)
}
