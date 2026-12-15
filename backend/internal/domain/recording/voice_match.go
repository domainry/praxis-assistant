package recording

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	VoiceMatchObject        = "speaker_voice_match"
	ProcessVoiceMatch       = "recording.process_voice_match"
	VoiceMatchAudit         = "recorder.voice_match_processed"
	VoiceMatchRevision      = "17"
	VoiceMatchReadQuery     = "recording.speaker_voice_matches"
	VoiceReference          = "reference"
	VoiceReview             = "review"
	VoiceReviewLowScore     = "low_score"
	VoiceReviewSmallGap     = "small_gap"
	VoiceReviewBoth         = "low_score_and_small_gap"
	VoiceCandidate          = "candidate"
	VoiceUnknown            = "unknown"
	VoiceMatchSkipped       = "skipped"
	VoiceMatchSuperseded    = "superseded"
	VoiceGalleryEmpty       = "recorder.voice_gallery_empty"
	VoiceGallerySingle      = "recorder.voice_gallery_single_contact"
	VoiceSingleSourceLead   = "recorder.voice_single_source_lead"
	VoiceReviewDisagreement = "recorder.voice_review_disagreement"
	VoiceReferenceConflict  = "recorder.voice_reference_conflict"
	VoiceMatchModelMismatch = "recorder.voice_match_model_mismatch"
	VoiceMatchUnavailable   = "recorder.voice_match_unavailable"
	VoiceMatchStale         = "recorder.voice_match_stale"
	FieldConfirmedMatch     = "confirmed_match"
	FieldMatchScore         = "score"
	FieldSecondScore        = "second_score"
	FieldMatchedSamples     = "matched_samples"
	FieldVoiceGallerySHA256 = "gallery_sha256"
	FieldMatchProfile       = "match_profile"
	FieldReviewThreshold    = "review_threshold"
	FieldCandidateThreshold = "candidate_threshold"
	FieldMatchMargin        = "match_margin"
	FieldMatchStatus        = "match_status"
	FieldMatchFailure       = "match_failure"
	FieldMatchID            = "match_id"
	FieldMatchUpdatedAt     = "match_updated_at"
	FieldMatchProbeSegment  = "match_probe_segment"
	FieldMatchProbeStartMS  = "match_probe_start_ms"
	FieldSpeakerLabels      = "speaker_labels"
	ParamRegistered         = "registered"
	ParamActive             = "active"

	FieldVoiceSelectionSHA256 = "selection_sha256"
)

var ErrVoiceMatchStale = errors.New("声纹候选已失效，请重新读取后标注。")

// VoiceMatchSnapshot is the saved suggestion, before rechecking its source
// recording, speaker assignment and consent under lock.
type VoiceMatchSnapshot struct {
	RecordingID  string
	Speaker      string
	UpdatedAt    int64
	Status       string
	FailureCode  string
	ContactID    string
	EnrollmentID string
}

func (m VoiceMatchSnapshot) CanConfirm(recordingID, speaker string, updatedAt int64) bool {
	return m.matchesTarget(recordingID, speaker, updatedAt) &&
		m.allowsShortcut() &&
		m.hasEnrollment()
}

func (m VoiceMatchSnapshot) matchesTarget(recordingID, speaker string, updatedAt int64) bool {
	return m.RecordingID == recordingID && m.Speaker == speaker && m.UpdatedAt == updatedAt
}

func (m VoiceMatchSnapshot) allowsShortcut() bool {
	return DisplayableVoiceMatch(m.Status) && m.FailureCode != VoiceReferenceConflict
}

func (m VoiceMatchSnapshot) hasEnrollment() bool {
	return m.ContactID != "" && m.EnrollmentID != ""
}

type VoiceMatchJob struct {
	AnalysisJobID  string       `json:"analysis_job_id"`
	MatchID        string       `json:"match_id"`
	MatchUpdatedAt string       `json:"match_updated_at"`
	Probes         []VoiceProbe `json:"probes"`
}

type VoiceMatchReference struct {
	EnrollmentID    string
	RecordingID     string
	EmbeddingID     string
	ContactID       string
	Model           ModelSnapshot
	QualityRevision string
	SealedVector    string
}

