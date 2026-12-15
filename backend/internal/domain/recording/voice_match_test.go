package recording

import (
	"math"
	"testing"
)

func TestVoiceMatchSnapshotChecksThePresentedSuggestion(t *testing.T) {
	base := VoiceMatchSnapshot{
		RecordingID: "recording", Speaker: "0", UpdatedAt: 123,
		Status: VoiceReference, ContactID: "person", EnrollmentID: "sample",
	}
	for _, status := range []string{VoiceReference, VoiceReview, VoiceCandidate} {
		current := base
		current.Status = status
		if !current.CanConfirm("recording", "0", 123) {
			t.Errorf("expected %s to be confirmable", status)
		}
		current.FailureCode = VoiceReferenceConflict
		if current.CanConfirm("recording", "0", 123) {
			t.Errorf("conflicting evidence enabled confirmation for %s", status)
		}
	}
	for name, invalidate := range map[string]func(*VoiceMatchSnapshot){
		"recording":  func(m *VoiceMatchSnapshot) { m.RecordingID = "other" },
		"speaker":    func(m *VoiceMatchSnapshot) { m.Speaker = "1" },
		"recomputed": func(m *VoiceMatchSnapshot) { m.UpdatedAt++ },
		"unknown":    func(m *VoiceMatchSnapshot) { m.Status = VoiceUnknown },
		"contact":    func(m *VoiceMatchSnapshot) { m.ContactID = "" },
		"enrollment": func(m *VoiceMatchSnapshot) { m.EnrollmentID = "" },
	} {
		current := base
		invalidate(&current)
		if current.CanConfirm("recording", "0", 123) {
			t.Errorf("accepted an invalid suggestion: %s", name)
		}
	}
}

func TestVoiceMatchSelectionFingerprintBindsSourceAndProbe(t *testing.T) {
	result := VoiceMatchResult{
		Best:  VoiceReferenceScore{Reference: VoiceMatchReference{EnrollmentID: "enrollment1", ContactID: "contact1"}},
		Probe: VoiceProbe{SegmentID: "seg1", StartMS: 0, EndMS: 3200},
	}
	const expected = "63bd0bc75d8e4a199257936a459c3cb851070ac1c06d8fa70f440957be873af5"
	if actual := result.SelectionSHA256(); actual != expected {
		t.Fatalf("selection fingerprint = %s, want %s", actual, expected)
	}
	modified := result
	modified.Best.Reference.EnrollmentID = "other-enrollment"
	if modified.SelectionSHA256() == expected {
		t.Fatal("changed enrollment preserved the fingerprint")
	}
	modified = result
	modified.Probe.EndMS++
	if modified.SelectionSHA256() == expected {
		t.Fatal("changed probe boundary preserved the fingerprint")
	}
	if (VoiceMatchResult{Status: VoiceUnknown}).SelectionSHA256() != "" {
		t.Fatal("a match without a selected source has a fingerprint")
	}
}

func TestVoiceReviewReasonsRespectCalibrationBoundaries(t *testing.T) {
	profile := VoiceMatchProfile{Review: .25, Candidate: .75, MinimumGap: .125}
	for _, test := range []struct {
		first, second float64
		want          string
	}{
		{.25, .125, VoiceReviewLowScore},
		{.75, .70, VoiceReviewSmallGap},
		{.74, .74, VoiceReviewBoth},
		{.75, .625, ""},
		{.24, .23, ""},
		{.50, .75, ""},
		{.50, math.NaN(), ""},
	} {
		if got := profile.ReviewReason(test.first, test.second); got != test.want {
			t.Errorf("scores %v/%v: got %q want %q", test.first, test.second, got, test.want)
		}
	}
}

