package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type ReassignSegmentSpeakerCapabilities interface {
	LockSegmentSpeaker(context.Context, string) (recording.SegmentSpeaker, error)
	RequireRecordingSpeaker(context.Context, string) error
	NewSpeakerLabel() string
	WriteSegmentSpeaker(context.Context, string, string) error
	InvalidateSpeakerEvidence(context.Context, recording.SpeakerEvidenceChange) error
}

func ReassignSegmentSpeaker(ctx context.Context, caps ReassignSegmentSpeakerCapabilities, input recording.SegmentSpeakerEdit) (recording.IdentifiedRecord, error) {
	if err := input.Validate(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	current, err := caps.LockSegmentSpeaker(ctx, input.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if input.ExpectedSHA != recording.SegmentSpeakerSHA(current.Current) {
		return recording.IdentifiedRecord{}, recording.ErrSegmentSpeakerConflict
	}
	var next string
	switch input.Mode {
	case recording.SpeakerUseExisting:
		next = input.Speaker
		if err := caps.RequireRecordingSpeaker(ctx, next); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	case recording.SpeakerCreate:
		next = caps.NewSpeakerLabel()
	case recording.SpeakerRestore:
		next = current.Original
	}
	if next != current.Current {
		if err := caps.WriteSegmentSpeaker(ctx, input.SegmentID, next); err != nil {
			return recording.IdentifiedRecord{}, err
		}
		change := recording.SpeakerEvidenceChange{Previous: current.Current, Next: next, StartMS: current.StartMS, EndMS: current.EndMS}
		if err := caps.InvalidateSpeakerEvidence(ctx, change); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	return recording.IdentifiedRecord{ID: input.SegmentID}, nil
}
