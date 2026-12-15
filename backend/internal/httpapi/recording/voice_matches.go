package recording

import (
	"context"
	"encoding/json"

	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type voiceMatchView struct {
	ID             string           `json:"id,omitempty"`
	UpdatedAt      int64            `json:"updated_at,omitempty"`
	Status         string           `json:"status"`
	FailureCode    string           `json:"failure_code,omitempty"`
	FailureMessage string           `json:"failure_message,omitempty"`
	Name           string           `json:"name,omitempty"`
	Score          *float64         `json:"score,omitempty"`
	Profile        string           `json:"profile,omitempty"`
	ReviewReason   string           `json:"review_reason,omitempty"`
	EnrollmentID   string           `json:"enrollment_id,omitempty"`
	Probe          *voiceMatchProbe `json:"probe,omitempty"`
}

type voiceMatchProbe struct {
	SegmentID string `json:"segment_id"`
	StartMS   int64  `json:"start_ms"`
}

func readVoiceMatches(ctx context.Context, engine runtimeengine.Engine, recordingID string, segments []transcriptSegment, canReadSources bool) (map[string]voiceMatchView, error) {
	labels := make([]string, 0)
	seen := make(map[string]bool)
	for _, s := range segments {
		if s.Speaker != "" && s.ContactID == "" && !seen[s.Speaker] {
			seen[s.Speaker] = true
			labels = append(labels, s.Speaker)
		}
	}
	if len(labels) == 0 {
		return nil, nil
	}
	results, err := engine.ExecuteReadQuery(ctx, recording.VoiceMatchReadQuery, runtimeengine.ReadQueryRequest{
		Parameters: map[string]any{recording.FieldRecording: recordingID, recording.FieldSpeakerLabels: labels},
		Pagination: runtimeengine.OffsetPage(1, len(labels)),
	})
	if err != nil {
		return nil, err
	}
	matches := make(map[string]voiceMatchView, len(results.Rows))
	for _, row := range results.Rows {
		id, _ := row[recording.FieldMatchID].(string)
		status, _ := row[recording.FieldMatchStatus].(string)
		reason, _ := row[recording.FieldMatchFailure].(string)
		name, _ := row[recording.FieldContactName].(string)
		profile, _ := row[recording.FieldMatchProfile].(string)
		label, _ := row[recording.FieldSpeakerLabel].(string)
		match := voiceMatchView{Status: status}
		if recording.DisplayableVoiceMatch(status) {
			if name == "" {
				match.Status, reason = recording.VoiceUnknown, recording.VoiceMatchStale
			} else {
				match.ID, match.Name, match.Profile = id, name, profile
				match.UpdatedAt = recordTime(row[recording.FieldMatchUpdatedAt])
				match.Score = voiceScore(row[recording.FieldMatchScore])
				if status == recording.VoiceReview && profile != "" {
					match.ReviewReason = voiceReviewReason(row, match.Score)
				}
				segment, _ := row[recording.FieldMatchProbeSegment].(string)
				start := row[recording.FieldMatchProbeStartMS]
				if startMS := integer(start); recording.ValidReference(segment) && start != nil && startMS >= 0 {
					match.Probe = &voiceMatchProbe{SegmentID: segment, StartMS: startMS}
				}
				if canReadSources {
					match.EnrollmentID, _ = row[recording.FieldEnrollment].(string)
				}
			}
		}
		if reason != "" {
			notice := recording.VoiceMatchFailureNotice(reason)
			match.FailureCode, match.FailureMessage = notice.Code, notice.Message
		}
		matches[label] = match
	}
	return matches, nil
}

func voiceReviewReason(row map[string]any, first *float64) string {
	second := voiceScore(row[recording.FieldSecondScore])
	review := voiceScore(row[recording.FieldReviewThreshold])
	candidate := voiceScore(row[recording.FieldCandidateThreshold])
	margin := voiceScore(row[recording.FieldMatchMargin])
	if first == nil || second == nil {
		return ""
	}
	if review == nil || candidate == nil || margin == nil {
		return ""
	}
	snapshot := recording.VoiceMatchProfile{Review: *review, Candidate: *candidate, MinimumGap: *margin}
	return snapshot.ReviewReason(*first, *second)
}

func voiceScore(value any) *float64 {
	switch score := value.(type) {
	case float64:
		return &score
	case json.Number:
		if val, err := score.Float64(); err == nil {
			return &val
		}
	}
	return nil
}
