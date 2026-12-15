package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type DraftNoteCapabilities interface {
	LockNote(context.Context) error
	NoteEvidence(context.Context, string) (recording.NoteEvidence, error)
	RequireNoteAssignee(context.Context, string) error
	WriteNoteDraft(context.Context, recording.NoteDraftInput, recording.NoteEvidence) (recording.IdentifiedRecord, error)
}

func DraftNoteEntry(ctx context.Context, caps DraftNoteCapabilities, input recording.NoteDraftInput) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := caps.LockNote(ctx); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	evidence, err := caps.NoteEvidence(ctx, input.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if evidence.TextSHA != input.ExpectedSHA || evidence.Speaker != input.ExpectedSpeaker || evidence.ContactID != input.ExpectedContact {
		return recording.IdentifiedRecord{}, recording.ErrNoteSource
	}
	if err := caps.RequireNoteAssignee(ctx, input.AssigneeID); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return caps.WriteNoteDraft(ctx, input, evidence)
}

type ReviewNoteCapabilities interface {
	LockNote(context.Context) error
	LockNoteEntry(context.Context, recording.NoteKind, string) (recording.NoteEntry, error)
	NoteEvidence(context.Context, string) (recording.NoteEvidence, error)
	RequireNoteAssignee(context.Context, string) error
	WriteNoteReview(context.Context, recording.NoteEntry, recording.NoteReviewInput) error
}

func ReviewNoteEntry(ctx context.Context, caps ReviewNoteCapabilities, input recording.NoteReviewInput) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := caps.LockNote(ctx); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	entry, err := caps.LockNoteEntry(ctx, input.Kind, input.EntryID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := entry.CheckRevision(input.ExpectedRevision); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	evidence, err := caps.NoteEvidence(ctx, entry.Evidence.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if !evidence.Matches(entry.Evidence) {
		return recording.IdentifiedRecord{}, recording.ErrNoteSource
	}
	fragments, err := recording.ParseNoteSourceFragments(entry.Citation)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	for _, part := range fragments {
		current, err := caps.NoteEvidence(ctx, part.SegmentID)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
		if !part.Matches(entry.Evidence, current) {
			return recording.IdentifiedRecord{}, recording.ErrNoteSource
		}
	}
	if err := caps.RequireNoteAssignee(ctx, input.AssigneeID); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return recording.IdentifiedRecord{ID: entry.ID}, caps.WriteNoteReview(ctx, entry, input)
}

type RemoveNoteCapabilities interface {
	LockNote(context.Context) error
	LockNoteEntry(context.Context, recording.NoteKind, string) (recording.NoteEntry, error)
	RemoveNoteEntry(context.Context, recording.NoteEntry) error
}

func RemoveNoteEntry(ctx context.Context, caps RemoveNoteCapabilities, input recording.NoteRemoveInput) (recording.IdentifiedRecord, error) {
	if !input.Valid() {
		return recording.IdentifiedRecord{}, recording.ErrNoteInvalid
	}
	if err := caps.LockNote(ctx); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	entry, err := caps.LockNoteEntry(ctx, input.Kind, input.EntryID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := entry.CheckRevision(input.ExpectedRevision); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return recording.IdentifiedRecord{ID: entry.ID}, caps.RemoveNoteEntry(ctx, entry)
}
