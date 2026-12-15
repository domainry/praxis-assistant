package recording

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestProductionVoiceMatchRequiresBothMatchingReports(t *testing.T) {
	const profileEnv = "RECORDER_VOICE_MATCH_PROFILE_FILE"
	const calibrationEnv = "RECORDER_VOICE_MATCH_CALIBRATION_REPORT_FILE"
	const acceptanceEnv = "RECORDER_VOICE_MATCH_ACCEPTANCE_REPORT_FILE"
	dir := t.TempDir()
	calibrationPath := filepath.Join(dir, "calibration.json")
	acceptancePath := filepath.Join(dir, "acceptance.json")
	manualPath := filepath.Join(dir, "manual.json")
	id, gallery := strings.Repeat("a", 64), strings.Repeat("b", 64)
	profile := recording.VoiceMatchProfile{
		Key: "campp-" + id[:24], ModelID: "cam++", Revision: "v1", QualityRevision: "quality", EvaluationID: id,
		Review: 0, Candidate: .6, MinimumGap: .08,
	}
	minimumCorrect, maximumFalse, maximumKnownReject, minimumUnknownReject := .6, .05, .2, .6
	limits := voiceCalibrationLimits{MinCases: 1, MinCorrect: &minimumCorrect, MaxFalse: &maximumFalse,
		MaxKnownReject: &maximumKnownReject, MinUnknownReject: &minimumUnknownReject}
	groupCounts := func(known, unknown, falseCandidates int) voiceCalibrationScoreCounts {
		return voiceCalibrationScoreCounts{
			Known:   map[string]int{"total": known, "correct_candidate": known, "correct_top_rank": known},
			Unknown: map[string]int{"total": unknown, "rejected": unknown - falseCandidates, "false_candidate": falseCandidates},
		}
	}
	stage := voiceCalibrationStage{
		Totals: groupCounts(10, 41, 0), FailedGroups: []voiceCalibrationCondition{},
		Groups: []voiceCalibrationGroup{
			{voiceCalibrationCondition: voiceCalibrationCondition{Device: "mic", DistanceCM: 100}, Counts: groupCounts(5, 30, 0)},
			{voiceCalibrationCondition: voiceCalibrationCondition{Device: "mic", DistanceCM: 300}, Counts: groupCounts(5, 11, 0)},
		},
	}
	calibration := voiceCalibrationReport{
		Version: voiceCalibrationReportVersion, Status: "passed", ProbeSource: calibrationProbeSource, ReferenceCorpus: strings.Repeat("c", 64),
		EnrollmentVectors: calibrationVectorSource,
		EvaluationID:      id, EnrollmentGallery: gallery, ModelID: profile.ModelID, ModelRevision: profile.Revision, QualityRevision: profile.QualityRevision,
		CalibrationWAVs: []string{strings.Repeat("d", 64)}, ValidationWAVs: []string{strings.Repeat("e", 64)}, Profile: &profile,
		Limits: limits, Calibration: stage, Validation: stage,
	}
	enrollmentCase, longCase := voiceAcceptanceCase{}, voiceAcceptanceCase{}
	enrollmentCase.Time.AudioMS, longCase.Time.AudioMS = 10000, longSessionMinMS
	startMS := 0
	probe := crossDayVoiceEvidence{
		EnrollmentCase: "enrollment", EnrollmentStartMS: &startMS, EnrollmentEndMS: 3000, ProbeStartMS: &startMS, ProbeEndMS: 3000,
	}
	enrollmentProbes := make(map[string]map[string]crossDayVoiceEvidence)
	for index, alias := range []string{"a", "b", "c"} {
		start, end, disjoint := index*3000, (index+1)*3000, false
		confirmed := voiceEnrollmentInterval{StartMS: &start, EndMS: end, Outcome: "same", ReferenceSpeaker: alias}
		sample := confirmed
		sample.DisjointFromConfirmation = &disjoint
		trial := voiceEnrollmentTrial{Speaker: alias, Status: "registered", Confirmation: confirmed, Sample: &sample}
		trial.Model.ID, trial.Model.Revision, trial.Model.Quality = profile.ModelID, profile.Revision, profile.QualityRevision
		enrollmentCase.EnrollmentTrials = append(enrollmentCase.EnrollmentTrials, trial)
		crossDay := probe
		crossDay.EnrollmentStartMS, crossDay.EnrollmentEndMS = &start, end
		enrollmentProbes[alias] = map[string]crossDayVoiceEvidence{"long": crossDay}
	}
	enrollmentCase.EnrollmentTrials = append(enrollmentCase.EnrollmentTrials, voiceEnrollmentTrial{
		Speaker: "guest", Status: "rejected",
		Confirmation: voiceEnrollmentInterval{StartMS: &startMS, EndMS: 900, Outcome: "same", ReferenceSpeaker: "guest"},
	})
	capture := longSessionCaptureEvidence{SourceRecordingSHA256: strings.Repeat("2", 64), LongestContinuousMS: longSessionMinMS}
	firstWindow, lastWindow, cut := 0, 2, 0
	firstStart, lastStart, lastInputStart, gap := 6610, 621030, 597900, 610925
	longGap := longGapVoiceEvidence{
		Speaker: "a", GapMS: &gap,
		Boundary: longGapBoundary{AfterWindow: &cut, OverlapMS: []int{297900, 301900}, SharedReferenceSpeakers: []string{"b"}},
		Probes: []longGapVoiceProbe{
			{Label: "0", ReferenceSpeaker: "a", IdentityOutcome: "correct", StartMS: &firstStart, EndMS: 10105,
				Window: &firstWindow, InputStartMS: &startMS, InputEndMS: 301900},
			{Label: "2", ReferenceSpeaker: "a", IdentityOutcome: "correct", StartMS: &lastStart, EndMS: 627855,
				Window: &lastWindow, InputStartMS: &lastInputStart, InputEndMS: 630000},
		},
	}
	for _, value := range []int{
		0, 299900, 0, 301900,
		299900, 599900, 297900, 601900,
		599900, 630000, 597900, 630000,
		630000, 930000, 630000, 932000,
		930000, 1230000, 928000, 1232000,
		1230000, 1530000, 1228000, 1532000,
		1530000, longSessionMinMS, 1528000, longSessionMinMS,
	} {
		longCase.WindowBoundsMS = append(longCase.WindowBoundsMS, &value)
	}
	longCase.LongGapEvidence = []longGapVoiceEvidence{longGap}
	longCase.VoiceMatchProbes = slices.Clone(longGap.Probes)
	longCase.Identity = &voiceProductIdentity{Known: 2, KnownProfiled: 2, KnownCorrect: 2}
	longCase.IdentityCondition = &voiceCalibrationCondition{Device: "mic", DistanceCM: 100}
	longCase.IdentityPeople = map[string]string{"a": "known"}
	longCase.IdentityUnresolvedReasons = map[string]map[string]int{"known": {}, "unknown": {}}
	unknownCase := voiceAcceptanceCase{
		VoiceMatchProbes:          []longGapVoiceProbe{{Label: "unknown", ReferenceSpeaker: "guest", IdentityOutcome: "rejected"}},
		Identity:                  &voiceProductIdentity{Unknown: 1, UnknownProfiled: 1, UnknownRejected: 1},
		IdentityCondition:         &voiceCalibrationCondition{Device: "mic", DistanceCM: 300},
		IdentityPeople:            map[string]string{"guest": "unknown"},
		IdentityUnresolvedReasons: map[string]map[string]int{"known": {}, "unknown": {}},
	}
	unknownCase.Time.AudioMS = 10000
	acceptance := voiceAcceptanceReport{
		Version: voiceAcceptanceReportVersion, Scope: "acceptance", Corpus: strings.Repeat("f", 64), ProfileKey: profile.Key,
		Gallery: gallery, GallerySources: strings.Repeat("1", 64), QualityRevision: profile.QualityRevision,
		CrossDayEvidence:    enrollmentProbes,
		EnrollmentCases:     []string{"enrollment"},
		LongSessionEvidence: map[string]longSessionCaptureEvidence{"long": capture},
		Cases:               map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": unknownCase},
		// A valid re-run can re-upload all audio and link the original long microphone capture.
		VerifiedAudio: map[string]int{"file": 4},
	}
	acceptance.Calibration.EvaluationID, acceptance.Calibration.EnrollmentGallery = id, gallery
	acceptance.Calibration.Limits = limits
	acceptance.Calibration.DeviceDistances = []voiceCalibrationCondition{{Device: "mic", DistanceCM: 100}, {Device: "mic", DistanceCM: 300}}
	acceptance.Parameters.ModelID, acceptance.Parameters.ModelRevision = profile.ModelID, profile.Revision
	acceptance.Parameters.Review, acceptance.Parameters.Candidate, acceptance.Parameters.MinimumGap = &profile.Review, &profile.Candidate, &profile.MinimumGap
	acceptance.Total.Identity.Known, acceptance.Total.Identity.Unknown = 2, 1
	acceptance.Total.Identity.KnownProfiled, acceptance.Total.Identity.UnknownProfiled = 2, 1
	acceptance.Total.LongGapIdentity.Pairs = 1
	acceptance.Total.LongGapIdentity.BothCorrect = 1
	usableRate, zeroRate := .75, 0.0
	acceptance.Total.EnrollmentTrials = voiceEnrollmentTrialSummary{
		Trials: 4, Registered: 3, Usable: 3, UsableRate: &usableRate,
		MixedRate: &zeroRate, MultipleVoicesRate: &zeroRate, WrongSpeakerRate: &zeroRate,
	}
	write := func(t *testing.T, path string, value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(data))
	}
	acceptance.Calibration.ReportDigest = write(t, calibrationPath, calibration)
	write(t, acceptancePath, acceptance)
	write(t, manualPath, profile)
	changeLongGap := func(report *voiceAcceptanceReport, change func(*longGapVoiceEvidence)) {
		evidence := longGap
		evidence.Probes = slices.Clone(longGap.Probes)
		evidence.Boundary.OverlapMS = slices.Clone(longGap.Boundary.OverlapMS)
		evidence.Boundary.SharedReferenceSpeakers = slices.Clone(longGap.Boundary.SharedReferenceSpeakers)
		change(&evidence)
		result := longCase
		result.LongGapEvidence = []longGapVoiceEvidence{evidence}
		report.Cases = map[string]voiceAcceptanceCase{"long": result, "enrollment": enrollmentCase}
	}
	changeEnrollmentTrial := func(report *voiceAcceptanceReport, change func(*voiceEnrollmentTrial)) {
		result := enrollmentCase
		result.EnrollmentTrials = slices.Clone(enrollmentCase.EnrollmentTrials)
		change(&result.EnrollmentTrials[0])
		report.Cases = map[string]voiceAcceptanceCase{"enrollment": result, "long": longCase, "unknown": unknownCase}
	}
	for _, tc := range []struct {
		name, app, manual, calibrated, verified, failure string
		wantProfile                                      bool
	}{
		{name: "reference only", app: "production"},
		{name: "manual development trial", app: "development", manual: manualPath, wantProfile: true},
		{name: "manual production rejected", app: "production", manual: manualPath, failure: "only available in development"},
		{name: "calibration alone rejected", app: "production", calibrated: calibrationPath, failure: "require both"},
		{name: "acceptance alone rejected", app: "production", verified: acceptancePath, failure: "require both"},
		{name: "matching reports", app: "production", calibrated: calibrationPath, verified: acceptancePath, wantProfile: true},
		{name: "development source conflict", app: "development", manual: manualPath, verified: acceptancePath, failure: "configure either"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.app)
			t.Setenv(profileEnv, tc.manual)
			t.Setenv(calibrationEnv, tc.calibrated)
			t.Setenv(acceptanceEnv, tc.verified)
			loaded, err := matchProfileFromEnvironment()
			if tc.failure != "" {
				if err == nil || !strings.Contains(err.Error(), tc.failure) || loaded != nil {
					t.Fatalf("expected %q, got profile %+v and error %v", tc.failure, loaded, err)
				}
				return
			}
			if err != nil || (loaded != nil) != tc.wantProfile || loaded != nil && *loaded != profile {
				t.Fatalf("unexpected profile %+v or error %v", loaded, err)
			}
		})
	}
	for _, tc := range []struct {
		name, failure string
		change        func(*voiceCalibrationReport, *voiceAcceptanceReport)
	}{
		{"different calibration bytes", "does not match", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) { c.ReferenceCorpus = strings.Repeat("2", 64) }},
		{"failed calibration", "independent calibration evidence", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) { c.Status = "validation_failed" }},
		{"unverified enrollment vector source", "independent calibration evidence", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) { c.EnrollmentVectors = "" }},
		{"candidate list only", "independent calibration evidence", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) { c.ProbeSource = "runtime_receipts" }},
		{"reused validation audio", "independent calibration evidence", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) { c.ValidationWAVs = c.CalibrationWAVs }},
		{"missing calibration safety limit", "missing valid acceptance limits", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) {
			c.Limits.MaxFalse = nil
		}},
		{"far device exceeds false candidate limit", "failing device and distance results", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) {
			c.Validation.Groups = slices.Clone(c.Validation.Groups)
			c.Validation.Groups[1].Counts = groupCounts(5, 11, 1)
			c.Validation.Totals = groupCounts(10, 41, 1)
		}},
		{"missing independent device and distance", "failing device and distance results", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) {
			c.Validation.Groups = c.Validation.Groups[:1]
			c.Validation.Totals = groupCounts(5, 30, 0)
		}},
		{"forged group totals", "failing device and distance results", func(c *voiceCalibrationReport, _ *voiceAcceptanceReport) {
			c.Validation.Totals = groupCounts(10, 42, 0)
		}},
		{"diagnostic report", "full product acceptance evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) { a.Scope = "diagnostic" }},
		{"outdated acceptance report", "full product acceptance evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.Version--
		}},
		{"missing unknown voices", "full product acceptance evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) { a.Total.Identity.UnknownProfiled = 0 }},
		{"missing automatic enrollment evidence", "automatic enrollment evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			result := enrollmentCase
			result.EnrollmentTrials = nil
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": result, "long": longCase, "unknown": unknownCase}
		}},
		{"another automatic sample for the same speaker", "missing automatic enrollment evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeEnrollmentTrial(a, func(trial *voiceEnrollmentTrial) {
				sample := *trial.Sample
				sample.EndMS--
				trial.Sample = &sample
			})
		}},
		{"model quality differs from the matched gallery", "missing automatic enrollment evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeEnrollmentTrial(a, func(trial *voiceEnrollmentTrial) { trial.Model.Quality = "different" })
		}},
		{"confirmation cites another speaker", "invalid automatic enrollment evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeEnrollmentTrial(a, func(trial *voiceEnrollmentTrial) { trial.Confirmation.ReferenceSpeaker = "guest" })
		}},
		{"reported rate excludes rejected trials", "inconsistent automatic enrollment metrics", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changed := 1.0
			a.Total.EnrollmentTrials.UsableRate = &changed
		}},
		{"missing long gap evidence", "full product acceptance evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) { a.Total.LongGapIdentity.Pairs = 0 }},
		{"long gap summary only", "inconsistent long-gap identity evidence count", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			withoutProbes := longCase
			withoutProbes.LongGapEvidence = nil
			a.Cases = map[string]voiceAcceptanceCase{"long": withoutProbes, "enrollment": enrollmentCase}
		}},
		{"long gap miscount", "inconsistent long-gap identity evidence count", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.Total.LongGapIdentity.Pairs++
		}},
		{"long gap success miscount", "inconsistent long-gap identity evidence count", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.Total.LongGapIdentity.BothCorrect++
		}},
		{"long gap failure miscount", "inconsistent long-gap identity evidence count", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.Total.LongGapIdentity.WithMisidentification++
		}},
		{"incorrect long gap decision", "does not match its recording decisions", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Probes[1].IdentityOutcome = "rejected" })
		}},
		{"only an unsuccessful pair", "no correctly matched long-gap identity pair", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Probes[1].IdentityOutcome = "misidentified" })
			result := a.Cases["long"]
			result.VoiceMatchProbes = slices.Clone(result.LongGapEvidence[0].Probes)
			a.Cases["long"] = result
			a.Total.LongGapIdentity.BothCorrect = 0
			a.Total.LongGapIdentity.WithMisidentification = 1
		}},
		{"second probe outside its inference window", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Probes[1].InputEndMS = 622000 })
		}},
		{"long gap cut after both probes", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Boundary.AfterWindow = &lastWindow })
		}},
		{"long gap mismatch between cut and window", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Boundary.OverlapMS[1]-- })
		}},
		{"long gap cut misstates the intermediate window overlap", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) {
				cut := 1
				gap.Boundary.AfterWindow = &cut
				gap.Boundary.OverlapMS = []int{597900, 602000}
			})
		}},
		{"long gap uses the shared input outside the window core", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) {
				start := 599000
				gap.Probes[1].StartMS = &start
				duration := start - gap.Probes[0].EndMS
				gap.GapMS = &duration
			})
			result := a.Cases["long"]
			result.VoiceMatchProbes = slices.Clone(result.LongGapEvidence[0].Probes)
			a.Cases["long"] = result
		}},
		{"missing analysis window receipt", "missing valid long-gap analysis window receipts", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			result := a.Cases["long"]
			result.WindowBoundsMS = nil
			a.Cases = map[string]voiceAcceptanceCase{"long": result, "enrollment": enrollmentCase}
		}},
		{"incomplete analysis window receipt", "missing valid long-gap analysis window receipts", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			result := a.Cases["long"]
			result.WindowBoundsMS = result.WindowBoundsMS[:len(result.WindowBoundsMS)-4]
			a.Cases = map[string]voiceAcceptanceCase{"long": result, "enrollment": enrollmentCase}
		}},
		{"null window boundary", "missing valid long-gap analysis window receipts", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			result := a.Cases["long"]
			result.WindowBoundsMS = slices.Clone(result.WindowBoundsMS)
			result.WindowBoundsMS[2] = nil
			a.Cases = map[string]voiceAcceptanceCase{"long": result, "enrollment": enrollmentCase}
		}},
		{"missing shared speaker evidence", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Boundary.SharedReferenceSpeakers = nil })
		}},
		{"target actually spoke in overlap", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Boundary.SharedReferenceSpeakers = []string{"b", gap.Speaker} })
		}},
		{"long gap probes refer to different people", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Probes[1].ReferenceSpeaker = "b" })
		}},
		{"long gap uses one local speaker decision twice", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.Probes[1].Label = gap.Probes[0].Label })
		}},
		{"long gap elapsed time forged", "invalid long-gap identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			changeLongGap(a, func(gap *longGapVoiceEvidence) { gap.GapMS = &startMS })
		}},
		{"empty cross-day rows", "invalid cross-day identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.CrossDayEvidence = map[string]map[string]crossDayVoiceEvidence{"a": {}, "b": {}, "c": {}}
		}},
		{"probe has no start", "invalid cross-day identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			incomplete := probe
			incomplete.ProbeStartMS = nil
			a.CrossDayEvidence = map[string]map[string]crossDayVoiceEvidence{"a": {"long": incomplete}, "b": {"long": probe}, "c": {"long": probe}}
		}},
		{"enrollment refers to unknown recording", "invalid cross-day identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			incomplete := probe
			incomplete.EnrollmentCase = "absent"
			a.CrossDayEvidence = map[string]map[string]crossDayVoiceEvidence{"a": {"long": incomplete}, "b": {"long": probe}, "c": {"long": probe}}
		}},
		{"empty long-session row", "invalid long-session capture evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.LongSessionEvidence = map[string]longSessionCaptureEvidence{"long": {}}
		}},
		{"correct pair only in a different recording", "in a verified long session", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			other := unknownCase
			other.Time.AudioMS = longSessionMinMS
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": other}
			a.LongSessionEvidence = map[string]longSessionCaptureEvidence{"unknown": capture}
		}},
		{"capture too short", "invalid long-session capture evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			short := capture
			short.LongestContinuousMS--
			a.LongSessionEvidence = map[string]longSessionCaptureEvidence{"long": short}
		}},
		{"capture longer than the case", "invalid long-session capture evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			tooLong := capture
			tooLong.LongestContinuousMS++
			a.LongSessionEvidence = map[string]longSessionCaptureEvidence{"long": tooLong}
		}},
		{"different gallery", "does not match", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) { a.Gallery = strings.Repeat("3", 64) }},
		{"different quality revision", "does not match", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) { a.QualityRevision = "other" }},
		{"different threshold", "does not match", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			value := .7
			a.Parameters.Candidate = &value
		}},
		{"all product unknown recordings misidentified", "product identity results exceed the calibrated limits", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			wrong := unknownCase
			wrong.Identity = &voiceProductIdentity{Unknown: 1, UnknownProfiled: 1, UnknownMisidentified: 1}
			wrong.VoiceMatchProbes = []longGapVoiceProbe{{Label: "unknown", ReferenceSpeaker: "guest", IdentityOutcome: "misidentified"}}
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": wrong}
		}},
		{"product missing recording distance group", "invalid product identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			unbound := unknownCase
			unbound.IdentityCondition = nil
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": unbound}
		}},
		{"product uses an uncalibrated recording condition", "uncalibrated product pickup condition", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			unbound := unknownCase
			unbound.IdentityCondition = &voiceCalibrationCondition{Device: "Clip", DistanceCM: 300}
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": unbound}
		}},
		{"product advertises an unverified calibration condition", "does not match the verified calibration pickup conditions", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.Calibration.DeviceDistances = []voiceCalibrationCondition{{Device: "mic", DistanceCM: 100}, {Device: "Clip", DistanceCM: 300}}
		}},
		{"product tests only one pickup distance", "product pickup distance is missing", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			near := unknownCase
			near.IdentityCondition = &voiceCalibrationCondition{Device: "mic", DistanceCM: 100}
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": near}
		}},
		{"product counted twice", "inconsistent product identity totals", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			a.Total.Identity.Unknown++
		}},
		{"product missing people", "invalid product identity evidence", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) {
			unlinked := unknownCase
			unlinked.IdentityPeople = nil
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": unlinked}
		}},
		{"split person cannot satisfy the product minimum", "too few independent identity trials", func(c *voiceCalibrationReport, a *voiceAcceptanceReport) {
			c.Limits.MinCases = 2
			a.Calibration.Limits = c.Limits
			doubled := unknownCase
			doubled.Identity = &voiceProductIdentity{Unknown: 2, UnknownProfiled: 2, UnknownRejected: 2}
			doubled.VoiceMatchProbes = []longGapVoiceProbe{
				{Label: "unknown-1", ReferenceSpeaker: "guest", IdentityOutcome: "rejected"},
				{Label: "unknown-2", ReferenceSpeaker: "guest", IdentityOutcome: "rejected"},
			}
			a.Cases = map[string]voiceAcceptanceCase{"enrollment": enrollmentCase, "long": longCase, "unknown": doubled}
			a.Total.Identity.Unknown, a.Total.Identity.UnknownProfiled = 2, 2
			a.Calibration.ReportDigest = write(t, calibrationPath, c)
		}},
		{"omitted zero threshold", "does not match", func(_ *voiceCalibrationReport, a *voiceAcceptanceReport) { a.Parameters.Review = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, a := calibration, acceptance
			tc.change(&c, &a)
			write(t, calibrationPath, c)
			write(t, acceptancePath, a)
			loaded, err := loadAcceptedMatchProfile(calibrationPath, acceptancePath)
			if err == nil || !strings.Contains(err.Error(), tc.failure) || loaded != nil {
				t.Fatalf("expected %q, got profile %+v and error %v", tc.failure, loaded, err)
			}
		})
	}
}
