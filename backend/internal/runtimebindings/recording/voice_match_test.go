package recording

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/domainry/domainry-foundation/apperror"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type galleryTestExecution struct {
	runtimeext.ActionExecution
	queries []runtimeext.RecordQuery
	rows    map[string][]runtimeext.Record
	loaded  map[string]int
}

func (e *galleryTestExecution) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	e.queries = append(e.queries, query)
	if !query.Valid() || query.Operation != runtimeext.QueryList {
		return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected gallery query: %+v", query)
	}
	var matches []runtimeext.Record
	for _, row := range e.rows[query.ObjectKey] {
		selected := true
		for _, filter := range query.Filters {
			value := rowValue(row, filter.Field)
			switch filter.Operator {
			case "eq":
				selected = selected && filter.Value == value
			case "ne":
				selected = selected && filter.Value != value
			case "in":
				selected = selected && slices.Contains(filter.Values, value)
			default:
				return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected gallery filter: %+v", filter)
			}
		}
		if selected {
			matches = append(matches, row)
		}
	}
	var offset int
	if query.Cursor != "" {
		var err error
		offset, err = strconv.Atoi(query.Cursor)
		if err != nil || offset < 0 || offset >= len(matches) {
			return runtimeext.RecordQueryResult{}, fmt.Errorf("invalid gallery fixture cursor %q", query.Cursor)
		}
	}
	end := min(offset+query.Limit, len(matches))
	result := runtimeext.RecordQueryResult{Records: matches[offset:end]}
	if end < len(matches) {
		result.NextCursor = strconv.Itoa(end)
	}
	if e.loaded != nil {
		e.loaded[query.ObjectKey] += len(result.Records)
	}
	return result, nil
}

func TestVoiceGalleryBoundsSourceLookupAndKeepsAccountScope(t *testing.T) {
	const owner, target, historySize = "owner", "target", 350
	makeExecution := func() *galleryTestExecution {
		exec := &galleryTestExecution{rows: map[string][]runtimeext.Record{}, loaded: map[string]int{}}
		for index := range historySize {
			recordingID := fmt.Sprintf("history-%d", index)
			exec.rows[recording.JobObject] = append(exec.rows[recording.JobObject], runtimeext.Record{
				ID: recordingID + "-analysis", Fields: map[string]any{
					recording.FieldRecording: recordingID, recording.FieldAudioOwner: owner, recording.FieldStatus: string(recording.Succeeded),
				},
			})
		}
		return exec
	}

	t.Run("empty gallery skips completed jobs", func(t *testing.T) {
		exec := makeExecution()
		refs, err := (voiceMatchBinding{exec: exec}).voiceReferences(t.Context(), owner, target)
		if err != nil || len(refs) != 0 || len(exec.queries) != 2 || exec.loaded[recording.JobObject] != 0 {
			t.Fatalf("expected attached and retained lookups and no analysis history, got %+v, %v, %+v", refs, err, exec.queries)
		}
	})

	for _, large := range []bool{false, true} {
		name := "small gallery checks only source jobs"
		if large {
			name = "large gallery keeps paginating the owner's jobs"
		}
		t.Run(name, func(t *testing.T) {
			exec := makeExecution()
			add := func(object, id string, fields map[string]any) {
				exec.rows[object] = append(exec.rows[object], runtimeext.Record{ID: id, Fields: fields})
			}
			add(recording.JobObject, "other-owner-analysis", map[string]any{
				recording.FieldRecording: "other-owner-source", recording.FieldAudioOwner: "other-owner", recording.FieldStatus: string(recording.Succeeded),
			})
			add(recording.JobObject, "target-analysis", map[string]any{
				recording.FieldRecording: target, recording.FieldAudioOwner: owner, recording.FieldStatus: string(recording.Succeeded),
			})
			add(recording.ContactObject, "authorized", map[string]any{
				recording.FieldStatus: recording.ContactActive, recording.FieldVoiceConsentEpoch: 1, recording.FieldVoiceAuthorizedAt: "2026-12-12T00:00:00Z",
			})
			addEnrollment := func(source string) {
				assignment, enrollment := source+"-label", source+"-enrollment"
				add(recording.ObjectKey, source, map[string]any{recording.FieldStatus: string(recording.Succeeded)})
				add(recording.SpeakerAssignmentObject, assignment, map[string]any{
					recording.FieldContact: "authorized", recording.FieldRecording: source, recording.FieldRevision: 1, recording.FieldSpeakerLabel: "speaker_0",
				})
				add(recording.VoiceEnrollmentObject, enrollment, map[string]any{
					recording.FieldRecording: source, recording.FieldContact: "authorized", recording.FieldAssignment: assignment,
					recording.FieldAssignmentRevision: 1, recording.FieldConsentEpoch: 1, recording.FieldStatus: recording.VoiceRegistered,
					recording.FieldSpeakerID: "cam++", recording.FieldSpeakerRevision: "test",
				})
				add(recording.VoiceEmbeddingObject, source+"-vector", map[string]any{
					recording.FieldEnrollment: enrollment, recording.FieldVectorEncoding: recording.VoiceprintEncoding, recording.FieldVoiceVector: "sealed",
				})
			}
			addEnrollment("history-349")
			addEnrollment("other-owner-source")
			addEnrollment(target)
			if large {
				for i := range galleryLookupPageSize {
					addEnrollment(fmt.Sprintf("unrelated-%d", i))
				}
			}

			refs, err := (voiceMatchBinding{exec: exec}).voiceReferences(t.Context(), owner, target)
			if err != nil || len(refs) != 1 || refs[0].EnrollmentID != "history-349-enrollment" {
				t.Fatalf("expected only the target owner's prior sample, got %+v, %v", refs, err)
			}
			if jobs := exec.loaded[recording.JobObject]; (!large && jobs != 1) || (large && jobs != historySize) {
				t.Fatalf("unexpected number of completed jobs read: %d", jobs)
			}
			if first := exec.queries[0]; first.ObjectKey != recording.VoiceEnrollmentObject ||
				!slices.Equal(first.Projection, []string{recording.FieldRecording}) || first.Limit != galleryLookupPageSize {
				t.Fatalf("gallery discovery should read only source IDs, got %+v", first)
			}
			if exec.loaded[recording.VoiceEmbeddingObject] != 1 {
				t.Fatal("an unrelated enrollment's vector was read")
			}
		})
	}
}

