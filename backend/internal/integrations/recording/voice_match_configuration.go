package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const (
	// The inference evaluator owns these versions and the corresponding report fields.
	voiceCalibrationReportVersion = 5
	calibrationVectorSource       = "runtime_stored_embedding"
	calibrationProbeSource        = "runtime_selected_receipts"
	voiceAcceptanceReportVersion  = 18
	maxVoiceReportBytes           = 16 << 20
	longSessionMinMS              = 30 * 60_000
	longSessionMaxMS              = 60 * 60_000
)

type voiceCalibrationReport struct {
	Version           int                          `json:"version"`
	Status            string                       `json:"status"`
	ProbeSource       string                       `json:"probe_source"`
	EnrollmentVectors string                       `json:"enrollment_vector_source"`
	ReferenceCorpus   string                       `json:"reference_corpus_sha256"`
	EvaluationID      string                       `json:"evaluation_id"`
	EnrollmentGallery string                       `json:"enrollment_gallery_sha256"`
	ModelID           string                       `json:"model_id"`
	ModelRevision     string                       `json:"model_revision"`
	QualityRevision   string                       `json:"quality_version"`
	CalibrationWAVs   []string                     `json:"calibration_wav_sha256"`
	ValidationWAVs    []string                     `json:"validation_wav_sha256"`
	Profile           *recording.VoiceMatchProfile `json:"profile"`
	Limits            voiceCalibrationLimits       `json:"limits"`
	Calibration       voiceCalibrationStage        `json:"calibration"`
	Validation        voiceCalibrationStage        `json:"validation"`
}

type crossDayVoiceEvidence struct {
	EnrollmentCase    string `json:"enrollment_case"`
	EnrollmentStartMS *int   `json:"enrollment_start_ms"`
	EnrollmentEndMS   int    `json:"enrollment_end_ms"`
	ProbeStartMS      *int   `json:"probe_start_ms"`
	ProbeEndMS        int    `json:"probe_end_ms"`
}

type longSessionCaptureEvidence struct {
	SourceRecordingSHA256 string `json:"source_recording_sha256"`
	LongestContinuousMS   int    `json:"longest_continuous_ms"`
}

type longGapVoiceProbe struct {
	Label            string `json:"speaker_label"`
	ReferenceSpeaker string `json:"reference_speaker"`
	IdentityOutcome  string `json:"identity_outcome"`
	StartMS          *int   `json:"start_ms"`
	EndMS            int    `json:"end_ms"`
	Window           *int   `json:"window"`
	InputStartMS     *int   `json:"input_start_ms"`
	InputEndMS       int    `json:"input_end_ms"`
}

type longGapBoundary struct {
	AfterWindow             *int     `json:"after_window"`
	OverlapMS               []int    `json:"input_overlap_ms"`
	SharedReferenceSpeakers []string `json:"shared_reference_speakers"`
}

type longGapVoiceEvidence struct {
	Speaker  string              `json:"speaker"`
	GapMS    *int                `json:"gap_ms"`
	Boundary longGapBoundary     `json:"unshared_boundary"`
	Probes   []longGapVoiceProbe `json:"probes"`
}

type voiceAcceptanceCase struct {
	Time struct {
		AudioMS int `json:"audio_ms"`
	} `json:"time"`
	WindowBoundsMS            []*int                     `json:"window_bounds_ms"`
	LongGapEvidence           []longGapVoiceEvidence     `json:"long_gap_identity"`
	VoiceMatchProbes          []longGapVoiceProbe        `json:"voice_match_probes"`
	Identity                  *voiceProductIdentity      `json:"identity"`
	IdentityCondition         *voiceCalibrationCondition `json:"identity_condition"`
	IdentityPeople            map[string]string          `json:"identity_people"`
	IdentityUnresolvedReasons map[string]map[string]int  `json:"identity_unresolved_reasons"`
	EnrollmentTrials          []voiceEnrollmentTrial     `json:"enrollment_trials"`
}

