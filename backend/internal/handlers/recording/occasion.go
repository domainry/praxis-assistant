package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type SceneCapabilities interface {
	WriteScene(context.Context, recording.SceneInput) (recording.IdentifiedRecord, error)
}

func SaveScene(ctx context.Context, caps SceneCapabilities, input recording.SceneInput) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return caps.WriteScene(ctx, input)
}

type OccasionCapabilities interface {
	RequireScene(context.Context, string) error
	WriteContext(context.Context, recording.OccasionInput) (recording.IdentifiedRecord, error)
}

func SaveOccasion(ctx context.Context, caps OccasionCapabilities, input recording.OccasionInput) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := caps.RequireScene(ctx, input.SceneID); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return caps.WriteContext(ctx, input)
}

type ParticipantCapabilities interface {
	LockOccasion(context.Context, string) error
	FindParticipant(context.Context, string, string) (id string, active bool, err error)
	RequireContact(context.Context, string) error
	WriteParticipant(context.Context, string, recording.ParticipantInput, bool) (recording.IdentifiedRecord, error)
}

func ChangeParticipant(ctx context.Context, caps ParticipantCapabilities, input recording.ParticipantInput) (recording.IdentifiedRecord, error) {
	if !input.Valid() {
		return recording.IdentifiedRecord{}, recording.ErrInvalidParticipant
	}
	if err := caps.LockOccasion(ctx, input.OccasionID); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	id, active, err := caps.FindParticipant(ctx, input.OccasionID, input.ContactID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	add := input.Operation == recording.ParticipantAdd
	if add == active {
		return recording.IdentifiedRecord{ID: input.ContactID}, nil
	}
	if add {
		if err := caps.RequireContact(ctx, input.ContactID); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	return caps.WriteParticipant(ctx, id, input, add)
}

type AssignOccasionCapabilities interface {
	LockRecording(context.Context, string) error
	RequireOccasion(context.Context, string) error
	WriteOccasion(context.Context, recording.OccasionAssignment) (recording.IdentifiedRecord, error)
}

func AssignOccasion(ctx context.Context, caps AssignOccasionCapabilities, input recording.OccasionAssignment) (recording.IdentifiedRecord, error) {
	if !input.Valid() {
		return recording.IdentifiedRecord{}, recording.ErrInvalidReference
	}
	if err := caps.LockRecording(ctx, input.RecordingID); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if input.OccasionID != "" {
		if err := caps.RequireOccasion(ctx, input.OccasionID); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	return caps.WriteOccasion(ctx, input)
}

type ArchiveContactCapabilities interface {
	CurrentConsent(context.Context) (recording.VoiceConsentState, error)
	ArchiveContact(context.Context, int64) error
}

type ContactProfileCapabilities interface {
	WriteContactProfile(context.Context, recording.ContactProfileInput) (recording.IdentifiedRecord, error)
}

func SaveContactProfile(ctx context.Context, caps ContactProfileCapabilities, input recording.ContactProfileInput) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return caps.WriteContactProfile(ctx, input)
}

func ArchiveContact(ctx context.Context, caps ArchiveContactCapabilities, input recording.ArchiveContactInput) (recording.IdentifiedRecord, error) {
	if !input.Confirmed {
		return recording.IdentifiedRecord{}, recording.ErrContactArchiveConfirm
	}
	state, err := caps.CurrentConsent(ctx)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if state.Active {
		err = caps.ArchiveContact(ctx, state.Epoch+1)
	}
	return recording.IdentifiedRecord{ID: state.ContactID}, err
}
