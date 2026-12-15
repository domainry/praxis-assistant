package recording

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type reviewQueryProbe struct {
	runtimeengine.Engine
	row map[string]any
}

func (p reviewQueryProbe) ExecuteReadQuery(_ context.Context, _ string, _ runtimeengine.ReadQueryRequest) (runtimeengine.ReadQueryResult, error) {
	return runtimeengine.ReadQueryResult{Rows: []map[string]any{p.row}}, nil
}

func TestVoiceReviewOnlyExplainsDisplayableCompleteReceipts(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
		want  string
	}{
		{recording.FieldSecondScore, json.Number("0.3"), recording.VoiceReviewLowScore},
		{recording.FieldSecondScore, .59, recording.VoiceReviewBoth},
		{recording.FieldMatchScore, .75, recording.VoiceReviewSmallGap},
		{recording.FieldSecondScore, nil, ""},
		{recording.FieldMatchMargin, nil, ""},
		{recording.FieldMatchStatus, recording.VoiceReference, ""},
		{recording.FieldMatchStatus, recording.VoiceCandidate, ""},
		{recording.FieldMatchProfile, "", ""},
		{recording.FieldContactName, "", ""},
	} {
		row := map[string]any{
			recording.FieldMatchStatus: recording.VoiceReview, recording.FieldMatchProfile: "frozen",
			recording.FieldSpeakerLabel: "0", recording.FieldContactName: "A",
			recording.FieldMatchScore: .7, recording.FieldSecondScore: .69,
			recording.FieldCandidateThreshold: .75, recording.FieldReviewThreshold: .5, recording.FieldMatchMargin: .125,
			recording.FieldEnrollment: "private-enrollment",
		}
		row[tc.field] = tc.value
		matches, err := readVoiceMatches(context.Background(), reviewQueryProbe{row: row}, "source",
			[]transcriptSegment{{Speaker: "0"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		view := matches["0"]
		if view.ReviewReason != tc.want || view.EnrollmentID != "" {
			t.Errorf("unexpected view for %s=%v: %+v", tc.field, tc.value, view)
		}
		body, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		var output map[string]any
		if err := json.Unmarshal(body, &output); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"second_score", "match_margin", "candidate_threshold", "review_threshold"} {
			if _, found := output[key]; found {
				t.Errorf("private comparison field returned: %s", key)
			}
		}
	}
}
