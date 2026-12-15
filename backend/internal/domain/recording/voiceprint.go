package recording

import (
	"errors"
	"math"
	"sort"
	"time"
)

const (
	VoiceprintDimensions       = 192
	ResNetVoiceprintDimensions = 256
	DualVoiceprintDimensions   = 384
	QuadVoiceprintDimensions   = 832
	VoiceprintEncoding         = "aesgcm_l2_f32le_v1"
	MinVoiceSampleMS           = 2200
	MaxVoiceSampleMS           = 12000
	MinVoicedMS                = 1800
	VoiceProbeBatchSize        = 4
	MaxVoiceProbes             = 2 * VoiceProbeBatchSize
	MaxVoiceGapMS              = 300
	VoiceOnsetGuardMS          = 300

	VoiceEnrollmentObject         = "voiceprint_enrollment"
	VoiceEmbeddingObject          = "voiceprint_embedding"
	ProcessVoiceprint             = "recording.process_voiceprint"
	RevokeVoiceConsent            = "contact.revoke_voice_consent"
	PurgeRevokedVoiceprints       = "contact.purge_revoked_voiceprints"
	ProcessVoiceprintPurge        = "contact.process_voiceprint_purge"
	VoiceprintAudit               = "recorder.voiceprint_processed"
	VoiceConsentAudit             = "recorder.voiceprint_consent_revoked"
	VoicePurgeAudit               = "recorder.revoked_voiceprints_purged"
	VoicePurgeRequestedAudit      = "recorder.voiceprint_purge_requested"
	VoiceprintRevision            = "1"
	VoiceprintProcessRevision     = "18"
	VoicePurgeJobRevision         = "3"
	VoicePurgeRequestRevision     = "2"
	CodeVoiceConfigurationChanged = "recorder.voice_configuration_changed"

	FieldVoiceAuthorizedAt           = "voice_authorized_at"
	FieldVoiceConsentSource          = "voice_consent_source"
	FieldVoiceConsentEpoch           = "voice_consent_epoch"
	FieldAssignment                  = "assignment"
	FieldEnrollment                  = "enrollment"
	FieldSourceSegment               = "source_segment"
	FieldConfirmationDefaultOccasion = "confirmation_default_occasion"
	FieldVoiceConfirmationSegment    = "confirmation_segment_id"
	FieldVoiceProbes                 = "probes"
	FieldVoiceQuality                = "voice_quality"
	FieldQualityRevision             = "quality_revision"
	FieldVoiceActivity               = "voiced_ms"
	FieldVectorEncoding              = "vector_encoding"
	FieldVoiceVector                 = "vector_f32le"
	FieldDeletedVectors              = "deleted_vectors"
	FieldVoicePurgeEpoch             = "voice_purge_epoch"
	FieldVoicePurgeStatus            = "voice_purge_status"
	FieldVoicePurgeCount             = "voice_purge_count"
	FieldConsentEpoch                = "consent_epoch"
	FieldAuthorizedAt                = "authorized_at"
	FieldRecordingTitle              = "recording_title"
	FieldSceneName                   = "scene_name"
	FieldOccasionStartsAt            = "occasion_starts_at"
	FieldRetainedOwner               = "retained_owner"
	FieldVoiceEnrollmentStatus       = "voice_enrollment_status"
	FieldVoiceEnrollmentFailure      = "voice_enrollment_failure"
	FieldVoiceSourceSegment          = "voice_source_segment"
	FieldVoiceSourceStartMS          = "voice_source_start_ms"
	FieldVoiceSourceEndMS            = "voice_source_end_ms"

	VoiceConsentFromLabel     = "speaker_label"
	VoiceConsentMissing       = "needs_consent"
	VoiceRegistered           = "registered"
	VoiceRejected             = "rejected"
	VoiceCancelled            = "cancelled"
	VoiceNoCandidate          = "recorder.voice_sample_unavailable"
	VoiceSampleQuality        = "recorder.voice_sample_low_quality"
	VoiceSampleOverlap        = "recorder.voice_sample_overlap"
	VoiceSampleTurn           = "recorder.voice_sample_speaker_turn"
	VoiceSampleOverlapAndTurn = "recorder.voice_sample_overlap_and_turn"
	VoiceConfirmationChanged  = "recorder.voice_confirmation_changed"
	VoiceConfirmationConflict = "recorder.voice_confirmation_conflict"
	VoiceExtractionFailed     = "recorder.voice_extraction_failed"
	VoiceVaultUnavailable     = "recorder.voice_key_unavailable"
	VoiceConsentInvalid       = "recorder.voice_consent_invalid"
	VoicePurgeConfirm         = "recorder.voice_purge_confirmation_required"
	VoicePurgeIdle            = "idle"
	VoicePurgeSucceeded       = "succeeded"
	VoicePurgeSkipped         = "skipped"
	VoiceprintsQuery          = "recording.voiceprints"
	ParamEnrollmentStatus     = "enrollment_status"
	ParamAuthorizationStart   = "authorization_start"
	ParamShowVoiceEnrollment  = "show_voice_enrollment"
	RecordingSpeakersQuery    = "recording.confirmed_speakers"
)