func TestVoiceRankingGroupsByContactAndRequiresCalibration(t *testing.T) {
	model := ModelSnapshot{ID: "CAM++", Revision: "test"}
	const quality = "quality-v2"
	score := func(contact, enrollment string, similarity float64) VoiceReferenceScore {
		return VoiceReferenceScore{
			Reference: VoiceMatchReference{ContactID: contact, EnrollmentID: enrollment, EmbeddingID: enrollment + "-vector", Model: model, QualityRevision: quality},
			Score:     similarity,
		}
	}
	probe := VoiceProbe{SegmentID: "segment", StartMS: 100, EndMS: 3200}
	items := []VoiceReferenceScore{score("one", "sample-a", 0.84), score("one", "sample-b", 0.82), score("two", "sample-c", 0.78)}
	raw := RankVoiceScores(items, probe, quality, nil)
	if raw.Status != VoiceReference || raw.Best.Reference.EnrollmentID != "sample-a" || raw.SampleCount != 2 ||
		raw.SecondScore == nil || *raw.SecondScore != 0.78 {
		t.Fatalf("unexpected ranking %+v", raw)
	}
	profile := VoiceMatchProfile{
		Key: "fixture", ModelID: model.ID, Revision: model.Revision, QualityRevision: quality, EvaluationID: "synthetic-suite",
		Review: 0.55, Candidate: 0.8, MinimumGap: 0.1,
	}
	if got := RankVoiceScores(items, probe, quality, &profile); got.Status != VoiceReview {
		t.Fatalf("close competing scores should be reviewed: %+v", got)
	}
	if got := RankVoiceScores(items[:2], probe, quality, &profile); got.Status != VoiceReference || got.FailureCode != VoiceGallerySingle || got.Profile != nil ||
		got.SecondScore != nil || got.Best.Reference.EnrollmentID != "sample-a" || got.SampleCount != 2 || got.GallerySHA256 == "" {
		t.Fatalf("two samples from one person should remain a similarity reference: %+v", got)
	}
	if got := RankVoiceScores([]VoiceReferenceScore{items[0], score("two", "sample-c", 0.3)}, probe, quality, &profile); got.Status != VoiceCandidate || got.Profile == nil {
		t.Fatalf("a strong score with a distinct runner-up should be a candidate: %+v", got)
	}
	if got := RankVoiceScores([]VoiceReferenceScore{score("one", "sample-a", 0.1), score("two", "sample-c", 0.08)}, probe, quality, &profile); got.Status != VoiceUnknown {
		t.Fatalf("sub-threshold voice should be unknown: %+v", got)
	}
	if got := RankVoiceScores(items, probe, "quality-v3", &profile); got.Status != VoiceReference || got.Profile != nil {
		t.Fatalf("probe with a different quality revision should leave a reference: %+v", got)
	}
	items[1].Reference.QualityRevision = "quality-v1"
	if got := RankVoiceScores(items, probe, quality, &profile); got.Status != VoiceReference || got.Profile != nil {
		t.Fatalf("gallery with mixed quality revisions should leave a reference: %+v", got)
	}
	items[1].Reference.QualityRevision = quality
	profile.Revision = "another model"
	if got := RankVoiceScores(items, probe, quality, &profile); got.Status != VoiceReference {
		t.Fatalf("different calibration revision should leave a reference: %+v", got)
	}
}

