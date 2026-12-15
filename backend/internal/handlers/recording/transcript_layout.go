package recording

import (
	"context"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type EditTranscriptLayoutCapabilities interface {
	LockTranscriptLayout(context.Context) error
	LoadLayoutSegment(context.Context, string) (recording.LayoutSegment, error)
	RequireNextSegment(context.Context, recording.LayoutSegment, string) error
	RequireSplitCapacity(context.Context) error
	SaveLayout(context.Context, []recording.LayoutSegment, []recording.LayoutSegment) (recording.IdentifiedRecord, error)
}

func EditTranscriptLayout(ctx context.Context, caps EditTranscriptLayoutCapabilities, input recording.TranscriptLayoutEdit) (recording.IdentifiedRecord, error) {
	if err := input.Prepare(); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := caps.LockTranscriptLayout(ctx); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	segment, err := caps.LoadLayoutSegment(ctx, input.SegmentID)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if !segment.Matches(input.ExpectedSHA) {
		return recording.IdentifiedRecord{}, recording.ErrTranscriptLayoutConflict
	}
	sources := []recording.LayoutSegment{segment}
	var output []recording.LayoutSegment
	if input.Split != nil {
		output, err = recording.PlanSplit(segment, *input.Split)
		if err == nil {
			err = caps.RequireSplitCapacity(ctx)
		}
	} else {
		other, loadErr := caps.LoadLayoutSegment(ctx, input.Merge.NextID)
		if loadErr != nil {
			return recording.IdentifiedRecord{}, loadErr
		}
		if !other.Matches(input.Merge.ExpectedSHA) {
			return recording.IdentifiedRecord{}, recording.ErrTranscriptLayoutConflict
		}
		output, err = recording.PlanMerge(segment, other)
		if err == nil {
			err = caps.RequireNextSegment(ctx, segment, other.ID)
		}
		sources = append(sources, other)
	}
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return caps.SaveLayout(ctx, sources, output)
}
