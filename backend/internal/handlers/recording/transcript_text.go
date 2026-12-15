package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type EditTranscriptTextCapabilities interface {
	LockTranscriptText(context.Context, string) (recording.SegmentText, error)
	WriteTranscriptText(context.Context, string, string, string) error
}

func EditTranscriptText(ctx context.Context, caps EditTranscriptTextCapabilities, input recording.TranscriptTextEdit) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	current, err := caps.LockTranscriptText(ctx, input.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	text, err := input.Resolve(current)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if text != current.Current {
		if err := caps.WriteTranscriptText(ctx, input.SegmentID, current.Current, text); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	return recording.IdentifiedRecord{ID: input.SegmentID}, nil
}