type voiceAcceptanceReport struct {
	Version             int                                         `json:"version"`
	Scope               string                                      `json:"scope"`
	Corpus              string                                      `json:"corpus_sha256"`
	ProfileKey          string                                      `json:"voice_profile"`
	Gallery             string                                      `json:"identity_gallery_sha256"`
	GallerySources      string                                      `json:"identity_gallery_sources_sha256"`
	QualityRevision     string                                      `json:"identity_gallery_quality_version"`
	CrossDayEvidence    map[string]map[string]crossDayVoiceEvidence `json:"cross_day_identity"`
	EnrollmentCases     []string                                    `json:"enrollment_cases"`
	LongSessionEvidence map[string]longSessionCaptureEvidence       `json:"long_session_capture"`
	Cases               map[string]voiceAcceptanceCase              `json:"cases"`
	VerifiedAudio       map[string]int                              `json:"verified_audio_sources"`
	Parameters          struct {
		ModelID       string   `json:"speaker_model_id"`
		ModelRevision string   `json:"speaker_model_revision"`
		Review        *float64 `json:"review_threshold"`
		Candidate     *float64 `json:"candidate_threshold"`
		MinimumGap    *float64 `json:"match_margin"`
	} `json:"voice_profile_parameters"`
	Calibration struct {
		EvaluationID      string                      `json:"evaluation_id"`
		ReportDigest      string                      `json:"report_sha256"`
		EnrollmentGallery string                      `json:"enrollment_gallery_sha256"`
		DeviceDistances   []voiceCalibrationCondition `json:"device_distances"`
		Limits            voiceCalibrationLimits      `json:"limits"`
	} `json:"voice_calibration"`
	Total struct {
		EnrollmentTrials voiceEnrollmentTrialSummary `json:"enrollment_trials"`
		Identity         struct {
			Known           int `json:"known"`
			Unknown         int `json:"unknown"`
			KnownProfiled   int `json:"known_profiled"`
			UnknownProfiled int `json:"unknown_profiled"`
		} `json:"identity"`
		LongGapIdentity struct {
			Pairs                 int `json:"pairs"`
			BothCorrect           int `json:"both_correct"`
			WithMisidentification int `json:"with_misidentification"`
		} `json:"long_gap_identity"`
	} `json:"total"`
}

func matchProfileFromEnvironment() (*recording.VoiceMatchProfile, error) {
	profilePath := strings.TrimSpace(os.Getenv("RECORDER_VOICE_MATCH_PROFILE_FILE"))
	calibrationPath := strings.TrimSpace(os.Getenv("RECORDER_VOICE_MATCH_CALIBRATION_REPORT_FILE"))
	acceptancePath := strings.TrimSpace(os.Getenv("RECORDER_VOICE_MATCH_ACCEPTANCE_REPORT_FILE"))
	if profilePath != "" {
		if os.Getenv("APP_ENV") != "development" {
			return nil, errors.New("RECORDER_VOICE_MATCH_PROFILE_FILE is only available in development")
		}
		if calibrationPath != "" || acceptancePath != "" {
			return nil, errors.New("configure either a development voice match profile or the two voice match reports")
		}
		return loadMatchProfile(profilePath)
	}
	if calibrationPath == "" && acceptancePath == "" {
		return nil, nil
	}
	if calibrationPath == "" || acceptancePath == "" {
		return nil, errors.New("voice match thresholds require both calibration and full acceptance reports")
	}
	return loadAcceptedMatchProfile(calibrationPath, acceptancePath)
}