func TestSingleSourceLeadNeedsAnotherRecordingAndACompetingContact(t *testing.T) {
	sample := func(contact, source string, value float64) VoiceReferenceScore {
		return VoiceReferenceScore{Reference: VoiceMatchReference{
			ContactID: contact, RecordingID: source, Model: ModelSnapshot{ID: "CAM++", Revision: "test"}, QualityRevision: "v6",
		}, Score: value}
	}
	top := sample("a", "first", .7)
	other := sample("b", "competitor", .5)
	weak := sample("a", "second", .4)
	for _, tc := range []struct {
		name   string
		scores []VoiceReferenceScore
		code   string
	}{
		{"one person", []VoiceReferenceScore{top, weak}, VoiceGallerySingle},
		{"only one recording", []VoiceReferenceScore{top, other}, ""},
		{"multiple segments", []VoiceReferenceScore{top, other, sample("a", "first", .6)}, ""},
		{"runner tied", []VoiceReferenceScore{top, sample("b", "competitor", .7), weak}, ""},
		{"next recording ties runner", []VoiceReferenceScore{sample("a", "second", .5), other, top}, VoiceSingleSourceLead},
		{"same recording cannot corroborate", []VoiceReferenceScore{sample("a", "first", .65), weak, top, other}, VoiceSingleSourceLead},
		{"same meeting as runner", []VoiceReferenceScore{top, weak, sample("b", "first", .5)}, VoiceSingleSourceLead},
		{"later corroboration", []VoiceReferenceScore{top, weak, other, sample("a", "third", .51)}, ""},
		{"unattributed sample", []VoiceReferenceScore{top, other, sample("a", "", .1)}, ""},
		{"corrupt score", []VoiceReferenceScore{top, other, sample("a", "bad", math.NaN())}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := RankVoiceScores(tc.scores, VoiceProbe{}, "v6", nil)
			if got.Status != VoiceReference || got.FailureCode != tc.code || got.Best != top {
				t.Fatalf("ranking = %+v, want notice %q with original reference", got, tc.code)
			}
		})
	}
	profile := VoiceMatchProfile{Key: "test", ModelID: "CAM++", Revision: "test", QualityRevision: "v6",
		EvaluationID: "fixture", MinimumGap: .1, Review: .55, Candidate: .65}
	for _, tc := range []struct {
		score        float64
		status, code string
	}{
		{.7, VoiceCandidate, VoiceSingleSourceLead},
		{.56, VoiceReview, VoiceSingleSourceLead},
		{.52, VoiceUnknown, ""},
	} {
		top.Score = tc.score
		got := RankVoiceScores([]VoiceReferenceScore{weak, other, top}, VoiceProbe{}, "v6", &profile)
		if got.Status != tc.status || got.FailureCode != tc.code || got.Profile == nil || got.SecondScore == nil || *got.SecondScore != .5 {
			t.Fatalf("unexpected calibrated result %+v", got)
		}
	}
	if msg := VoiceMatchFailureNotice(VoiceSingleSourceLead); msg.Code != VoiceSingleSourceLead || msg.Message == "" {
		t.Fatalf("missing public listening cue %+v", msg)
	}
}

