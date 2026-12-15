package recording

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

var productVoiceAlias = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,120}$`)

type voiceProductIdentity struct {
	Known                int `json:"known"`
	KnownProfiled        int `json:"known_profiled"`
	KnownUnresolved      int `json:"known_unresolved"`
	KnownCorrect         int `json:"known_correct"`
	KnownMisidentified   int `json:"known_misidentified"`
	KnownRejected        int `json:"known_rejected"`
	KnownReview          int `json:"known_review"`
	Unknown              int `json:"unknown"`
	UnknownProfiled      int `json:"unknown_profiled"`
	UnknownUnresolved    int `json:"unknown_unresolved"`
	UnknownMisidentified int `json:"unknown_misidentified"`
	UnknownRejected      int `json:"unknown_rejected"`
	UnknownReview        int `json:"unknown_review"`
	UnmappedCandidates   int `json:"unmapped_candidates"`
}

func (result voiceAcceptanceCase) productScores() (voiceCalibrationScoreCounts, bool) {
	identity := result.Identity
	reasons := result.IdentityUnresolvedReasons
	if identity == nil || result.IdentityPeople == nil || reasons["known"] == nil || reasons["unknown"] == nil || identity.UnmappedCandidates < 0 ||
		!countsPartition(identity.Known, identity.KnownProfiled, identity.KnownUnresolved) ||
		!countsPartition(identity.Unknown, identity.UnknownProfiled, identity.UnknownUnresolved) ||
		!countsPartition(identity.KnownProfiled, identity.KnownCorrect, identity.KnownMisidentified, identity.KnownRejected, identity.KnownReview) ||
		!countsPartition(identity.UnknownProfiled, identity.UnknownMisidentified, identity.UnknownRejected, identity.UnknownReview) ||
		!voiceReasonsMatch(identity.KnownUnresolved, reasons["known"]) || !voiceReasonsMatch(identity.UnknownUnresolved, reasons["unknown"]) {
		return voiceCalibrationScoreCounts{}, false
	}
	trials := map[string]int{}
	for alias, group := range result.IdentityPeople {
		if !productVoiceAlias.MatchString(alias) || (group != "known" && group != "unknown") {
			return voiceCalibrationScoreCounts{}, false
		}
		trials[group]++
	}
	decisionCounts := map[string]map[string]int{"known": {}, "unknown": {}}
	assessed := make(map[string]bool, len(result.IdentityPeople))
	assessedCounts := map[string]int{}
	labels := make(map[string]bool, len(result.VoiceMatchProbes))
	for _, probe := range result.VoiceMatchProbes {
		if strings.TrimSpace(probe.Label) == "" || labels[probe.Label] {
			return voiceCalibrationScoreCounts{}, false
		}
		labels[probe.Label] = true
		switch probe.IdentityOutcome {
		case "":
			continue
		case "correct", "misidentified", "rejected", "review":
		default:
			return voiceCalibrationScoreCounts{}, false
		}
		group, listed := result.IdentityPeople[probe.ReferenceSpeaker]
		if !listed {
			return voiceCalibrationScoreCounts{}, false
		}
		decisionCounts[group][probe.IdentityOutcome]++
		if !assessed[probe.ReferenceSpeaker] {
			assessed[probe.ReferenceSpeaker] = true
			assessedCounts[group]++
		}
	}
	known, unknown := decisionCounts["known"], decisionCounts["unknown"]
	if known["correct"] != identity.KnownCorrect || known["misidentified"] != identity.KnownMisidentified ||
		known["rejected"] != identity.KnownRejected || known["review"] != identity.KnownReview ||
		unknown["correct"] != 0 || unknown["misidentified"] != identity.UnknownMisidentified ||
		unknown["rejected"] != identity.UnknownRejected || unknown["review"] != identity.UnknownReview ||
		trials["known"]-assessedCounts["known"] != identity.KnownUnresolved ||
		trials["unknown"]-assessedCounts["unknown"] != identity.UnknownUnresolved {
		return voiceCalibrationScoreCounts{}, false
	}
	qualityRejected := 0
	for _, code := range []string{recording.VoiceNoCandidate, recording.VoiceSampleQuality, recording.VoiceSampleOverlap,
		recording.VoiceSampleTurn, recording.VoiceSampleOverlapAndTurn} {
		qualityRejected += reasons["known"][code]
	}
	counts := voiceCalibrationScoreCounts{
		Known: map[string]int{"total": identity.Known, "correct_candidate": identity.KnownCorrect,
			"false_candidate": identity.KnownMisidentified, "rejected": identity.KnownRejected, "quality_rejected": qualityRejected,
			"independent_trials": trials["known"]},
		Unknown: map[string]int{"total": identity.Unknown, "false_candidate": identity.UnknownMisidentified, "rejected": identity.UnknownRejected,
			"independent_trials": trials["unknown"]},
	}
	// A candidate with no corresponding reference can represent an error in
	// either cohort that spoke in this recording, so count it in both bounds.
	for _, group := range []map[string]int{counts.Known, counts.Unknown} {
		if group["total"] > 0 {
			if group["false_candidate"] > math.MaxInt-identity.UnmappedCandidates {
				return voiceCalibrationScoreCounts{}, false
			}
			group["false_candidate"] += identity.UnmappedCandidates
		}
	}
	return counts, true
}

func voiceReasonsMatch(total int, reasons map[string]int) bool {
	for _, count := range reasons {
		if count < 0 || count > total {
			return false
		}
		total -= count
	}
	return total == 0
}

func countsPartition(total int, values ...int) bool {
	for _, value := range values {
		if value < 0 || value > total {
			return false
		}
		total -= value
	}
	return total == 0
}

func (report voiceAcceptanceReport) validateProductIdentity(limits voiceCalibrationLimits, calibrated map[voiceCalibrationCondition]bool) error {
	overall := voiceCalibrationScoreCounts{Known: map[string]int{}, Unknown: map[string]int{}}
	conditions := map[voiceCalibrationCondition]voiceCalibrationScoreCounts{}
	for id, result := range report.Cases {
		if result.Identity == nil && result.IdentityCondition == nil && result.IdentityPeople == nil && len(result.VoiceMatchProbes) == 0 {
			continue
		}
		condition := result.IdentityCondition
		counts, ok := result.productScores()
		if !ok || condition == nil || strings.TrimSpace(condition.Device) == "" || condition.DistanceCM <= 0 {
			return fmt.Errorf("voice match acceptance report has invalid product identity evidence for recording %q", id)
		}
		if !calibrated[*condition] {
			return fmt.Errorf("voice match acceptance report has an uncalibrated product pickup condition for %q at %d cm", condition.Device, condition.DistanceCM)
		}
		group, exists := conditions[*condition]
		if !exists {
			group = voiceCalibrationScoreCounts{Known: map[string]int{}, Unknown: map[string]int{}}
			conditions[*condition] = group
		}
		if !mergeProductScores(overall, counts) || !mergeProductScores(group, counts) {
			return errors.New("voice match acceptance report has invalid product identity counts")
		}
	}
	if overall.Known["total"] != report.Total.Identity.Known || overall.Unknown["total"] != report.Total.Identity.Unknown {
		return errors.New("voice match acceptance report has inconsistent product identity totals")
	}
	if !limits.passes(overall, true) {
		return errors.New("voice match acceptance report product identity results exceed the calibrated limits")
	}
	for condition, counts := range conditions {
		known, unknown := counts.Known["independent_trials"], counts.Unknown["independent_trials"]
		if (known > 0 && known < limits.MinCases) || (unknown > 0 && unknown < limits.MinCases) {
			return fmt.Errorf("voice match acceptance report has too few independent identity trials for %q at %d cm: %d known, %d unknown, need %d per included group",
				condition.Device, condition.DistanceCM, known, unknown, limits.MinCases)
		}
		if !limits.passes(counts, false) {
			return fmt.Errorf("voice match acceptance report product identity results exceed the calibrated limits for %q at %d cm",
				condition.Device, condition.DistanceCM)
		}
	}
	for condition := range conditions {
		for _, distance := range [...]int{100, 300} {
			if _, measured := conditions[voiceCalibrationCondition{Device: condition.Device, DistanceCM: distance}]; !measured {
				return fmt.Errorf("voice match acceptance report product pickup distance is missing for %q at %d cm", condition.Device, distance)
			}
		}
	}
	return nil
}

func mergeProductScores(total, counts voiceCalibrationScoreCounts) bool {
	for key, value := range counts.Known {
		if total.Known[key] > math.MaxInt-value {
			return false
		}
		total.Known[key] += value
	}
	for key, value := range counts.Unknown {
		if total.Unknown[key] > math.MaxInt-value {
			return false
		}
		total.Unknown[key] += value
	}
	return true
}