func rowValue(row runtimeext.Record, field string) any {
	if field == galleryRecordID {
		return row.ID
	}
	return row.Fields[field]
}

func TestVoiceReferenceBatchOnlyLoadsEligibleVectors(t *testing.T) {
	exec := &galleryTestExecution{rows: map[string][]runtimeext.Record{}}
	add := func(object, id string, fields map[string]any) {
		exec.rows[object] = append(exec.rows[object], runtimeext.Record{ID: id, Fields: fields})
	}
	add(recording.ContactObject, "authorized", map[string]any{
		recording.FieldStatus: recording.ContactActive, recording.FieldVoiceConsentEpoch: 2, recording.FieldVoiceAuthorizedAt: "2026-12-12T00:00:00Z",
	})
	add(recording.ContactObject, "revoked", map[string]any{
		recording.FieldStatus: recording.ContactActive, recording.FieldVoiceConsentEpoch: 2, recording.FieldVoiceAuthorizedAt: "1970-01-01T00:00:00Z",
	})
	var enrollments []runtimeext.Record
	for index := range 100 {
		source, assignment, enrollment := fmt.Sprintf("source-%d", index), fmt.Sprintf("assignment-%d", index), fmt.Sprintf("enrollment-%d", index)
		status, speakerSource, contact, epoch := string(recording.Succeeded), source, "authorized", 2
		switch index {
		case 96:
			status = string(recording.Deleting)
		case 97:
			speakerSource = "other-source"
		case 98:
			contact = "revoked"
		case 99:
			epoch = 1
		}
		add(recording.ObjectKey, source, map[string]any{recording.FieldStatus: status})
		add(recording.SpeakerAssignmentObject, assignment, map[string]any{
			recording.FieldContact: contact, recording.FieldRecording: speakerSource, recording.FieldRevision: 1, recording.FieldSpeakerLabel: "speaker_0",
		})
		add(recording.VoiceEmbeddingObject, fmt.Sprintf("vector-%d", index), map[string]any{
			recording.FieldEnrollment: enrollment, recording.FieldVectorEncoding: recording.VoiceprintEncoding, recording.FieldVoiceVector: "sealed",
		})
		enrollments = append(enrollments, runtimeext.Record{ID: enrollment, Fields: map[string]any{
			recording.FieldRecording: source, recording.FieldContact: contact, recording.FieldAssignment: assignment,
			recording.FieldAssignmentRevision: 1, recording.FieldConsentEpoch: epoch, recording.FieldSpeakerID: "cam++", recording.FieldSpeakerRevision: "test",
		}})
	}
	refs, err := (voiceMatchBinding{exec: exec}).voiceReferenceBatch(t.Context(), enrollments)
	if err != nil || len(refs) != 96 {
		t.Fatalf("got %d eligible references, want 96 (error: %v)", len(refs), err)
	}
	if len(exec.queries) != 4 {
		t.Fatalf("issued %d queries for a page of 100 enrollments, want 4", len(exec.queries))
	}
	if query := exec.queries[2]; query.ObjectKey != recording.ContactObject || !slices.Equal(query.Filters[0].Values, []any{"authorized", "revoked"}) {
		t.Fatalf("expected one lookup of the distinct contacts, got %+v", query)
	}
	query := exec.queries[3]
	if query.ObjectKey != recording.VoiceEmbeddingObject || len(query.Filters[1].Values) != len(refs) {
		t.Fatalf("expected sealed vectors to be read only for verified enrollments")
	}
	for index, ref := range refs {
		if id := fmt.Sprintf("enrollment-%d", index); ref.EnrollmentID != id || query.Filters[1].Values[index] != id {
			t.Fatalf("reference %d returned or queried an ineligible enrollment", index)
		}
		if ref.EmbeddingID != fmt.Sprintf("vector-%d", index) {
			t.Fatalf("reference %d did not carry the scored vector record ID", index)
		}
		if ref.RecordingID != fmt.Sprintf("source-%d", index) {
			t.Fatalf("reference %d lost its source recording", index)
		}
	}
}