type VoiceMatchInput struct {
	VoiceprintInput
	References []VoiceMatchReference
}

// VoiceReferenceAudio is resolved only for the winning enrollment, after
// checking ownership, consent and the current assignment again.
type VoiceReferenceAudio struct {
	AnalysisInput
	Timeline CaptureTimeline
	Probe    VoiceProbe
}

type VoiceMatchProfile struct {
	Key             string  `json:"key"`
	ModelID         string  `json:"model_id"`
	Revision        string  `json:"model_revision"`
	QualityRevision string  `json:"quality_version"`
	Review          float64 `json:"review_threshold"`
	Candidate       float64 `json:"candidate_threshold"`
	MinimumGap      float64 `json:"minimum_gap"`
	EvaluationID    string  `json:"evaluation_id"`
}

func (p VoiceMatchProfile) Valid() bool {
	return p.hasCalibrationMetadata() && p.hasOrderedThresholds() && p.hasValidGap()
}

func (p VoiceMatchProfile) hasCalibrationMetadata() bool {
	return fieldText(p.Key).nonBlank(120) && (ModelSnapshot{ID: p.ModelID, Revision: p.Revision}).valid() &&
		fieldText(p.EvaluationID).nonBlank(160) && fieldText(p.QualityRevision).nonBlank(100)
}

func (p VoiceMatchProfile) hasOrderedThresholds() bool {
	return cosineSimilarity(p.Review).valid() && cosineSimilarity(p.Candidate).valid() && p.Review < p.Candidate
}

func (p VoiceMatchProfile) hasValidGap() bool {
	return !math.IsNaN(p.MinimumGap) && p.MinimumGap > 0 && p.MinimumGap <= 2
}

// ReviewReason uses the original scores and cutoffs, including on later reads.
// Incomplete or inconsistent receipts should not suggest a specific reason.
func (p VoiceMatchProfile) ReviewReason(first, second float64) string {
	if !p.hasOrderedThresholds() || !p.hasValidGap() || first < p.Review {
		return ""
	}
	if !cosineSimilarity(first).valid() || !cosineSimilarity(second).valid() || second > first {
		return ""
	}
	lowScore := first < p.Candidate
	smallGap := first-second < p.MinimumGap
	switch {
	case lowScore && smallGap:
		return VoiceReviewBoth
	case lowScore:
		return VoiceReviewLowScore
	case smallGap:
		return VoiceReviewSmallGap
	default:
		return ""
	}
}

func (p VoiceMatchProfile) matches(ref VoiceMatchReference) bool {
	return p.ModelID == ref.Model.ID && p.Revision == ref.Model.Revision && p.QualityRevision == ref.QualityRevision
}

type cosineSimilarity float64

func (score cosineSimilarity) valid() bool {
	return !math.IsNaN(float64(score)) && score >= -1 && score <= 1
}

type VoiceReferenceScore struct {
	Reference   VoiceMatchReference
	Score       float64
	ReviewScore *float64
	ASNormScore *float64
}

func (s VoiceReferenceScore) hasFiniteASNorm() bool {
	return s.ASNormScore != nil && !math.IsNaN(*s.ASNormScore) && !math.IsInf(*s.ASNormScore, 0)
}

func (s VoiceReferenceScore) outranksByASNorm(other VoiceReferenceScore) bool {
	if *s.ASNormScore != *other.ASNormScore {
		return *s.ASNormScore > *other.ASNormScore
	}
	return s.outranksSample(other)
}

func (s VoiceReferenceScore) outranksSample(other VoiceReferenceScore) bool {
	return s.Score > other.Score || (s.Score == other.Score && s.Reference.EnrollmentID < other.Reference.EnrollmentID)
}

type VoiceMatchResult struct {
	Status         string              `json:"status"`
	FailureCode    string              `json:"failure_code,omitempty"`
	Best           VoiceReferenceScore `json:"-"`
	SecondScore    *float64            `json:"-"`
	SampleCount    int                 `json:"-"`
	Probe          VoiceProbe          `json:"-"`
	Profile        *VoiceMatchProfile  `json:"-"`
	GallerySHA256  string              `json:"-"`
	CheckReference bool                `json:"-"`
}