var ErrVoiceConsentChanged = errors.New("声纹授权状态已变化，请重新读取。")
var ErrVoicePurgeConfirm = errors.New("请确认永久删除已撤权的声纹向量。")

type RevokeVoiceInput struct {
	ContactID     string `json:"contact_id"`
	ExpectedEpoch int64  `json:"expected_epoch"`
}

type PurgeVoiceprintInput struct {
	ContactID     string `json:"contact_id"`
	ExpectedEpoch int64  `json:"expected_epoch"`
	Confirmed     bool   `json:"confirmed"`
	RetryOnly     bool   `json:"retry_only,omitempty"`
}

type PurgeVoiceprintResult struct {
	Status         string `json:"status"`
	DeletedVectors int64  `json:"deleted_vectors"`
}

type VoicePurgeJob struct {
	Cutoff int64  `json:"cutoff_epoch"`
	Cursor string `json:"cursor,omitempty"`
}

type VoicePurgeState struct {
	ConsentEpoch    int64
	RequestedEpoch  int64
	Status          string
	DeletedVectors  int64
	CanRetry        bool
	ContactDeleting bool
}

func (state VoicePurgeState) HasPurgeRequest(epoch int64) bool {
	return state.RequestedEpoch == epoch && state.ConsentEpoch > 1 && state.hasRetryableStatus()
}

func (state VoicePurgeState) hasRetryableStatus() bool {
	return state.Status == string(Queued) || state.Status == VoicePurgeSucceeded
}

func (state VoicePurgeState) CanProcess(job VoicePurgeJob) bool {
	return !state.ContactDeleting && state.acceptsCutoff(job.Cutoff) && state.Status == string(Queued)
}

func (state VoicePurgeState) acceptsCutoff(cutoff int64) bool {
	return cutoff > 1 && cutoff == state.RequestedEpoch && cutoff <= state.ConsentEpoch
}

func CanRetryVoicePurge(status, updatedAt string, now time.Time) bool {
	return status == string(Queued) && cleanupStalled(updatedAt, now)
}

type VoiceConsentState struct {
	ContactID  string
	Epoch      int64
	Authorized bool
	Active     bool
}

type VoiceprintJob struct {
	EnrollmentID          string `json:"enrollment_id"`
	Attempt               int64  `json:"attempt"`
	ConfirmationSegmentID string `json:"confirmation_segment_id"`
	ConfirmationStartMS   int64  `json:"confirmation_start_ms"`
	ConfirmationEndMS     int64  `json:"confirmation_end_ms"`
}

type VoiceprintSegment struct {
	ID      string
	Speaker string
	StartMS int64
	EndMS   int64
}

func (job VoiceprintJob) Confirms(segment VoiceprintSegment, speaker string) bool {
	return ValidReference(job.ConfirmationSegmentID) && segment.ID == job.ConfirmationSegmentID &&
		segment.spokenBy(speaker) && segment.hasValidTiming() && job.matchesConfirmationBounds(segment)
}

func (s VoiceprintSegment) spokenBy(speaker string) bool {
	return speaker != "" && s.Speaker == speaker
}

func (s VoiceprintSegment) hasValidTiming() bool {
	return s.StartMS >= 0 && s.EndMS > s.StartMS
}

func (s VoiceprintSegment) otherSpeaker(speaker string) bool {
	return s.Speaker != "" && s.Speaker != speaker
}

func (s VoiceprintSegment) within(start, end int64) bool {
	return (AudioInterval{s.StartMS, s.EndMS}).within(start, end)
}

func (job VoiceprintJob) matchesConfirmationBounds(segment VoiceprintSegment) bool {
	return segment.StartMS == job.ConfirmationStartMS && segment.EndMS == job.ConfirmationEndMS
}