func TestVoiceMatchFinishesWhenSourceEnrollmentWasDeleted(t *testing.T) {
	missing := apperror.New(apperror.KindNotFound, runtimeext.ErrorCodeRecordNotFound, nil, nil)
	transient := errors.New("enrollment read interrupted")
	for _, tc := range []struct {
		name    string
		readErr error
		wantErr error
	}{
		{name: "source removed", readErr: missing},
		{name: "database read failed", readErr: transient, wantErr: transient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := &finishingVoiceMatchExecution{enrollmentError: tc.readErr}
			outcome, err := (voiceMatchBinding{exec: exec}).FinishMatch(t.Context(), recording.VoiceMatchJob{
				MatchID: "match", MatchUpdatedAt: runtimeInstant(1000),
			}, recording.VoiceMatchResult{
				Status: recording.VoiceReference,
				Best:   recording.VoiceReferenceScore{Reference: recording.VoiceMatchReference{EnrollmentID: "removed", ContactID: "contact"}, Score: 0.95},
				Probe:  recording.VoiceProbe{SegmentID: "segment", StartMS: 0, EndMS: 4000}, GallerySHA256: "obsolete-gallery",
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got error %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if len(exec.mutations) != 0 {
					t.Fatalf("failed read must leave the match unchanged: %+v", exec.mutations)
				}
				return
			}
			if outcome != (recording.VoiceMatchOutcome{Status: recording.VoiceUnknown, FailureCode: recording.VoiceMatchStale}) {
				t.Fatalf("expected an anonymous stale result and no source fingerprints, got %+v", outcome)
			}
			if len(exec.mutations) != 2 || exec.mutations[0].ObjectKey != recording.ObjectKey ||
				exec.mutations[0].Fields[recording.FieldSpeakersChanged] == nil ||
				exec.mutations[1].ObjectKey != recording.VoiceMatchObject ||
				exec.mutations[1].Fields[recording.FieldStatus] != recording.VoiceUnknown ||
				exec.mutations[1].Fields[recording.FieldFailure] != recording.VoiceMatchStale ||
				len(exec.mutations[1].Fields) != 2 {
				t.Fatalf("expected a transcript refresh and a match without private references, got %+v", exec.mutations)
			}
		})
	}
}