// A single sample cannot provide the independent enrollment evidence used
// by the multi-recording review. Never alter a profiled decision.
func (r VoiceMatchResult) CanCheckReference(probe VoiceMeasurement, configured *VoiceMatchProfile) bool {
	return configured == nil &&
		r.IsSingleSampleReference() &&
		r.HasTraceableSource() &&
		probe.CanReview(r.Best.Reference)
}

func (r VoiceMatchResult) IsSingleSampleReference() bool {
	return r.Profile == nil && r.Status == VoiceReference && r.SampleCount == 1
}

func (r VoiceMatchResult) HasTraceableSource() bool {
	return r.GallerySHA256 != "" && r.Best.Reference.RecordingID != ""
}

func (v VoiceMeasurement) CanReview(ref VoiceMatchReference) bool {
	return v.ConfirmationGuard && v.HasConfiguration() &&
		v.Model == ref.Model && v.QualityRevision == ref.QualityRevision
}

type VoiceMatchOutcome struct {
	Status          string `json:"status"`
	FailureCode     string `json:"failure_code,omitempty"`
	GallerySHA256   string `json:"gallery_sha256,omitempty"`
	SelectionSHA256 string `json:"selection_sha256,omitempty"`
}

func (p VoiceProbe) hasSourceInterval() bool {
	return ValidReference(p.SegmentID) && p.StartMS >= 0 && p.EndMS > p.StartMS
}

func (r VoiceMatchResult) SelectionSHA256() string {
	reference := r.Best.Reference
	probe := r.Probe
	if !ValidReference(reference.EnrollmentID) || !ValidReference(reference.ContactID) ||
		!probe.hasSourceInterval() {
		return ""
	}
	selection := fmt.Sprintf("recorder-voice-match-selection-v1\n%s\n%s\n%s\n%d\n%d\n",
		reference.EnrollmentID, reference.ContactID, probe.SegmentID, probe.StartMS, probe.EndMS)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(selection)))
}

// RankVoiceScores keeps each person's strongest enrolled example and compares
// runners-up only across different people. A calibrated decision requires both a
// matching profile and a score for another contact, as in calibration.
func RankVoiceScores(scores []VoiceReferenceScore, probe VoiceProbe, qualityRevision string, profile *VoiceMatchProfile) VoiceMatchResult {
	raw := rankVoiceScores(scores, probe, qualityRevision, profile)
	if profile != nil {
		return raw
	}
	if normalized, ok := rankByASNorm(scores, raw); ok {
		return normalized
	}
	if raw.FailureCode != VoiceSingleSourceLead || raw.GallerySHA256 == "" {
		return raw
	}
	review := make([]VoiceReferenceScore, len(scores))
	for i, item := range scores {
		if item.ReviewScore == nil || !cosineSimilarity(*item.ReviewScore).valid() || item.Reference.RecordingID == "" {
			return raw
		}
		review[i] = VoiceReferenceScore{Reference: item.Reference, Score: *item.ReviewScore}
	}
	alternative := rankVoiceScores(review, probe, qualityRevision, nil)
	if alternative.GallerySHA256 != raw.GallerySHA256 || alternative.SecondScore == nil ||
		alternative.Best.Reference.ContactID == raw.Best.Reference.ContactID {
		return raw
	}
	// Both supports must beat every other contact, independently of how many
	// utterances were extracted from the same recording.
	for _, item := range review {
		if item.Reference.ContactID == alternative.Best.Reference.ContactID &&
			item.Reference.RecordingID != alternative.Best.Reference.RecordingID && item.Score > *alternative.SecondScore {
			alternative.FailureCode = VoiceReviewDisagreement
			return alternative
		}
	}
	return raw
}