func TestCrossRecordingReviewOnlyChangesAmbiguousUncalibratedReferences(t *testing.T) {
	const quality = "current"
	model := ModelSnapshot{ID: "cam", Revision: "revision"}
	sample := func(who, source string, raw, review float64) VoiceReferenceScore {
		return VoiceReferenceScore{Score: raw, ReviewScore: &review, Reference: VoiceMatchReference{
			EnrollmentID: source + "-sample", RecordingID: source, ContactID: who, EmbeddingID: source + "-vector",
			Model: model, QualityRevision: quality,
		}}
	}
	probe := VoiceProbe{SegmentID: "segment", StartMS: 10, EndMS: 3010}
	rows := []VoiceReferenceScore{sample("A", "a1", .61, .44), sample("A", "a2", .2, .31),
		sample("B", "b1", .6, .47), sample("B", "b2", .28, .46)}
	original := rankVoiceScores(rows, probe, quality, nil)
	review := RankVoiceScores(rows, probe, quality, nil)
	if original.FailureCode != VoiceSingleSourceLead || original.Best.Reference.ContactID != "A" ||
		review.Status != VoiceReference || review.FailureCode != VoiceReviewDisagreement ||
		review.Best.Reference.EnrollmentID != "b1-sample" || review.Best.Score != .47 || *review.SecondScore != .44 ||
		review.GallerySHA256 != original.GallerySHA256 || review.SelectionSHA256() == original.SelectionSHA256() || review.Profile != nil {
		t.Fatalf("incorrect review: %+v", review)
	}
	for name, alter := range map[string]func([]VoiceReferenceScore){
		"tie at second recording":   func(s []VoiceReferenceScore) { s[3] = sample("B", "b2", .28, .44) },
		"duplicate recording":       func(s []VoiceReferenceScore) { s[3].Reference.RecordingID = "b1" },
		"missing score":             func(s []VoiceReferenceScore) { s[2].ReviewScore = nil },
		"invalid score":             func(s []VoiceReferenceScore) { s[1] = sample("A", "a2", .2, math.NaN()) },
		"corroborated initial lead": func(s []VoiceReferenceScore) { s[1].Score = .605 },
		"missing vector id":         func(s []VoiceReferenceScore) { s[1].Reference.EmbeddingID = "" },
		"shared top score":          func(s []VoiceReferenceScore) { s[0].Score = .6 },
	} {
		t.Run(name, func(t *testing.T) {
			input := append([]VoiceReferenceScore(nil), rows...)
			alter(input)
			got := RankVoiceScores(input, probe, quality, nil)
			if got.Best.Reference.ContactID != "A" || got.FailureCode == VoiceReviewDisagreement {
				t.Fatalf("review changed the original result: %+v", got)
			}
		})
	}
	profile := &VoiceMatchProfile{Key: "test", ModelID: "cam", Revision: "revision", QualityRevision: quality,
		Review: .1, Candidate: .5, MinimumGap: .005, EvaluationID: "test"}
	for _, q := range []string{quality, "different"} {
		got := RankVoiceScores(rows, probe, q, profile)
		if got.Best.Reference.ContactID != "A" || got.Best.Score != .61 || (q == quality && got.Status != VoiceCandidate) {
			t.Fatalf("profile changed its scoring method: %+v", got)
		}
	}
}

func TestVoiceGalleryFingerprintUsesEveryScoredSample(t *testing.T) {
	winner := VoiceReferenceScore{Reference: VoiceMatchReference{ContactID: "one", EnrollmentID: "first", EmbeddingID: "v1"}, Score: 0.9}
	loser := VoiceReferenceScore{Reference: VoiceMatchReference{ContactID: "one", EnrollmentID: "second", EmbeddingID: "v2"}, Score: 0.6}
	rank := func(scores ...VoiceReferenceScore) VoiceMatchResult {
		return RankVoiceScores(scores, VoiceProbe{}, "", nil)
	}
	full := rank(winner, loser)
	if len(full.GallerySHA256) != 64 || rank(loser, winner).GallerySHA256 != full.GallerySHA256 {
		t.Fatalf("invalid or order-dependent gallery fingerprint %q", full.GallerySHA256)
	}
	if rank(winner).GallerySHA256 == full.GallerySHA256 {
		t.Fatal("removing a losing sample of the same contact should change the fingerprint")
	}
	loser.Score = 0.2
	if rank(winner, loser).GallerySHA256 != full.GallerySHA256 {
		t.Fatal("similarity scores should not change the gallery fingerprint")
	}
	loser.Reference.EmbeddingID = "replacement"
	if rank(winner, loser).GallerySHA256 == full.GallerySHA256 {
		t.Fatal("replacing an embedding should change the fingerprint")
	}
	loser.Score = math.NaN()
	if rank(winner, loser).GallerySHA256 != rank(winner).GallerySHA256 || rank(loser).GallerySHA256 != "" {
		t.Fatal("excluded samples should not enter the gallery fingerprint")
	}
}

