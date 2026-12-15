package recording

import (
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestDeletingRecordingRetainsOnlyCurrentAuthorizedVoiceprints(t *testing.T) {
	for _, tc := range []struct {
		name, status    string
		revision, epoch int
		retain          bool
	}{
		{"registered", recording.VoiceRegistered, 1, 1, true},
		{"superseded label", recording.VoiceRegistered, 2, 1, false},
		{"revoked", recording.VoiceRegistered, 1, 2, false},
		{"rejected", recording.VoiceRejected, 1, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := runtimeext.Record{ID: "enrollment", Fields: map[string]any{
				recording.FieldRecording: "audio", recording.FieldContact: "person", recording.FieldStatus: tc.status,
				recording.FieldAssignment: "assignment", recording.FieldAssignmentRevision: 1, recording.FieldConsentEpoch: 1,
				recording.FieldSourceSegment: "segment", recording.FieldStartMS: 100, recording.FieldEndMS: 3200,
				recording.FieldSpeakerID: "cam++", recording.FieldSpeakerRevision: "test",
			}}
			contact := runtimeext.Record{ID: "person", Fields: map[string]any{
				recording.FieldStatus: recording.ContactActive, recording.FieldVoiceConsentEpoch: tc.epoch, recording.FieldVoiceAuthorizedAt: runtimeInstant(1000),
			}}
			vector := runtimeext.Record{ID: "vector", Fields: map[string]any{
				recording.FieldEnrollment: row.ID, recording.FieldVectorEncoding: recording.VoiceprintEncoding, recording.FieldVoiceVector: "sealed",
			}}
			probe := &recordingDeletionStepProbe{rows: map[string]runtimeext.RecordQueryResult{
				recording.VoiceEnrollmentObject: {Records: []runtimeext.Record{row}},
				recording.SpeakerAssignmentObject: {Records: []runtimeext.Record{{ID: "assignment", Fields: map[string]any{
					recording.FieldContact: "person", recording.FieldRecording: "audio", recording.FieldSpeakerLabel: "speaker_0", recording.FieldRevision: tc.revision,
				}}}},
				recording.ContactObject:        {Records: []runtimeext.Record{contact}},
				recording.VoiceEmbeddingObject: {Records: []runtimeext.Record{vector}},
			}}
			binding := deletionBinding{exec: probe}
			next, done, err := binding.CleanDeletionStep(t.Context(), recording.DeletionState{RecordingID: "audio", Owner: "owner"})
			if err != nil || done || next != 5 || len(probe.mutations) != 1 {
				t.Fatalf("cleanup %d %v %v %+v", next, done, err, probe.mutations)
			}
			op := probe.mutations[0]
			if !tc.retain {
				if op.ObjectKey != recording.VoiceEmbeddingObject || op.Operation != runtimeext.MutationDelete {
					t.Fatalf("stale vector retained: %+v", op)
				}
				return
			}
			if op.Operation != runtimeext.MutationUpdate || op.ObjectKey != recording.VoiceEnrollmentObject || op.RecordID != row.ID {
				t.Fatalf("lost enrollment: %+v", op)
			}
			for field, value := range op.Fields {
				row.Fields[field] = value
			}
			for _, field := range []string{recording.FieldRecording, recording.FieldSourceSegment, recording.FieldAssignment, recording.FieldStartMS, recording.FieldEndMS} {
				if row.Fields[field] != nil {
					t.Fatalf("source field %s still present", field)
				}
			}
			gallery := &galleryTestExecution{rows: map[string][]runtimeext.Record{
				recording.VoiceEnrollmentObject: {row}, recording.ContactObject: {contact}, recording.VoiceEmbeddingObject: {vector},
			}}
			match := voiceMatchBinding{exec: gallery}
			refs, err := match.voiceReferences(t.Context(), "owner", "next")
			if err != nil || len(refs) != 1 || refs[0].RecordingID != "" || refs[0].EnrollmentID != row.ID || refs[0].SealedVector != "sealed" {
				t.Fatalf("retained voice absent: %+v %v", refs, err)
			}
			source := voiceprintBinding{exec: probe}
			if valid, err := source.validMatchSource(t.Context(), row, "owner"); err != nil || !valid {
				t.Fatalf("retained reference rejected: %v", err)
			}
			if refs, err := match.voiceReferences(t.Context(), "other", "next"); err != nil || len(refs) != 0 {
				t.Fatalf("cross-account match: %+v %v", refs, err)
			}
			contact.Fields[recording.FieldVoiceConsentEpoch] = 2
			if refs, err := match.voiceReferences(t.Context(), "owner", "next"); err != nil || len(refs) != 0 {
				t.Fatalf("matched revoked voice: %+v %v", refs, err)
			}
			if valid, err := source.validMatchSource(t.Context(), row, "owner"); err != nil || valid {
				t.Fatalf("revoked between comparison and confirmation: %v", err)
			}
			probe.mutations = nil
			if _, err := binding.eraseEnrollmentReferences(t.Context(), recording.FieldContact, "person", ""); err != nil || len(probe.mutations) != 1 || probe.mutations[0].ObjectKey != recording.VoiceEmbeddingObject {
				t.Fatalf("contact deletion did not remove retained vector: %+v %v", probe.mutations, err)
			}
		})
	}
}