type VoiceProbe struct {
	SegmentID string `json:"segment_id"`
	StartMS   int64  `json:"start_ms"`
	EndMS     int64  `json:"end_ms"`
}

func (p VoiceProbe) Duration() int64 { return p.EndMS - p.StartMS }

// A nested tail is a fallback, never an independent candidate for ranking.
func (p VoiceProbe) IsTailOf(parent VoiceProbe) bool {
	return p.SegmentID != parent.SegmentID && p.EndMS == parent.EndMS &&
		p.leavesEnoughSpeech(parent)
}

func (p VoiceProbe) leavesEnoughSpeech(parent VoiceProbe) bool {
	return p.StartMS-parent.StartMS >= MinVoiceSampleMS && p.Duration() >= MinVoiceSampleMS
}

func (p VoiceProbe) contains(other VoiceProbe) bool {
	return other.Duration() > 0 && p.StartMS <= other.StartMS && other.EndMS <= p.EndMS
}

func (p VoiceProbe) CanNarrowToConfirmation(other VoiceProbe) bool {
	// A sample that already starts on the confirmed utterance keeps its
	// additional qualified speech for matching in later recordings.
	return p.SegmentID != other.SegmentID && p.contains(other) && other.Duration() < p.Duration()
}

func (p VoiceProbe) sameSource(other VoiceProbe) bool {
	return p.SegmentID != "" && p.SegmentID == other.SegmentID
}

// CanTrimOnset limits the adjustment to the first tenth of an already
// qualified sample. It cannot move the sample to another source utterance.
func (p VoiceProbe) CanTrimOnset(other VoiceProbe) bool {
	return p.sameSource(other) && p.Duration() >= 10*VoiceOnsetGuardMS &&
		other.StartMS == p.StartMS+VoiceOnsetGuardMS && other.EndMS == p.EndMS
}

// AllowsProbeOccasion restricts a sample to a continuous part of the recording
// touched by the confirmed utterance. Two disjoint default parts are distinct.
func (job VoiceprintJob) AllowsProbeOccasion(probe VoiceProbe, durationMS int64, ranges []OccasionRange) bool {
	start, end := occasionBoundsAt(ranges, probe.StartMS, durationMS)
	return probe.within(start, end) && job.hasValidConfirmation(durationMS) &&
		start < job.ConfirmationEndMS && end > job.ConfirmationStartMS
}

func (p VoiceProbe) within(start, end int64) bool {
	return (AudioInterval{p.StartMS, p.EndMS}).within(start, end)
}

func (job VoiceprintJob) hasValidConfirmation(durationMS int64) bool {
	return (AudioInterval{job.ConfirmationStartMS, job.ConfirmationEndMS}).within(0, durationMS)
}

func (job VoiceprintJob) OccasionProbes(segments []VoiceprintSegment, speaker string, durationMS int64, ranges []OccasionRange, timeline CaptureTimeline) []VoiceProbe {
	return voiceProbes(segments, speaker, durationMS, ranges, timeline, &job, true)
}

// OnsetProbe is only a possible refinement. The original must win the normal
// selection, and the waveform must remain active across the transcript boundary.
func (job VoiceprintJob) OnsetProbe(segments []VoiceprintSegment, speaker string, durationMS int64, ranges []OccasionRange, timeline CaptureTimeline, probes []VoiceProbe) VoiceProbe {
	start := job.ConfirmationStartMS
	left, right := occasionBoundsAt(ranges, start, durationMS)
	if start-left < VoiceOnsetGuardMS || job.ConfirmationEndMS-start < MinVoicedMS ||
		timeline.CrossesGap(start-VoiceOnsetGuardMS, start+VoiceOnsetGuardMS) {
		return VoiceProbe{}
	}
	var candidate VoiceProbe
	for _, probe := range probes {
		if probe.SegmentID == job.ConfirmationSegmentID && probe.StartMS == start {
			trimmed := probe
			trimmed.StartMS += VoiceOnsetGuardMS
			if probe.CanTrimOnset(trimmed) {
				candidate = trimmed
				break
			}
		}
	}
	if candidate.SegmentID == "" {
		return VoiceProbe{}
	}
	var confirmed, another bool
	for _, segment := range segments {
		if job.Confirms(segment, speaker) {
			confirmed = true
		}
		if segment.otherSpeaker(speaker) && segment.within(left, right) &&
			!timeline.CrossesGap(min(segment.StartMS, start), max(segment.EndMS, candidate.EndMS)) {
			another = true
		}
		if confirmed && another {
			return candidate
		}
	}
	return VoiceProbe{}
}