func loadAcceptedMatchProfile(calibrationPath, acceptancePath string) (*recording.VoiceMatchProfile, error) {
	var calibration voiceCalibrationReport
	digest, err := readVoiceMatchReport(calibrationPath, &calibration)
	if err != nil {
		return nil, fmt.Errorf("voice match calibration report: %w", err)
	}
	profile := calibration.Profile
	if calibration.Version != voiceCalibrationReportVersion || calibration.Status != "passed" ||
		calibration.ProbeSource != calibrationProbeSource || calibration.EnrollmentVectors != calibrationVectorSource ||
		!recording.SHA256(calibration.ReferenceCorpus) ||
		!recording.SHA256(calibration.EnrollmentGallery) || !recording.SHA256(calibration.EvaluationID) ||
		!distinctCalibrationWAVs(calibration.CalibrationWAVs, calibration.ValidationWAVs) ||
		profile == nil || !profile.Valid() || profile.EvaluationID != calibration.EvaluationID ||
		profile.Key != "campp-"+calibration.EvaluationID[:24] || profile.ModelID != calibration.ModelID ||
		profile.Revision != calibration.ModelRevision || profile.QualityRevision != calibration.QualityRevision {
		return nil, errors.New("voice match calibration report is missing valid independent calibration evidence")
	}
	if !calibration.Limits.valid() {
		return nil, errors.New("voice match calibration report is missing valid acceptance limits")
	}
	calibrated := calibration.Calibration.verifiedConditions(calibration.Limits)
	validated := calibration.Validation.verifiedConditions(calibration.Limits)
	if calibrated == nil || validated == nil || !maps.Equal(calibrated, validated) {
		return nil, errors.New("voice match calibration report has missing, inconsistent, or failing device and distance results")
	}
	var acceptance voiceAcceptanceReport
	if _, err := readVoiceMatchReport(acceptancePath, &acceptance); err != nil {
		return nil, fmt.Errorf("voice match acceptance report: %w", err)
	}
	if acceptance.Version != voiceAcceptanceReportVersion || acceptance.Scope != "acceptance" ||
		!recording.SHA256(acceptance.Corpus) || !recording.SHA256(acceptance.GallerySources) ||
		len(acceptance.CrossDayEvidence) < 3 || len(acceptance.LongSessionEvidence) == 0 ||
		(acceptance.VerifiedAudio["microphone"] <= 0 && acceptance.VerifiedAudio["file"] <= 0) || acceptance.Total.Identity.KnownProfiled <= 0 ||
		acceptance.Total.Identity.UnknownProfiled <= 0 || acceptance.Total.LongGapIdentity.Pairs <= 0 {
		return nil, errors.New("voice match acceptance report is missing full product acceptance evidence")
	}
	parameters := acceptance.Parameters
	if acceptance.Calibration.ReportDigest != digest || acceptance.Calibration.EvaluationID != calibration.EvaluationID ||
		!calibration.Limits.matches(acceptance.Calibration.Limits) ||
		acceptance.Calibration.EnrollmentGallery != calibration.EnrollmentGallery || acceptance.Gallery != calibration.EnrollmentGallery ||
		acceptance.QualityRevision != profile.QualityRevision || acceptance.ProfileKey != profile.Key ||
		parameters.ModelID != profile.ModelID || parameters.ModelRevision != profile.Revision ||
		parameters.Review == nil || *parameters.Review != profile.Review ||
		parameters.Candidate == nil || *parameters.Candidate != profile.Candidate ||
		parameters.MinimumGap == nil || *parameters.MinimumGap != profile.MinimumGap {
		return nil, errors.New("voice match acceptance report does not match the calibrated voice profile")
	}
	acceptedConditions := make(map[voiceCalibrationCondition]bool, len(acceptance.Calibration.DeviceDistances))
	for _, condition := range acceptance.Calibration.DeviceDistances {
		acceptedConditions[condition] = true
	}
	if len(acceptedConditions) != len(acceptance.Calibration.DeviceDistances) || !maps.Equal(acceptedConditions, validated) {
		return nil, errors.New("voice match acceptance report does not match the verified calibration pickup conditions")
	}
	if err := acceptance.validateRecordingEvidence(); err != nil {
		return nil, err
	}
	if err := acceptance.validateEnrollmentEvidence(profile); err != nil {
		return nil, err
	}
	if err := acceptance.validateProductIdentity(calibration.Limits, validated); err != nil {
		return nil, err
	}
	return profile, nil
}

