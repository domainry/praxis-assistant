package recording

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func TestNoteGenerationWaitResetsAfterCompletedBatch(t *testing.T) {
	const recordingID = "r"
	const firstAttempt = 1
	before := time.Now().UnixMilli()
	initialRequest := before - recording.MaxNoteGenerationWaitMS + 30_000
	exec := &deadlineExecution{
		item: runtimeext.Record{ID: recordingID, Fields: map[string]any{
			recording.FieldStatus:                    string(recording.Succeeded),
			recording.FieldNoteGenerationStatus:      string(recording.Queued),
			recording.FieldNoteGenerationAttempt:     firstAttempt,
			recording.FieldNoteGenerationRequestedAt: runtimeInstant(initialRequest),
		}},
		line: runtimeext.Record{ID: "s", Fields: map[string]any{
			recording.FieldText: "确定发布方案。", recording.FieldStartMS: 0, recording.FieldEndMS: 4000,
		}},
	}
	binding := noteGenerationBinding{noteBinding: noteBinding{exec: exec, recordingID: recordingID}, worker: "worker"}
	input, _, _, err := binding.LoadNoteGeneration(t.Context(), recording.NoteGenerationJob{Attempt: firstAttempt})
	if err != nil {
		t.Fatal(err)
	}
	progress := recording.NoteGenerationProgress{Fingerprint: input.Fingerprint(), ModelKey: "model"}
	_, err = binding.FinishNoteBatch(t.Context(), recording.NoteGenerationJob{Attempt: firstAttempt},
		recording.NoteGenerationState{Status: string(recording.Queued), Attempt: firstAttempt, NextBatch: 1}, progress, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := noteGenerationState(exec.item)
	if state.RequestedAt < before || state.RequestedAt > time.Now().UnixMilli() || exec.pending == nil || exec.checkpoint.ID == "" {
		t.Fatalf("next batch lacks a fresh wait window and checkpoint: %+v", state)
	}
	if state.Expired(initialRequest+recording.MaxNoteGenerationWaitMS+1) ||
		!state.Expired(state.RequestedAt+recording.MaxNoteGenerationWaitMS) {
		t.Fatalf("timeout ignores when the next batch was queued: %+v", state)
	}

	// Age only the pending batch and verify the real handler leaves the previous batch available.
	exec.item.Fields[recording.FieldNoteGenerationRequestedAt] = runtimeInstant(before - recording.MaxNoteGenerationWaitMS - 30_000)
	binding.call = func(context.Context, string, recording.NoteGenerationJob, recording.NoteTranscriptInput, string) (recording.GeneratedNoteBatch, error) {
		t.Fatal("expired batch called the model before explicit resume")
		return recording.GeneratedNoteBatch{}, nil
	}
	previous := exec.checkpoint.Fields[recording.FieldNoteCheckpointPayload]
	state, err = usecase.GenerateNoteDrafts(t.Context(), binding, recording.NoteGenerationJob{Attempt: firstAttempt, Batch: 1})
	if err != nil || state.Status != string(recording.Failed) || state.FailureCode != recording.CodeNoteGenerationExpired ||
		!state.CanResume("worker", before) || state.NextBatch != 1 || previous != exec.checkpoint.Fields[recording.FieldNoteCheckpointPayload] {
		t.Fatalf("expired batch lost its previous progress: %+v, %v", state, err)
	}
}

type deadlineExecution struct {
	runtimeext.ActionExecution
	item, line, checkpoint runtimeext.Record
	pending                *runtimeext.BusinessJobRequest
}

func (e *deadlineExecution) Identity() runtimeext.ExecutionIdentity {
	return runtimeext.ExecutionIdentity{RecordID: e.item.ID}
}

func (e *deadlineExecution) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	var rows []runtimeext.Record
	switch query.ObjectKey {
	case recording.ObjectKey:
		rows = []runtimeext.Record{e.item}
	case recording.TranscriptSegmentObject:
		rows = []runtimeext.Record{e.line}
	case recording.SpeakerAssignmentObject:
	case recording.NoteCheckpointObject:
		if e.checkpoint.ID != "" {
			rows = []runtimeext.Record{e.checkpoint}
		}
	default:
		return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected fixture query for %s", query.ObjectKey)
	}
	return runtimeext.RecordQueryResult{Records: rows}, nil
}

func (e *deadlineExecution) ApplyRecordMutation(_ context.Context, mutation runtimeext.RecordMutation) (runtimeext.RecordMutationResult, error) {
	switch mutation.ObjectKey {
	case recording.ObjectKey:
		maps.Copy(e.item.Fields, mutation.Fields)
	case recording.NoteCheckpointObject:
		if mutation.Operation != runtimeext.MutationCreate {
			return runtimeext.RecordMutationResult{}, fmt.Errorf("unexpected fixture checkpoint mutation %s", mutation.Operation)
		}
		e.checkpoint = runtimeext.Record{ID: "checkpoint", Fields: mutation.Fields}
	default:
		return runtimeext.RecordMutationResult{}, fmt.Errorf("unexpected fixture mutation for %s", mutation.ObjectKey)
	}
	return runtimeext.RecordMutationResult{Applied: true}, nil
}

func (e *deadlineExecution) RunBusinessJob(_ context.Context, request runtimeext.BusinessJobRequest) (runtimeext.BusinessJobReceipt, error) {
	e.pending = &request
	return runtimeext.BusinessJobReceipt{JobID: "next-batch"}, nil
}