func (job VoiceprintJob) ConfirmedProbe(segments []VoiceprintSegment, speaker string, durationMS int64, ranges []OccasionRange, timeline CaptureTimeline) VoiceProbe {
	if job.ConfirmationEndMS-job.ConfirmationStartMS < MinVoiceSampleMS {
		return VoiceProbe{}
	}
	var relevant []VoiceprintSegment
	for _, segment := range segments {
		if job.Confirms(segment, speaker) || segment.Speaker != speaker &&
			segment.StartMS < job.ConfirmationEndMS && segment.EndMS > job.ConfirmationStartMS {
			relevant = append(relevant, segment)
		}
	}
	probes := voiceProbes(relevant, speaker, durationMS, ranges, timeline, &job, false)
	if len(probes) == 0 {
		return VoiceProbe{}
	}
	return probes[0]
}

// VoiceProbes groups nearby sentences with the same local speaker inside each
// occasion. Unknown and different speakers block overlapping candidate audio.
func VoiceProbes(segments []VoiceprintSegment, speaker string, durationMS int64, ranges []OccasionRange, timeline CaptureTimeline) []VoiceProbe {
	return voiceProbes(segments, speaker, durationMS, ranges, timeline, nil, true)
}

type voiceProbeGroup struct {
	span    VoiceProbe
	sources []VoiceprintSegment
}

func (group voiceProbeGroup) isSoleProbe(probes []VoiceProbe) bool {
	return len(probes) == 1 && probes[0] == group.span
}

func voiceProbes(segments []VoiceprintSegment, speaker string, durationMS int64, ranges []OccasionRange, timeline CaptureTimeline, confirmation *VoiceprintJob, allowOverlapTrim bool) []VoiceProbe {
	if speaker != "" && len(ranges) != 0 {
		segments = splitVoiceSegmentsAtOccasions(segments, speaker, durationMS, ranges, timeline)
	}
	var blocked []VoiceProbe
	var groups []voiceProbeGroup
	var group voiceProbeGroup
	for _, segment := range segments {
		if segment.StartMS < 0 || segment.EndMS <= segment.StartMS || segment.EndMS > durationMS {
			continue
		}
		_, fits := ResolveOccasionRange(ranges, segment.StartMS, segment.EndMS)
		if segment.Speaker != speaker || speaker == "" || !fits || timeline.CrossesGap(segment.StartMS, segment.EndMS) {
			if last := len(blocked) - 1; last >= 0 && blocked[last].EndMS >= segment.StartMS {
				blocked[last].EndMS = max(blocked[last].EndMS, segment.EndMS)
			} else {
				blocked = append(blocked, VoiceProbe{StartMS: segment.StartMS, EndMS: segment.EndMS})
			}
			if group.span.SegmentID != "" {
				groups = append(groups, group)
				group = voiceProbeGroup{}
			}
			continue
		}
		end := max(group.span.EndMS, segment.EndMS)
		_, fits = ResolveOccasionRange(ranges, group.span.StartMS, end)
		if group.span.SegmentID == "" || segment.StartMS-group.span.EndMS > MaxVoiceGapMS || !fits || timeline.CrossesGap(group.span.StartMS, end) {
			if group.span.SegmentID != "" {
				groups = append(groups, group)
			}
			group = voiceProbeGroup{span: VoiceProbe{SegmentID: segment.ID, StartMS: segment.StartMS, EndMS: segment.EndMS}}
		} else {
			group.span.EndMS = end
		}
		group.sources = append(group.sources, segment)
	}
	if group.span.SegmentID != "" {
		groups = append(groups, group)
	}

	var primary, tails, interior []VoiceProbe
	for _, group := range groups {
		var eligible []VoiceProbe
		for _, probe := range group.windows() {
			if confirmation != nil && !confirmation.AllowsProbeOccasion(probe, durationMS, ranges) {
				continue
			}
			first := sort.Search(len(blocked), func(i int) bool { return blocked[i].EndMS > probe.StartMS })
			if first < len(blocked) && blocked[first].StartMS < probe.EndMS {
				continue
			}
			eligible = append(eligible, probe)
		}
		if len(eligible) == 0 {
			continue
		}
		primary = append(primary, eligible[0])
		if last := len(eligible) - 1; last > 0 {
			tails = append(tails, eligible[last])
			interior = append(interior, eligible[1:last]...)
		}
	}
	// Keep one candidate per distinct utterance group before using the rest
	// of the inference budget on later parts of the same group.
	sort.SliceStable(primary, func(i, j int) bool { return primary[i].Duration() > primary[j].Duration() })
	// A second batch is reserved for separate utterances. More windows
	// of the same speech or overlap trims cannot enter the fallback.
	if len(primary) > VoiceProbeBatchSize {
		return primary[:min(len(primary), MaxVoiceProbes)]
	}
	probes := append(append(primary, tails...), interior...)
	// A short recording can be reduced to one merged run even when the
	// waveform contains a long pause. Keep at most one later sentence boundary
	// for acoustic verification. Never derive it from a trim or across labels.
	if len(groups) == 1 && len(blocked) == 0 && groups[0].isSoleProbe(probes) {
		if tail, ok := groups[0].pausedTail(); ok && (confirmation == nil ||
			confirmation.AllowsProbeOccasion(tail, durationMS, ranges)) {
			probes = append(probes, tail)
		}
	}
	if len(probes) == 0 && allowOverlapTrim {
		for _, group := range groups {
			for _, probe := range group.windowsOutsideKnownOverlap(blocked) {
				if confirmation == nil || confirmation.AllowsProbeOccasion(probe, durationMS, ranges) {
					probes = append(probes, probe)
				}
			}
		}
		sort.SliceStable(probes, func(i, j int) bool { return probes[i].Duration() > probes[j].Duration() })
	}
	return probes[:min(len(probes), VoiceProbeBatchSize)]
}

