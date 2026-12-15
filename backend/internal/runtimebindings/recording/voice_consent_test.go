package recording

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type queuedVoiceprintExecution struct {
	runtimeext.ActionExecution
	enrollment runtimeext.Record
	previous   runtimeext.Record
	jobs       []runtimeext.BusinessJobRequest
}

func (e *queuedVoiceprintExecution) Identity() runtimeext.ExecutionIdentity {
	return runtimeext.ExecutionIdentity{RecordID: "recording"}
}

func (e *queuedVoiceprintExecution) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	var row runtimeext.Record
	switch query.ObjectKey {
	case recording.VoiceEnrollmentObject:
		row = e.enrollment
	case recording.TranscriptSegmentObject:
		row = e.previous
	case recording.OccasionRangeObject:
		row = runtimeext.Record{ID: "replacement-occasion", Fields: map[string]any{
			recording.FieldStartMS: int64(3000), recording.FieldEndMS: int64(9000),
		}}
	default:
		return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected query for %s", query.ObjectKey)
	}
	if row.ID == "" {
		return runtimeext.RecordQueryResult{}, nil
	}
	return runtimeext.RecordQueryResult{Records: []runtimeext.Record{row}}, nil
}

func (e *queuedVoiceprintExecution) ApplyRecordMutation(_ context.Context, mutation runtimeext.RecordMutation) (runtimeext.RecordMutationResult, error) {
	if mutation.ObjectKey != recording.VoiceEnrollmentObject || mutation.Operation != runtimeext.MutationUpdate || mutation.RecordID != e.enrollment.ID {
		return runtimeext.RecordMutationResult{}, fmt.Errorf("unexpected mutation: %+v", mutation)
	}
	maps.Copy(e.enrollment.Fields, mutation.Fields)
	return runtimeext.RecordMutationResult{Record: e.enrollment, Applied: true}, nil
}

func (e *queuedVoiceprintExecution) RunBusinessJob(_ context.Context, request runtimeext.BusinessJobRequest) (runtimeext.BusinessJobReceipt, error) {
	e.jobs = append(e.jobs, request)
	return runtimeext.BusinessJobReceipt{}, nil
}

func TestLabelSpeakerReplacesOnlyAnInvalidQueuedVoiceprintConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		newSegment  string
		oldReplaced bool
		wantNewJob  bool
	}{
		{name: "same confirmation", newSegment: "old"},
		{name: "different utterance while original confirmation is valid", newSegment: "new"},
		{name: "confirm after original utterance is split", newSegment: "new", oldReplaced: true, wantNewJob: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := &queuedVoiceprintExecution{
				enrollment: runtimeext.Record{ID: "sample", Fields: map[string]any{
					recording.FieldRecording: "recording", recording.FieldStatus: string(recording.Queued),
					recording.FieldAttempts: int64(1), recording.FieldSourceSegment: "old",
					recording.FieldOccasionRange: "prior-occasion",
				}},
				previous: runtimeext.Record{ID: "old", Fields: map[string]any{
					recording.FieldRecording: "recording", recording.FieldSpeakerLabel: "speaker_0",
					recording.FieldSuperseded: tc.oldReplaced,
				}},
			}
			binding := speakerBinding{exec: exec, recordingID: "recording", stagedParent: true,
				newConsent:   voiceConsent{contact: "contact", epoch: 1, authorized: "2026-12-12T00:00:00Z", active: true},
				confirmation: recording.VoiceprintSegment{ID: tc.newSegment, StartMS: 5000, EndMS: 8000, Speaker: "speaker_0"},
			}
			assignment := recording.SpeakerAssignment{ID: "assignment", ContactID: "contact", Label: "speaker_0", Revision: 1}
			for range 2 {
				if err := binding.ScheduleVoiceprint(t.Context(), assignment, tc.newSegment, false); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.wantNewJob {
				if len(exec.jobs) != 0 || exec.enrollment.Fields[recording.FieldSourceSegment] != "old" {
					t.Fatal("intact confirmation should keep its original registration task")
				}
				return
			}
			if len(exec.jobs) != 1 || exec.jobs[0].JobKey != "sample.2" || exec.enrollment.Fields[recording.FieldOccasionRange] != "replacement-occasion" {
				t.Fatalf("wanted one replacement tied to its own occasion, got %+v, %+v", exec.jobs, exec.enrollment.Fields)
			}
			var request recording.VoiceprintJob
			if err := json.Unmarshal(exec.jobs[0].Payload, &request); err != nil || request.Attempt != 2 ||
				request.EnrollmentID != exec.enrollment.ID || !request.Confirms(binding.confirmation, assignment.Label) {
				t.Fatalf("unexpected replacement job: %+v, %v", request, err)
			}
			old := recording.VoiceprintJob{EnrollmentID: exec.enrollment.ID, Attempt: 1}
			_, outcome, err := (voiceprintBinding{exec: exec}).findEnrollment(t.Context(), old, runtimeext.QueryGetForUpdate)
			if err != nil || outcome.Status != recording.VoiceCancelled {
				t.Fatalf("old worker must skip its write, got %+v, %v", outcome, err)
			}
		})
	}
}
