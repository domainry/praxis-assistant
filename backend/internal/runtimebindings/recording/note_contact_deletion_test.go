package recording

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/domainry/domainry-foundation/apperror"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestNoteInputOmitsDeletingAndMissingContacts(t *testing.T) {
	exec := &noteContactExecution{contacts: map[string]string{
		"active": recording.ContactActive, "archived": recording.ContactArchived, "deleting": string(recording.Deleting),
	}}
	input := recording.NoteTranscriptInput{}
	for _, id := range []string{"active", "archived", "deleting", "missing"} {
		input.Lines = append(input.Lines, recording.NoteSourceLine{Text: "发言正文", Evidence: recording.NoteEvidence{Speaker: id}})
		exec.assignments = append(exec.assignments, noteTestAssignment(id))
	}
	binding := noteGenerationBinding{noteBinding: noteBinding{exec: exec, recordingID: "recording"}}
	if err := binding.loadNoteParticipants(t.Context(), &input); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(input.ContactIDs(), []string{"active", "archived"}) {
		t.Fatalf("unexpected contact references: %v", input.ContactIDs())
	}
	if len(input.Participants) != 1 || input.Participants[0].ID != "active" {
		t.Fatalf("unexpected model participants: %+v", input.Participants)
	}
	for _, line := range input.Lines {
		if line.Text != "发言正文" || line.Evidence.Speaker == "" {
			t.Fatal("contact filtering removed speech or its speaker label")
		}
	}
}

func TestNoteDoesNotCheckpointIfContactDeletionWinsTheLock(t *testing.T) {
	for _, changed := range []string{string(recording.Deleting), "deleted"} {
		t.Run(changed, func(t *testing.T) {
			exec := &noteContactExecution{
				deadlineExecution: deadlineExecution{
					item: runtimeext.Record{ID: "recording", Fields: map[string]any{
						recording.FieldStatus:                    string(recording.Succeeded),
						recording.FieldNoteGenerationStatus:      string(recording.Queued),
						recording.FieldNoteGenerationAttempt:     1,
						recording.FieldNoteGenerationRequestedAt: runtimeInstant(time.Now().UnixMilli()),
					}},
					line: runtimeext.Record{ID: "line", Fields: map[string]any{
						recording.FieldText: "确定发布方案。", recording.FieldStartMS: 0, recording.FieldEndMS: 4000,
						recording.FieldSpeakerLabel: "contact",
					}},
				},
				contacts:    map[string]string{"contact": recording.ContactActive},
				assignments: []runtimeext.Record{noteTestAssignment("contact")},
			}
			exec.beforeLock = func() {
				if changed == "deleted" {
					delete(exec.contacts, "contact")
				} else {
					exec.contacts["contact"] = changed
				}
			}
			binding := noteGenerationBinding{noteBinding: noteBinding{exec: exec, recordingID: exec.item.ID}, worker: "worker"}
			job := recording.NoteGenerationJob{Attempt: 1}
			input, progress, _, err := binding.LoadNoteGeneration(t.Context(), job)
			if err != nil || !slices.Equal(input.ContactIDs(), []string{"contact"}) {
				t.Fatalf("setup requires a confirmed note speaker, got %v, %v", input.ContactIDs(), err)
			}
			progress.ModelKey = "model"
			state, err := binding.FinishNoteBatch(t.Context(), job,
				recording.NoteGenerationState{Status: string(recording.Queued), Attempt: 1, NextBatch: 1}, progress, input.ContactIDs())
			if err != nil || state.Status != string(recording.Failed) || state.FailureCode != recording.CodeNoteSource ||
				state.NextBatch != 0 || exec.checkpoint.ID != "" || exec.pending != nil {
				t.Fatalf("deletion should invalidate the checkpoint, got state %+v, checkpoint %q, error %v", state, exec.checkpoint.ID, err)
			}
		})
	}
}

type noteContactExecution struct {
	deadlineExecution
	contacts    map[string]string
	assignments []runtimeext.Record
	beforeLock  func()
}

func (e *noteContactExecution) QueryRecords(ctx context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	switch query.ObjectKey {
	case recording.SpeakerAssignmentObject:
		return runtimeext.RecordQueryResult{Records: e.assignments}, nil
	case recording.ContactObject:
		if query.Operation == runtimeext.QueryGetForUpdate {
			e.beforeLock()
			status, found := e.contacts[query.RecordID]
			if !found {
				return runtimeext.RecordQueryResult{}, apperror.New(apperror.KindNotFound, runtimeext.ErrorCodeRecordNotFound, nil, nil)
			}
			return runtimeext.RecordQueryResult{Records: []runtimeext.Record{noteTestContact(query.RecordID, status)}}, nil
		}
		var rows []runtimeext.Record
		for id, status := range e.contacts {
			for _, filter := range query.Filters {
				if filter.Field == recording.FieldStatus &&
					(filter.Value == status || slices.Contains(filter.Values, any(status))) {
					rows = append(rows, noteTestContact(id, status))
				}
			}
		}
		return runtimeext.RecordQueryResult{Records: rows}, nil
	default:
		return e.deadlineExecution.QueryRecords(ctx, query)
	}
}

func noteTestAssignment(id string) runtimeext.Record {
	return runtimeext.Record{Fields: map[string]any{recording.FieldSpeakerLabel: id, recording.FieldContact: id}}
}

func noteTestContact(id, status string) runtimeext.Record {
	return runtimeext.Record{ID: id, Fields: map[string]any{recording.FieldName: "人物 " + id, recording.FieldStatus: status}}
}
