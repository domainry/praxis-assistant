package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type LabelSpeakerCapabilities interface {
	LoadSpeaker(context.Context, string) (recording.SpeakerAssignment, error)
	RequireContact(context.Context, string) error
	ResolveMatch(context.Context, string, string, int64) (string, error)
	CreateContact(context.Context, string, bool) (string, error)
	AssignUnknownSpeaker(context.Context, string) (string, error)
	SaveSpeaker(context.Context, recording.SpeakerAssignment) (string, error)
	ScheduleVoiceprint(context.Context, recording.SpeakerAssignment, string, bool) error
}

func LabelSpeaker(ctx context.Context, caps LabelSpeakerCapabilities, input recording.SpeakerInput) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	current, err := caps.LoadSpeaker(ctx, input.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if current.Label != input.ExpectedSpeaker || current.Revision != input.ExpectedRevision {
		return recording.IdentifiedRecord{}, recording.ErrSpeakerLabelChanged
	}
	contact := input.ContactID
	if input.CandidateID != "" {
		contact, err = caps.ResolveMatch(ctx, input.CandidateID, current.Label, input.CandidateUpdatedAt)
	} else if input.ContactName != "" {
		contact, err = caps.CreateContact(ctx, input.ContactName, input.GrantVoiceprint)
	} else if contact != "" && current.ContactID != contact {
		err = caps.RequireContact(ctx, contact)
	}
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if current.Label == "" {
		current.Label, err = caps.AssignUnknownSpeaker(ctx, input.SegmentID)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	next := current.Confirm(contact)
	if next.Revision != current.Revision {
		next.MatchID = input.CandidateID
		next.ID, err = caps.SaveSpeaker(ctx, next)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	if contact != "" {
		if err := caps.ScheduleVoiceprint(ctx, next, input.SegmentID, input.GrantVoiceprint); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	return recording.IdentifiedRecord{ID: input.SegmentID}, nil
}
