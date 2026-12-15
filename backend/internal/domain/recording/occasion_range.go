package recording

import (
	"errors"
	"sort"
)

const (
	OccasionRangeObject     = "recording_occasion_range"
	EditOccasionRange       = "recording.edit_occasion_range"
	OccasionRangeAudit      = "recorder.recording_occasion_range_changed"
	OccasionRangeRevision   = "4"
	OccasionRangesQuery     = "recording.occasion_ranges"
	OccasionRecordingsQuery = "recording.occasion_recordings"
	FieldOccasionRange      = "occasion_range"
	CodeRangeConflict       = "recorder.occasion_range_conflict"
	CodeVoiceRangeChanged   = "recorder.voice_occasion_range_changed"
)

var (
	ErrOccasionRangeInvalid  = errors.New("请选择场合并填写录音内的起止时间。结束时间须晚于开始时间。")
	ErrOccasionRangeConflict = errors.New("区间与已有场合重叠，或已被移除。请刷新后重试。")
)

type OccasionRangeEdit struct {
	RangeID    string `json:"range_id,omitempty"`
	OccasionID string `json:"occasion_id,omitempty"`
	StartMS    int64  `json:"start_ms"`
	EndMS      int64  `json:"end_ms"`
	Remove     bool   `json:"remove,omitempty"`
}

type OccasionRangeRequest struct {
	RecordingID string            `json:"recording_id"`
	Edit        OccasionRangeEdit `json:"edit"`
}

func (e OccasionRangeEdit) hasReplacement() bool {
	return e.OccasionID != "" || e.StartMS != 0 || e.EndMS != 0
}

func (e OccasionRangeEdit) Validate(duration int64) error {
	if e.RangeID != "" && !ValidReference(e.RangeID) {
		return ErrOccasionRangeInvalid
	}
	if e.Remove {
		if e.RangeID == "" || e.hasReplacement() {
			return ErrOccasionRangeInvalid
		}
		return nil
	}
	if !ValidReference(e.OccasionID) || !(AudioInterval{e.StartMS, e.EndMS}).within(0, duration) {
		return ErrOccasionRangeInvalid
	}
	return nil
}

type OccasionRange struct {
	ID      string
	StartMS int64
	EndMS   int64
}

// ResolveOccasionRange uses ordered, non-overlapping ranges on the original
// recording timeline. A fitting interval with no ID uses the default occasion.
func ResolveOccasionRange(ranges []OccasionRange, start, end int64) (id string, fits bool) {
	i := firstOccasionRangeEndingAfter(ranges, start)
	if i == len(ranges) || ranges[i].StartMS >= end {
		return "", true
	}
	match := ranges[i]
	if match.StartMS <= start && end <= match.EndMS {
		return match.ID, true
	}
	return "", false
}

func firstOccasionRangeEndingAfter(ranges []OccasionRange, at int64) int {
	return sort.Search(len(ranges), func(i int) bool { return ranges[i].EndMS > at })
}

// OccasionRangeAt returns the explicit range covering a point on the recording
// timeline. An empty ID means the position uses the default occasion.
func OccasionRangeAt(ranges []OccasionRange, at int64) string {
	i := firstOccasionRangeEndingAfter(ranges, at)
	if i < len(ranges) && ranges[i].StartMS <= at {
		return ranges[i].ID
	}
	return ""
}

func occasionBoundsAt(ranges []OccasionRange, at, duration int64) (start, end int64) {
	i := firstOccasionRangeEndingAfter(ranges, at)
	if i < len(ranges) && ranges[i].StartMS <= at {
		return ranges[i].StartMS, ranges[i].EndMS
	}
	end = duration
	if i > 0 {
		start = ranges[i-1].EndMS
	}
	if i < len(ranges) {
		end = ranges[i].StartMS
	}
	return start, end
}