func (group voiceProbeGroup) pausedTail() (VoiceProbe, bool) {
	var tail VoiceProbe
	end := group.span.StartMS
	for _, source := range group.sources {
		if source.StartMS > end {
			next := VoiceProbe{SegmentID: source.ID, StartMS: source.StartMS, EndMS: group.span.EndMS}
			if next.IsTailOf(group.span) {
				tail = next
			}
		}
		end = max(end, source.EndMS)
	}
	return tail, tail.SegmentID != ""
}

func splitVoiceSegmentsAtOccasions(segments []VoiceprintSegment, speaker string, durationMS int64, ranges []OccasionRange, timeline CaptureTimeline) []VoiceprintSegment {
	var parts []VoiceprintSegment
	for i, segment := range segments {
		_, fits := ResolveOccasionRange(ranges, segment.StartMS, segment.EndMS)
		if fits || segment.Speaker != speaker || !segment.within(0, durationMS) || timeline.CrossesGap(segment.StartMS, segment.EndMS) {
			if parts != nil {
				parts = append(parts, segment)
			}
			continue
		}
		if parts == nil {
			parts = append(make([]VoiceprintSegment, 0, len(segments)+1), segments[:i]...)
		}
		for start := segment.StartMS; start < segment.EndMS; {
			_, boundary := occasionBoundsAt(ranges, start, durationMS)
			part := segment
			part.StartMS, part.EndMS = start, min(boundary, segment.EndMS)
			parts = append(parts, part)
			start = part.EndMS
		}
	}
	if parts == nil {
		return segments
	}
	// A later fragment can follow another speaker's start. Restore time order
	// so that those competing intervals still block candidate audio.
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].StartMS < parts[j].StartMS })
	return parts
}

func (group voiceProbeGroup) windowsOutsideKnownOverlap(blocked []VoiceProbe) []VoiceProbe {
	first := sort.Search(len(blocked), func(i int) bool { return blocked[i].EndMS > group.span.StartMS })
	if first == len(blocked) || blocked[first].StartMS >= group.span.EndMS {
		return nil
	}
	// Keep candidate audio contiguous. The existing acoustic checks run after
	// these transcript boundaries have been trimmed with the same margin as
	// independent speaker activity.
	part := group
	var probes []VoiceProbe
	for _, block := range blocked[first:] {
		if block.StartMS >= group.span.EndMS {
			break
		}
		part.span.EndMS = block.StartMS - voiceActivityTrimMarginMS
		probes = append(probes, part.windows()...)
		part.span.StartMS = max(part.span.StartMS, block.EndMS+voiceActivityTrimMarginMS)
	}
	part.span.EndMS = group.span.EndMS
	return append(probes, part.windows()...)
}