func (report voiceAcceptanceReport) validateRecordingEvidence() error {
	for alias, probes := range report.CrossDayEvidence {
		if strings.TrimSpace(alias) == "" || len(probes) == 0 {
			return errors.New("voice match acceptance report has invalid cross-day identity evidence")
		}
		for probeCase, evidence := range probes {
			enrollmentDuration := report.Cases[evidence.EnrollmentCase].Time.AudioMS
			probeDuration := report.Cases[probeCase].Time.AudioMS
			if evidence.EnrollmentCase == probeCase ||
				!validEvidenceInterval(evidence.EnrollmentStartMS, evidence.EnrollmentEndMS, enrollmentDuration) ||
				!validEvidenceInterval(evidence.ProbeStartMS, evidence.ProbeEndMS, probeDuration) {
				return errors.New("voice match acceptance report has invalid cross-day identity evidence")
			}
		}
	}
	for caseID, evidence := range report.LongSessionEvidence {
		duration := report.Cases[caseID].Time.AudioMS
		if !recording.SHA256(evidence.SourceRecordingSHA256) || duration > longSessionMaxMS ||
			evidence.LongestContinuousMS < longSessionMinMS || evidence.LongestContinuousMS > duration {
			return errors.New("voice match acceptance report has invalid long-session capture evidence")
		}
	}
	pairs, bothCorrect, withMisidentification := 0, 0, 0
	verifiedLongPair := false
	for caseID, result := range report.Cases {
		if len(result.LongGapEvidence) == 0 {
			continue
		}
		_, verifiedCapture := report.LongSessionEvidence[caseID]
		windows := verifiedAnalysisWindowBounds(result.WindowBoundsMS, result.Time.AudioMS)
		if windows == nil {
			return errors.New("voice match acceptance report is missing valid long-gap analysis window receipts")
		}
		decisions := make(map[string]longGapVoiceProbe, len(result.VoiceMatchProbes))
		for _, probe := range result.VoiceMatchProbes {
			if _, duplicate := decisions[probe.Label]; duplicate || strings.TrimSpace(probe.Label) == "" {
				return errors.New("voice match acceptance report has invalid per-recording voice decisions")
			}
			decisions[probe.Label] = probe
		}
		seen := make(map[string]bool, len(result.LongGapEvidence))
		for _, evidence := range result.LongGapEvidence {
			if seen[evidence.Speaker] || !evidence.valid(windows) {
				return errors.New("voice match acceptance report has invalid long-gap identity evidence")
			}
			first, second := evidence.Probes[0], evidence.Probes[1]
			if !first.matchesDecision(decisions[first.Label]) || !second.matchesDecision(decisions[second.Label]) {
				return errors.New("voice match acceptance report long-gap evidence does not match its recording decisions")
			}
			seen[evidence.Speaker] = true
			pairs++
			if first.IdentityOutcome == "correct" && second.IdentityOutcome == "correct" {
				bothCorrect++
				verifiedLongPair = verifiedLongPair || verifiedCapture
			}
			if first.IdentityOutcome == "misidentified" || second.IdentityOutcome == "misidentified" {
				withMisidentification++
			}
		}
	}
	summary := report.Total.LongGapIdentity
	if pairs != summary.Pairs || bothCorrect != summary.BothCorrect || withMisidentification != summary.WithMisidentification {
		return errors.New("voice match acceptance report has inconsistent long-gap identity evidence count")
	}
	if !verifiedLongPair {
		return errors.New("voice match acceptance report has no correctly matched long-gap identity pair in a verified long session")
	}
	return nil
}

