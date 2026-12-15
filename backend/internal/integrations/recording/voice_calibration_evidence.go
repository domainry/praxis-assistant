package recording

import (
	"maps"
	"strings"
)

type voiceCalibrationLimits struct {
	MinCases         int      `json:"min_cases_per_group"`
	MinCorrect       *float64 `json:"min_correct_candidate_rate"`
	MaxFalse         *float64 `json:"max_false_candidate_rate"`
	MaxKnownReject   *float64 `json:"max_known_rejection_rate"`
	MinUnknownReject *float64 `json:"min_unknown_rejection_rate"`
}

func (limits voiceCalibrationLimits) valid() bool {
	for _, rate := range []*float64{limits.MinCorrect, limits.MaxFalse, limits.MaxKnownReject, limits.MinUnknownReject} {
		if rate == nil || !(*rate >= 0 && *rate <= 1) {
			return false
		}
	}
	return limits.MinCases > 0 && *limits.MinCorrect > 0 && *limits.MinUnknownReject > 0
}

type voiceCalibrationScoreCounts struct {
	Known   map[string]int `json:"known"`
	Unknown map[string]int `json:"unknown"`
}

func completeVoiceScoreCounts(counts map[string]int) bool {
	total := counts["total"]
	remaining := total
	for key, count := range counts {
		if count < 0 || count > total {
			return false
		}
		switch key {
		case "total", "correct_top_rank":
		case "correct_candidate", "false_candidate", "review", "rejected", "quality_rejected":
			remaining -= count
			if remaining < 0 {
				return false
			}
		default:
			return false
		}
	}
	ranking := counts["correct_top_rank"]
	return total > 0 && remaining == 0 && counts["correct_candidate"] <= ranking && ranking <= total-counts["quality_rejected"]
}

func (counts voiceCalibrationScoreCounts) valid() bool {
	return completeVoiceScoreCounts(counts.Known) && completeVoiceScoreCounts(counts.Unknown) && counts.Unknown["correct_top_rank"] == 0
}

func (limits voiceCalibrationLimits) matches(other voiceCalibrationLimits) bool {
	return other.valid() && limits.MinCases == other.MinCases && *limits.MinCorrect == *other.MinCorrect &&
		*limits.MaxFalse == *other.MaxFalse && *limits.MaxKnownReject == *other.MaxKnownReject &&
		*limits.MinUnknownReject == *other.MinUnknownReject
}

func (limits voiceCalibrationLimits) passes(counts voiceCalibrationScoreCounts, requireBoth bool) bool {
	known, unknown := counts.Known, counts.Unknown
	knownTotal, unknownTotal := known["total"], unknown["total"]
	return (knownTotal > 0 || unknownTotal > 0) && (!requireBoth || knownTotal > 0 && unknownTotal > 0) &&
		(knownTotal == 0 || knownTotal >= limits.MinCases) && (unknownTotal == 0 || unknownTotal >= limits.MinCases) &&
		float64(known["correct_candidate"]) >= *limits.MinCorrect*float64(knownTotal) &&
		float64(known["false_candidate"]) <= *limits.MaxFalse*float64(knownTotal) &&
		float64(unknown["false_candidate"]) <= *limits.MaxFalse*float64(unknownTotal) &&
		float64(known["rejected"]+known["quality_rejected"]) <= *limits.MaxKnownReject*float64(knownTotal) &&
		float64(unknown["rejected"]) >= *limits.MinUnknownReject*float64(unknownTotal)
}

type voiceCalibrationCondition struct {
	Device     string `json:"device"`
	DistanceCM int    `json:"distance_cm"`
}

type voiceCalibrationGroup struct {
	voiceCalibrationCondition
	Counts voiceCalibrationScoreCounts `json:"counts"`
}

type voiceCalibrationStage struct {
	Totals       voiceCalibrationScoreCounts `json:"totals"`
	Groups       []voiceCalibrationGroup     `json:"by_device_distance"`
	FailedGroups []voiceCalibrationCondition `json:"failed_device_distances"`
}

func (stage voiceCalibrationStage) verifiedConditions(limits voiceCalibrationLimits) map[voiceCalibrationCondition]bool {
	if stage.FailedGroups == nil || len(stage.FailedGroups) != 0 || !stage.Totals.valid() {
		return nil
	}
	conditions := make(map[voiceCalibrationCondition]bool, len(stage.Groups))
	distances := make(map[int]bool, len(stage.Groups))
	remainingKnown, remainingUnknown := maps.Clone(stage.Totals.Known), maps.Clone(stage.Totals.Unknown)
	for _, group := range stage.Groups {
		condition := group.voiceCalibrationCondition
		if strings.TrimSpace(condition.Device) == "" || condition.DistanceCM <= 0 || conditions[condition] ||
			!group.Counts.valid() || !limits.passes(group.Counts, true) ||
			!subtractVoiceScores(remainingKnown, group.Counts.Known) || !subtractVoiceScores(remainingUnknown, group.Counts.Unknown) {
			return nil
		}
		conditions[condition] = true
		distances[condition.DistanceCM] = true
	}
	maps.DeleteFunc(remainingKnown, func(_ string, count int) bool { return count == 0 })
	maps.DeleteFunc(remainingUnknown, func(_ string, count int) bool { return count == 0 })
	if len(distances) < 2 || len(remainingKnown) != 0 || len(remainingUnknown) != 0 {
		return nil
	}
	return conditions
}

func subtractVoiceScores(remaining, counts map[string]int) bool {
	for key, value := range counts {
		if remaining[key] < value {
			return false
		}
		remaining[key] -= value
		if remaining[key] == 0 {
			delete(remaining, key)
		}
	}
	return true
}
