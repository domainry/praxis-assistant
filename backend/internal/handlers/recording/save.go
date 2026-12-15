package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type SaveCapabilities interface {
	SavedClipRecording(context.Context, recording.Audio) (SavedRecording, error)
	RequireOccasion(context.Context, string) error
	CreateAudio(context.Context, recording.Audio) (string, error)
	CreateRecording(context.Context, recording.NewRecording, string) (SavedRecording, error)
	QueueAnalysis(context.Context, SavedRecording) error
}

type SavedRecording struct {
	ID      string `json:"recording_id"`
	SavedAt int64  `json:"saved_at"`
}

func Save(ctx context.Context, caps SaveCapabilities, input recording.NewRecording) (SavedRecording, error) {
	if err := input.Validate(); err != nil {
		return SavedRecording{}, err
	}
	if input.IsClipImport() {
		saved, err := caps.SavedClipRecording(ctx, input.Audio)
		if err != nil || saved.ID != "" {
			return saved, err
		}
	}
	if input.OccasionID != "" {
		if err := caps.RequireOccasion(ctx, input.OccasionID); err != nil {
			return SavedRecording{}, err
		}
	}
	assetID, err := caps.CreateAudio(ctx, input.Audio)
	if err != nil {
		return SavedRecording{}, err
	}
	saved, err := caps.CreateRecording(ctx, input, assetID)
	if err != nil {
		return SavedRecording{}, err
	}
	if err := caps.QueueAnalysis(ctx, saved); err != nil {
		return SavedRecording{}, err
	}
	return saved, nil
}