func rankByASNorm(scores []VoiceReferenceScore, raw VoiceMatchResult) (VoiceMatchResult, bool) {
	if len(scores) == 0 || raw.Status != VoiceReference {
		return VoiceMatchResult{}, false
	}
	byContact := make(map[string]VoiceReferenceScore)
	for _, item := range scores {
		if !item.hasFiniteASNorm() || item.Reference.ContactID == "" {
			return VoiceMatchResult{}, false
		}
		id := item.Reference.ContactID
		if current, seen := byContact[id]; !seen || item.outranksByASNorm(current) {
			byContact[id] = item
		}
	}
	if len(byContact) == 0 {
		return VoiceMatchResult{}, false
	}
	var best, second VoiceReferenceScore
	hasBest, hasSecond := false, false
	for _, item := range byContact {
		if !hasBest || item.outranksByASNorm(best) {
			if hasBest {
				second, hasSecond = best, true
			}
			best, hasBest = item, true
			continue
		}
		if !hasSecond || item.outranksByASNorm(second) {
			second, hasSecond = item, true
		}
	}
	result := raw
	result.Best = best
	if hasSecond {
		secondCosine := second.Score
		result.SecondScore = &secondCosine
	}
	if best.Reference.ContactID != raw.Best.Reference.ContactID {
		result.FailureCode = VoiceReviewDisagreement
	}
	return result, true
}

func rankVoiceScores(scores []VoiceReferenceScore, probe VoiceProbe, qualityRevision string, profile *VoiceMatchProfile) VoiceMatchResult {
	groups := make(map[string]VoiceReferenceScore)
	counts := make(map[string]int)
	references := make([]string, 0, len(scores))
	completeGallery := true
	calibrated := profile != nil && profile.Valid() && profile.QualityRevision == qualityRevision
	for _, score := range scores {
		reference := score.Reference
		id := reference.ContactID
		if id == "" || !cosineSimilarity(score.Score).valid() {
			continue
		}
		completeGallery = completeGallery && reference.EnrollmentID != "" && reference.EmbeddingID != ""
		references = append(references, fmt.Sprintf("%q:%q:%q\n", reference.EnrollmentID, reference.EmbeddingID, id))
		if calibrated && !profile.matches(reference) {
			calibrated = false
		}
		current, seen := groups[id]
		if !seen || score.outranksSample(current) {
			groups[id] = score
		}
		counts[id]++
	}
	best := make([]VoiceReferenceScore, 0, len(groups))
	for _, item := range groups {
		best = append(best, item)
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].Score == best[j].Score {
			return best[i].Reference.ContactID < best[j].Reference.ContactID
		}
		return best[i].Score > best[j].Score
	})
	if len(best) == 0 {
		return VoiceMatchResult{Status: VoiceUnknown, FailureCode: VoiceGalleryEmpty, Probe: probe}
	}
	top := best[0]
	result := VoiceMatchResult{
		Status: VoiceReference, Best: top, SampleCount: counts[top.Reference.ContactID], Probe: probe,
	}
	if completeGallery {
		// Embedding records are immutable. Opaque IDs bind all scored samples
		// without retaining their vectors, audio, or similarity scores.
		sort.Strings(references)
		result.GallerySHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(references, ""))))
	}
	if len(best) == 1 {
		result.FailureCode = VoiceGallerySingle
		return result
	}
	result.SecondScore = &best[1].Score
	if calibrated {
		result.Profile = profile
		switch {
		case top.Score < profile.Review:
			result.Status = VoiceUnknown
		case profile.ReviewReason(top.Score, *result.SecondScore) != "":
			result.Status = VoiceReview
		default:
			result.Status = VoiceCandidate
		}
	}
	if DisplayableVoiceMatch(result.Status) && result.SampleCount > 1 && singleSourceLead(scores, top, best[1].Score) {
		result.FailureCode = VoiceSingleSourceLead
	}
	return result
}

// Compare the leader's other recordings to the same competing score. Multiple
// utterances in the winning recording do not independently support the lead.
// This is a listening cue only. It never changes a calibrated decision.
func singleSourceLead(scores []VoiceReferenceScore, top VoiceReferenceScore, runnerUp float64) bool {
	if top.Score <= runnerUp || top.Reference.RecordingID == "" {
		return false
	}
	hasOther := false
	for _, item := range scores {
		ref := item.Reference
		if ref.ContactID != top.Reference.ContactID || ref.RecordingID == top.Reference.RecordingID || !cosineSimilarity(item.Score).valid() {
			continue
		}
		if ref.RecordingID == "" || item.Score > runnerUp {
			return false
		}
		hasOther = true
	}
	return hasOther
}

func DisplayableVoiceMatch(status string) bool {
	switch status {
	case VoiceReference, VoiceReview, VoiceCandidate:
		return true
	default:
		return false
	}
}
