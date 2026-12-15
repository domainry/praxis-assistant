package recording

import (
	"context"
	"errors"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type referenceReviewFixture struct {
	ranked   recording.VoiceMatchResult
	reviewed bool
	conflict bool
	err      error
	final    recording.VoiceMatchResult
}

func (*referenceReviewFixture) LoadMatch(context.Context, recording.VoiceMatchJob) (recording.VoiceMatchInput, recording.VoiceMatchOutcome, error) {
	return recording.VoiceMatchInput{}, recording.VoiceMatchOutcome{Status: string(recording.Queued)}, nil
}

func (f *referenceReviewFixture) CompareVoice(context.Context, recording.VoiceMatchJob, recording.VoiceMatchInput) (recording.VoiceMatchResult, error) {
	return f.ranked, nil
}

func (f *referenceReviewFixture) ReviewReference(context.Context, recording.VoiceMatchJob, recording.VoiceprintInput, recording.VoiceMatchResult) (bool, error) {
	f.reviewed = true
	return f.conflict, f.err
}

func (f *referenceReviewFixture) FinishMatch(_ context.Context, _ recording.VoiceMatchJob, result recording.VoiceMatchResult) (recording.VoiceMatchOutcome, error) {
	f.final = result
	return recording.VoiceMatchOutcome{Status: result.Status, FailureCode: result.FailureCode}, nil
}

func TestReferenceConflictPreservesListeningEvidence(t *testing.T) {
	stale := recording.PublicFailure(recording.VoiceMatchStale)
	for _, tc := range []struct {
		name            string
		check, conflict bool
		err             error
		status, code    string
	}{
		{"disabled", false, true, nil, recording.VoiceReference, recording.VoiceGallerySingle},
		{"consistent", true, false, nil, recording.VoiceReference, recording.VoiceGallerySingle},
		{"disputed", true, true, nil, recording.VoiceReference, recording.VoiceReferenceConflict},
		{"source removed", true, false, &stale, recording.VoiceUnknown, recording.VoiceMatchStale},
		{"worker failure", true, false, errors.New("failed"), string(recording.Failed), recording.VoiceMatchUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &referenceReviewFixture{conflict: tc.conflict, err: tc.err, ranked: recording.VoiceMatchResult{
				Status: recording.VoiceReference, FailureCode: recording.VoiceGallerySingle, CheckReference: tc.check,
				SampleCount: 1, GallerySHA256: "gallery", Probe: recording.VoiceProbe{SegmentID: "seg", EndMS: 3200},
				Best: recording.VoiceReferenceScore{Reference: recording.VoiceMatchReference{ContactID: "person", EnrollmentID: "enrollment"}, Score: 0.4},
			}}
			got, err := ProcessVoiceMatch(t.Context(), f, recording.VoiceMatchJob{})
			if err != nil || f.reviewed != tc.check || got.Status != tc.status || got.FailureCode != tc.code {
				t.Fatalf("outcome=%+v review=%v err=%v", got, f.reviewed, err)
			}
			if tc.err != nil {
				if f.final.Best.Reference.ContactID != "" {
					t.Fatal("review failure kept the candidate")
				}
			} else if f.final.Best != f.ranked.Best || f.final.Probe != f.ranked.Probe || f.final.GallerySHA256 != f.ranked.GallerySHA256 {
				t.Fatal("review changed the original reference or score")
			}
		})
	}
}