func TestCanCheckReferenceRequiresAllEvidence(t *testing.T) {
	model := ModelSnapshot{ID: "cam++", Revision: "v1"}
	ref := VoiceMatchReference{RecordingID: "recording", Model: model, QualityRevision: "q1"}
	for mask := 0; mask < 1<<10; mask++ {
		result := VoiceMatchResult{
			Status: VoiceReference, SampleCount: 1, GallerySHA256: "gallery",
			Best: VoiceReferenceScore{Reference: ref},
		}
		probe := VoiceMeasurement{ConfirmationGuard: true, Model: model, QualityRevision: "q1"}
		var configured *VoiceMatchProfile
		if mask&1 != 0 {
			configured = &VoiceMatchProfile{}
		}
		if mask&2 != 0 {
			result.Profile = &VoiceMatchProfile{}
		}
		if mask&4 != 0 {
			result.Status = VoiceCandidate
		}
		if mask&8 != 0 {
			result.SampleCount = 2
		}
		if mask&16 != 0 {
			probe.ConfirmationGuard = false
		}
		if mask&32 != 0 {
			// Keep the two models identical while invalidating their configuration.
			probe.Model.ID, result.Best.Reference.Model.ID = "", ""
		}
		if mask&64 != 0 {
			probe.Model.Revision = "v2"
		}
		if mask&128 != 0 {
			probe.QualityRevision = "q2"
		}
		if mask&256 != 0 {
			result.Best.Reference.RecordingID = ""
		}
		if mask&512 != 0 {
			result.GallerySHA256 = ""
		}
		if got := result.CanCheckReference(probe, configured); got != (mask == 0) {
			t.Fatalf("missing evidence mask %010b: got %t", mask, got)
		}
	}
}

func TestRankVoiceScoresUsesASNormForUncalibratedReferences(t *testing.T) {
	asNorm := func(v float64) *float64 { return &v }
	scores := []VoiceReferenceScore{
		{
			Reference:   VoiceMatchReference{ContactID: "contact-raw-leader", EnrollmentID: "enr-1", EmbeddingID: "emb-1", RecordingID: "rec-1"},
			Score:       0.46,
			ASNormScore: asNorm(1.2),
		},
		{
			Reference:   VoiceMatchReference{ContactID: "contact-asnorm-leader", EnrollmentID: "enr-2", EmbeddingID: "emb-2", RecordingID: "rec-2"},
			Score:       0.42,
			ASNormScore: asNorm(3.8),
		},
	}

	got := RankVoiceScores(scores, VoiceProbe{}, "q1", nil)
	if got.Status != VoiceReference || got.Best.Reference.ContactID != "contact-asnorm-leader" {
		t.Fatalf("expected AS-Norm leader in uncalibrated mode, got %+v", got)
	}
	if got.Best.Score != 0.42 || got.SecondScore == nil || *got.SecondScore != 0.46 {
		t.Fatalf("expected raw cosine scores preserved for storage/UI, got best=%v second=%v", got.Best.Score, got.SecondScore)
	}
	if got.FailureCode != VoiceReviewDisagreement {
		t.Fatalf("expected %q when AS-Norm disagrees with raw cosine, got %q", VoiceReviewDisagreement, got.FailureCode)
	}

	profile := &VoiceMatchProfile{
		Key:             "calibrated-v1",
		ModelID:         "cam++",
		Revision:        "v2.0.2",
		QualityRevision: "q1",
		Review:          0.30,
		Candidate:       0.45,
		MinimumGap:      0.02,
		EvaluationID:    "eval-1",
	}
	calibrated := RankVoiceScores(scores, VoiceProbe{}, "q1", profile)
	if calibrated.Best.Reference.ContactID != "contact-raw-leader" {
		t.Fatalf("calibrated profile must not be overridden by AS-Norm, got %+v", calibrated)
	}

	scores[1].ASNormScore = nil
	fallback := RankVoiceScores(scores, VoiceProbe{}, "q1", nil)
	if fallback.Best.Reference.ContactID != "contact-raw-leader" {
		t.Fatalf("expected raw cosine fallback when AS-Norm is incomplete, got %+v", fallback)
	}
	if !ValidVoiceprintDimensions(192) || !ValidVoiceprintDimensions(256) || !ValidVoiceprintDimensions(384) || !ValidVoiceprintDimensions(832) || ValidVoiceprintDimensions(128) {
		t.Fatal("unexpected ValidVoiceprintDimensions result")
	}
}
