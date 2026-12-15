package recording

import (
	"context"
	"fmt"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type voiceEvidenceExecution struct {
	runtimeext.ActionExecution
	enrollmentEpoch int64
	mutations       []runtimeext.RecordMutation
}

func (e *voiceEvidenceExecution) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	switch query.ObjectKey {
	case recording.ContactObject:
		return runtimeext.RecordQueryResult{Records: []runtimeext.Record{{ID: "contact", Fields: map[string]any{
			recording.FieldStatus: recording.ContactActive, recording.FieldVoiceConsentEpoch: int64(3),
			recording.FieldVoiceAuthorizedAt: "2026-12-12T00:00:00Z",
		}}}}, nil
	case recording.SpeakerAssignmentObject:
		return runtimeext.RecordQueryResult{Records: []runtimeext.Record{{ID: "assignment", Fields: map[string]any{
			recording.FieldContact: "contact", recording.FieldRevision: int64(1),
		}}}}, nil
	case recording.VoiceEnrollmentObject:
		for _, filter := range query.Filters {
			if filter.Field == recording.FieldConsentEpoch {
				return runtimeext.RecordQueryResult{Exists: filter.Value == e.enrollmentEpoch}, nil
			}
		}
		return runtimeext.RecordQueryResult{Exists: true}, nil
	case recording.VoiceMatchObject:
		return runtimeext.RecordQueryResult{}, nil
	default:
		return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected evidence query for %s", query.ObjectKey)
	}
}

func (e *voiceEvidenceExecution) ApplyRecordMutation(_ context.Context, mutation runtimeext.RecordMutation) (runtimeext.RecordMutationResult, error) {
	e.mutations = append(e.mutations, mutation)
	return runtimeext.RecordMutationResult{Applied: true}, nil
}

func TestVoiceEvidenceEditsOnlyInvalidateTheCurrentConsentEpoch(t *testing.T) {
	tests := []struct {
		name string
		edit func(context.Context, *voiceEvidenceExecution) error
	}{
		{name: "occasion boundary", edit: func(ctx context.Context, exec *voiceEvidenceExecution) error {
			binding := occasionRangeBinding{assignOccasionBinding: assignOccasionBinding{exec: exec}, recordingID: "recording"}
			crossed := runtimeext.Record{ID: "sample", Fields: map[string]any{
				recording.FieldAssignment: "assignment", recording.FieldContact: "contact", recording.FieldAssignmentRevision: int64(1),
				recording.FieldConsentEpoch: exec.enrollmentEpoch, recording.FieldStartMS: int64(1000), recording.FieldEndMS: int64(4000),
			}}
			return binding.refreshVoiceprintRange(ctx, crossed, []recording.OccasionRange{{ID: "range", StartMS: 3000, EndMS: 5000}})
		}},
		{name: "segment speaker", edit: func(ctx context.Context, exec *voiceEvidenceExecution) error {
			binding := transcriptSpeakerBinding{exec: exec, recordingID: "recording"}
			return binding.InvalidateSpeakerEvidence(ctx, recording.SpeakerEvidenceChange{
				Previous: "speaker_0", StartMS: 1000, EndMS: 4000,
			})
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			old := &voiceEvidenceExecution{enrollmentEpoch: 1}
			if err := tc.edit(t.Context(), old); err != nil || len(old.mutations) != 0 {
				t.Fatalf("an expired enrollment must not mutate its assignment: %v, %+v", err, old.mutations)
			}
			current := &voiceEvidenceExecution{enrollmentEpoch: 3}
			if err := tc.edit(t.Context(), current); err != nil {
				t.Fatal(err)
			}
			if len(current.mutations) != 1 || current.mutations[0].RecordID != "assignment" ||
				current.mutations[0].Fields[recording.FieldRevision] != int64(2) {
				t.Fatalf("expected the current enrollment to be invalidated, got %+v", current.mutations)
			}
		})
	}
}
