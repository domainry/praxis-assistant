package recording

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type voiceEnrollmentInterval struct {
	StartMS                  *int   `json:"start_ms"`
	EndMS                    int    `json:"end_ms"`
	Outcome                  string `json:"outcome"`
	ReferenceSpeaker         string `json:"reference_speaker"`
	DisjointFromConfirmation *bool  `json:"disjoint_from_confirmation"`
}

type voiceEnrollmentTrial struct {
	Speaker      string                   `json:"speaker"`
	Status       string                   `json:"status"`
	Confirmation voiceEnrollmentInterval  `json:"confirmation"`
	Sample       *voiceEnrollmentInterval `json:"sample"`
	Model        struct {
		ID       string `json:"speaker_model_id"`
		Revision string `json:"speaker_model_revision"`
		Quality  string `json:"quality_revision"`
	} `json:"model"`
}

type voiceEnrollmentTrialSummary struct {
	Trials             int      `json:"trials"`
	Registered         int      `json:"registered"`
	Usable             int      `json:"usable"`
	DisjointUsable     int      `json:"usable_with_disjoint_confirmation"`
	UsableRate         *float64 `json:"usable_rate"`
	MixedRate          *float64 `json:"mixed_rate"`
	MultipleVoicesRate *float64 `json:"multiple_speakers_rate"`
	WrongSpeakerRate   *float64 `json:"wrong_speaker_rate"`
}

type enrollmentEvidenceKey struct {
	caseID, speaker string
	startMS, endMS  int
}

func (report voiceAcceptanceReport) validateEnrollmentEvidence(profile *recording.VoiceMatchProfile) error {
	verified := make(map[enrollmentEvidenceKey]bool)
	var trials, registered, usable, disjointUsable, mixed, multipleVoices, wrongSpeaker int
	for caseID, result := range report.Cases {
		for _, trial := range result.EnrollmentTrials {
			if !trial.valid(result.Time.AudioMS) {
				return fmt.Errorf("voice match acceptance report has invalid automatic enrollment evidence in case %q", caseID)
			}
			trials++
			if trial.Sample == nil {
				continue
			}
			registered++
			switch trial.Sample.Outcome {
			case "mixed":
				mixed++
			case "multiple_speakers":
				multipleVoices++
			case "different":
				wrongSpeaker++
			case "same":
				if trial.Confirmation.Outcome == "same" {
					usable++
					if *trial.Sample.DisjointFromConfirmation {
						disjointUsable++
					}
					if slices.Contains(report.EnrollmentCases, caseID) && trial.Model.ID == profile.ModelID &&
						trial.Model.Revision == profile.Revision && trial.Model.Quality == profile.QualityRevision {
						verified[enrollmentEvidenceKey{caseID, trial.Speaker, *trial.Sample.StartMS, trial.Sample.EndMS}] = true
					}
				}
			}
		}
	}
	for alias, probes := range report.CrossDayEvidence {
		for _, probe := range probes {
			if !verified[enrollmentEvidenceKey{probe.EnrollmentCase, alias, *probe.EnrollmentStartMS, probe.EnrollmentEndMS}] {
				return errors.New("voice match acceptance report is missing automatic enrollment evidence for a cross-day sample")
			}
		}
	}
	summary := report.Total.EnrollmentTrials
	if registered == 0 || trials != summary.Trials || registered != summary.Registered || usable != summary.Usable ||
		disjointUsable != summary.DisjointUsable || !matchesEnrollmentRate(summary.UsableRate, usable, trials) ||
		!matchesEnrollmentRate(summary.MixedRate, mixed, registered) || !matchesEnrollmentRate(summary.MultipleVoicesRate, multipleVoices, registered) ||
		!matchesEnrollmentRate(summary.WrongSpeakerRate, wrongSpeaker, registered) {
		return errors.New("voice match acceptance report has inconsistent automatic enrollment metrics")
	}
	return nil
}

func (trial voiceEnrollmentTrial) valid(duration int) bool {
	if strings.TrimSpace(trial.Speaker) == "" || !trial.Confirmation.valid(duration, trial.Speaker) {
		return false
	}
	switch trial.Status {
	case "not_scheduled", "job_failed", "cancelled", "failed", "rejected", "inactive":
		return trial.Sample == nil
	case "registered":
		sample := trial.Sample
		return sample != nil && sample.valid(duration, trial.Speaker) && sample.DisjointFromConfirmation != nil &&
			*sample.DisjointFromConfirmation == (sample.EndMS <= *trial.Confirmation.StartMS || trial.Confirmation.EndMS <= *sample.StartMS) &&
			trial.Model.ID != "" && trial.Model.Revision != "" && trial.Model.Quality != ""
	default:
		return false
	}
}

func (e voiceEnrollmentInterval) valid(duration int, speaker string) bool {
	if !validEvidenceInterval(e.StartMS, e.EndMS, duration) {
		return false
	}
	switch e.Outcome {
	case "same":
		return e.ReferenceSpeaker == speaker
	case "different":
		return e.ReferenceSpeaker != "" && e.ReferenceSpeaker != speaker
	case "mixed", "multiple_speakers", "insufficient_reference":
		return e.ReferenceSpeaker == ""
	default:
		return false
	}
}

func matchesEnrollmentRate(value *float64, count, total int) bool {
	return value != nil && total > 0 && *value == float64(count)/float64(total)
}