func TestVoiceMatchIgnoresTasksFromAnEarlierOccasionLayout(t *testing.T) {
	exec := &finishingVoiceMatchExecution{}
	binding := voiceMatchBinding{exec: exec}
	request := recording.VoiceMatchJob{MatchID: "match", MatchUpdatedAt: runtimeInstant(999)}
	_, before, err := binding.LoadMatch(t.Context(), request)
	if err != nil || before.Status != recording.VoiceMatchSuperseded {
		t.Fatalf("old job can start after an occasion edit: %+v, %v", before, err)
	}
	after, err := binding.FinishMatch(t.Context(), request, recording.VoiceMatchResult{Status: recording.VoiceReference})
	if err != nil || after.Status != recording.VoiceMatchSuperseded || len(exec.mutations) != 0 {
		t.Fatalf("old result overwrote the newly queued match: %+v, %+v, %v", after, exec.mutations, err)
	}
}

func TestConfirmVoiceMatchReportsExpiredEvidence(t *testing.T) {
	missing := apperror.New(apperror.KindNotFound, runtimeext.ErrorCodeRecordNotFound, nil, nil)
	transient := errors.New("enrollment read interrupted")
	for _, tc := range []struct {
		name                string
		matchErr, sourceErr error
		staleSnapshot       bool
		failureCode         string
		wantErr             error
	}{
		{name: "reference conflict", failureCode: recording.VoiceReferenceConflict, sourceErr: transient, wantErr: recording.ErrVoiceMatchStale},
		{name: "match removed", matchErr: missing, wantErr: recording.ErrVoiceMatchStale},
		{name: "match recomputed", staleSnapshot: true, wantErr: recording.ErrVoiceMatchStale},
		{name: "source removed", sourceErr: missing, wantErr: recording.ErrVoiceMatchStale},
		{name: "source temporarily unavailable", sourceErr: transient, wantErr: transient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := &finishingVoiceMatchExecution{confirmable: true, failureCode: tc.failureCode, matchError: tc.matchErr, enrollmentError: tc.sourceErr}
			updatedAt := int64(1000)
			if tc.staleSnapshot {
				updatedAt--
			}
			contact, err := (speakerBinding{exec: exec, recordingID: "recording"}).ResolveMatch(t.Context(), "match", "speaker_0", updatedAt)
			if contact != "" || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got contact %q and error %v, want %v", contact, err, tc.wantErr)
			}
		})
	}
}

type finishingVoiceMatchExecution struct {
	runtimeext.ActionExecution
	confirmable     bool
	failureCode     string
	matchError      error
	enrollmentError error
	mutations       []runtimeext.RecordMutation
}

func (e *finishingVoiceMatchExecution) Identity() runtimeext.ExecutionIdentity {
	return runtimeext.ExecutionIdentity{RecordID: "recording"}
}

func (e *finishingVoiceMatchExecution) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	switch query.ObjectKey {
	case recording.ObjectKey:
		return runtimeext.RecordQueryResult{Records: []runtimeext.Record{{ID: "recording"}}}, nil
	case recording.VoiceMatchObject:
		if e.matchError != nil {
			return runtimeext.RecordQueryResult{}, e.matchError
		}
		if e.confirmable {
			return runtimeext.RecordQueryResult{Records: []runtimeext.Record{{ID: "match", UpdatedAt: runtimeInstant(1000), Fields: map[string]any{
				recording.FieldRecording: "recording", recording.FieldStatus: recording.VoiceReference, recording.FieldSpeakerLabel: "speaker_0", recording.FieldFailure: e.failureCode,
				recording.FieldContact: "contact", recording.FieldEnrollment: "source",
			}}}}, nil
		}
		return runtimeext.RecordQueryResult{Records: []runtimeext.Record{{ID: "match", UpdatedAt: runtimeInstant(1000), Fields: map[string]any{
			recording.FieldRecording: "recording", recording.FieldStatus: string(recording.Queued), recording.FieldSpeakerLabel: "speaker_0",
		}}}}, nil
	case recording.SpeakerAssignmentObject:
		return runtimeext.RecordQueryResult{}, nil
	case recording.VoiceEnrollmentObject:
		return runtimeext.RecordQueryResult{}, e.enrollmentError
	default:
		return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected query for %s", query.ObjectKey)
	}
}

func (e *finishingVoiceMatchExecution) ApplyRecordMutation(_ context.Context, mutation runtimeext.RecordMutation) (runtimeext.RecordMutationResult, error) {
	e.mutations = append(e.mutations, mutation)
	return runtimeext.RecordMutationResult{Applied: true}, nil
}