func (group voiceProbeGroup) windows() []VoiceProbe {
	duration := group.span.Duration()
	if duration < MinVoiceSampleMS {
		return nil
	}
	count, remainder := duration/MaxVoiceSampleMS, duration%MaxVoiceSampleMS
	if remainder >= MinVoiceSampleMS {
		count++
	}
	choices := min(count, VoiceProbeBatchSize)
	probes := make([]VoiceProbe, 0, choices)
	for i := int64(0); i < choices; i++ {
		// Include the first and last window, even when a long run has more
		// windows than the inference budget allows.
		index := i * (count - 1) / max(1, choices-1)
		start := group.span.StartMS + index*MaxVoiceSampleMS
		if i > 0 && index == count-1 && remainder < MinVoiceSampleMS {
			// Move the last full window forward to include a short remainder
			// without taking any audio from a preceding candidate.
			start = group.span.EndMS - MaxVoiceSampleMS
		}
		end := min(start+MaxVoiceSampleMS, group.span.EndMS)
		for _, source := range group.sources {
			if source.EndMS <= start {
				continue
			}
			start = max(start, source.StartMS)
			if end-start >= MinVoiceSampleMS {
				probes = append(probes, VoiceProbe{SegmentID: source.ID, StartMS: start, EndMS: end})
			}
			break
		}
	}
	return probes
}

type VoiceMeasurement struct {
	Model                ModelSnapshot
	QualityRevision      string
	Quality              float64
	VoicedMS             int64
	LowLevel             bool
	IsolatedPriorOverlap bool
	TailCheckAllowed     bool
	ConfirmationGuard    bool
	Coefficients         []float64
}

func (v VoiceMeasurement) HasConfiguration() bool {
	return v.Model.valid() && fieldText(v.QualityRevision).nonBlank(100)
}

func (v VoiceMeasurement) hasValidQuality() bool {
	return !math.IsNaN(v.Quality) && v.Quality >= 0 && v.Quality <= 1
}

func (v VoiceMeasurement) hasEnoughSpeech(probe VoiceProbe) bool {
	return v.VoicedMS >= MinVoicedMS && v.VoicedMS <= probe.Duration()
}

func ValidVoiceprintDimensions(n int) bool {
	switch n {
	case VoiceprintDimensions, ResNetVoiceprintDimensions, DualVoiceprintDimensions, QuadVoiceprintDimensions:
		return true
	default:
		return false
	}
}

func (v VoiceMeasurement) hasValidMetadata() bool {
	return ValidVoiceprintDimensions(len(v.Coefficients)) && v.HasConfiguration() && v.hasValidQuality()
}

func (v VoiceMeasurement) ValidFor(probe VoiceProbe) bool {
	if !v.hasValidMetadata() || !v.hasEnoughSpeech(probe) {
		return false
	}
	sum := 0.0
	for _, coefficient := range v.Coefficients {
		if math.IsNaN(coefficient) || math.IsInf(coefficient, 0) || math.Abs(coefficient) > 1 {
			return false
		}
		sum += coefficient * coefficient
	}
	return math.Abs(sum-1) <= 0.001
}

type VoiceprintInput struct {
	AnalysisInput
	Probes []VoiceProbe
	// The verified utterance can be too short to enroll. It is only evidence
	// for checking a conflict, never another candidate for selection.
	Confirmation      VoiceProbe
	ConfirmedProbe    VoiceProbe
	OnsetProbe        VoiceProbe
	Timeline          CaptureTimeline
	SpeakerClustering string
}

func (input VoiceprintInput) IsConfirmationProbe(probe VoiceProbe) bool {
	return probe == input.ConfirmedProbe || probe == input.OnsetProbe
}

type VoiceprintSample struct {
	Probe       VoiceProbe
	Measurement VoiceMeasurement
	Vector      string
}

type VoiceprintOutcome struct {
	Status                string        `json:"status"`
	FailureCode           string        `json:"failure_code,omitempty"`
	EnrollmentID          string        `json:"enrollment,omitempty"`
	ConfirmationSegmentID string        `json:"confirmation_segment_id,omitempty"`
	Probes                *[]VoiceProbe `json:"probes,omitempty"`
}

func (out VoiceprintOutcome) NeedsFinalization() bool {
	return out.Status == VoiceCancelled || (out.Status == string(Failed) && out.FailureCode == VoiceConfirmationChanged)
}