func verifiedAnalysisWindowBounds(raw []*int, duration int) []int {
	if duration <= 0 || duration > int(recording.MaxDurationMS) || len(raw) == 0 || len(raw)%4 != 0 {
		return nil
	}
	bounds := make([]int, len(raw))
	for index, value := range raw {
		if value == nil {
			return nil
		}
		bounds[index] = *value
	}
	if bounds[2] != 0 {
		return nil
	}
	lastEnd, lastInputStart, lastInputEnd := 0, 0, 0
	for index := 0; index < len(bounds); index += 4 {
		start, end, inputStart, inputEnd := bounds[index], bounds[index+1], bounds[index+2], bounds[index+3]
		if start != lastEnd || inputStart < lastInputStart || inputStart > start || end <= start || end > duration ||
			inputEnd < max(end, lastInputEnd) || inputEnd > duration+1 {
			return nil
		}
		lastEnd, lastInputStart, lastInputEnd = end, inputStart, inputEnd
	}
	if lastEnd < duration-1 || lastInputEnd < duration-1 {
		return nil
	}
	return bounds
}

func (e longGapVoiceEvidence) valid(bounds []int) bool {
	if strings.TrimSpace(e.Speaker) == "" || e.GapMS == nil || len(e.Probes) != 2 || e.Boundary.AfterWindow == nil ||
		len(e.Boundary.OverlapMS) != 2 || e.Boundary.SharedReferenceSpeakers == nil ||
		slices.Contains(e.Boundary.SharedReferenceSpeakers, e.Speaker) {
		return false
	}
	for _, probe := range e.Probes {
		if !probe.valid(e.Speaker, bounds) {
			return false
		}
	}
	first, second := e.Probes[0], e.Probes[1]
	cut := *e.Boundary.AfterWindow
	if cut < *first.Window || cut >= *second.Window {
		return false
	}
	left, right := bounds[(cut+1)*4+2], bounds[cut*4+3]
	return first.Label != second.Label && first.EndMS <= *second.StartMS && *e.GapMS == *second.StartMS-first.EndMS &&
		e.Boundary.OverlapMS[0] == left && e.Boundary.OverlapMS[1] == right &&
		(left != right || len(e.Boundary.SharedReferenceSpeakers) == 0)
}

func (probe longGapVoiceProbe) valid(speaker string, bounds []int) bool {
	if strings.TrimSpace(probe.Label) == "" || probe.ReferenceSpeaker != speaker || probe.Window == nil ||
		*probe.Window < 0 || *probe.Window >= len(bounds)/4 || probe.InputStartMS == nil {
		return false
	}
	index := *probe.Window * 4
	if !validEvidenceInterval(probe.StartMS, probe.EndMS, bounds[index+1]) || *probe.StartMS < bounds[index] ||
		*probe.InputStartMS != bounds[index+2] || probe.InputEndMS != bounds[index+3] {
		return false
	}
	switch probe.IdentityOutcome {
	case "correct", "misidentified", "rejected", "review":
		return true
	default:
		return false
	}
}

func (probe longGapVoiceProbe) matchesDecision(decision longGapVoiceProbe) bool {
	return probe.StartMS != nil && decision.StartMS != nil && *probe.StartMS == *decision.StartMS && probe.EndMS == decision.EndMS &&
		probe.ReferenceSpeaker == decision.ReferenceSpeaker && probe.IdentityOutcome == decision.IdentityOutcome
}

func validEvidenceInterval(start *int, end, duration int) bool {
	return start != nil && *start >= 0 && *start < end && end <= duration
}

func distinctCalibrationWAVs(calibration, validation []string) bool {
	if len(calibration) == 0 || len(validation) == 0 {
		return false
	}
	seen := make(map[string]bool, len(calibration)+len(validation))
	for _, group := range [][]string{calibration, validation} {
		for _, digest := range group {
			if !recording.SHA256(digest) || seen[digest] {
				return false
			}
			seen[digest] = true
		}
	}
	return true
}

func readVoiceMatchReport(path string, report any) (string, error) {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("cannot read the configured report")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("cannot read the configured report")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxVoiceReportBytes+1))
	if err != nil || len(data) > maxVoiceReportBytes || json.Unmarshal(data, report) != nil {
		return "", errors.New("invalid report JSON or report exceeds the size limit")
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
