package recording

import (
	"context"
	"slices"
	"sort"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type OccasionRangeCapabilities interface {
	LockRecordingDuration(context.Context) (int64, error)
	RequireOccasion(context.Context, string) error
	ListOccasionRanges(context.Context) ([]recording.OccasionRange, error)
	WriteOccasionRange(context.Context, recording.OccasionRangeEdit) (recording.IdentifiedRecord, error)
	RefreshVoiceEvidence(context.Context, []recording.OccasionRange) error
}

func EditOccasionRange(ctx context.Context, caps OccasionRangeCapabilities, input recording.OccasionRangeEdit) (recording.IdentifiedRecord, error) {
	duration, err := caps.LockRecordingDuration(ctx)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if err := input.Validate(duration); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	ranges, err := caps.ListOccasionRanges(ctx)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if input.RangeID != "" {
		index := slices.IndexFunc(ranges, func(item recording.OccasionRange) bool { return item.ID == input.RangeID })
		if index < 0 {
			return recording.IdentifiedRecord{}, recording.ErrOccasionRangeConflict
		}
		ranges = slices.Delete(ranges, index, index+1)
	}
	if !input.Remove {
		if err := caps.RequireOccasion(ctx, input.OccasionID); err != nil {
			return recording.IdentifiedRecord{}, err
		}
		id, fits := recording.ResolveOccasionRange(ranges, input.StartMS, input.EndMS)
		if !fits || id != "" {
			return recording.IdentifiedRecord{}, recording.ErrOccasionRangeConflict
		}
	}
	result, err := caps.WriteOccasionRange(ctx, input)
	if err != nil {
		return result, err
	}
	if !input.Remove {
		ranges = append(ranges, recording.OccasionRange{ID: result.ID, StartMS: input.StartMS, EndMS: input.EndMS})
		sort.Slice(ranges, func(i, j int) bool { return ranges[i].StartMS < ranges[j].StartMS })
	}
	return result, caps.RefreshVoiceEvidence(ctx, ranges)
}
