package recording

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func (b noteGenerationBinding) noteCheckpoint(ctx context.Context, field string) (runtimeext.Record, error) {
	rows, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.NoteCheckpointObject, Limit: 1,
		Filters:    []runtimeext.Filter{{Field: recording.FieldRecording, Operator: "eq", Value: b.recordingID}},
		Projection: []string{field},
	})
	if err != nil || len(rows.Records) == 0 {
		return runtimeext.Record{}, err
	}
	return rows.Records[0], nil
}

func (b noteGenerationBinding) loadNoteCheckpoint(ctx context.Context, fingerprint string) (recording.NoteGenerationProgress, error) {
	row, err := b.noteCheckpoint(ctx, recording.FieldNoteCheckpointPayload)
	if err != nil {
		return recording.NoteGenerationProgress{}, err
	}
	var progress recording.NoteGenerationProgress
	payload, _ := row.Fields[recording.FieldNoteCheckpointPayload].(string)
	if json.Unmarshal([]byte(payload), &progress) != nil || progress.Fingerprint != fingerprint || progress.ModelKey == "" {
		return recording.NoteGenerationProgress{}, &recording.NoteGenerationFailure{Code: recording.CodeNoteSource}
	}
	return progress, nil
}

func (b noteGenerationBinding) saveNoteCheckpoint(ctx context.Context, progress recording.NoteGenerationProgress, contacts []string) error {
	payload, err := json.Marshal(progress)
	if err != nil {
		return err
	}
	row, err := b.noteCheckpoint(ctx, recording.FieldRecording)
	if err != nil {
		return err
	}
	mutation := runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.NoteCheckpointObject,
		Fields: map[string]any{
			recording.FieldNoteCheckpointPayload:  string(payload),
			recording.FieldNoteCheckpointContacts: "|" + strings.Join(contacts, "|") + "|",
		},
	}
	if row.ID == "" {
		mutation.Fields[recording.FieldRecording] = b.recordingID
	} else {
		mutation.Operation, mutation.RecordID = runtimeext.MutationUpdate, row.ID
	}
	_, err = b.exec.ApplyRecordMutation(ctx, mutation)
	return err
}

func (b noteGenerationBinding) clearNoteCheckpoint(ctx context.Context) error {
	row, err := b.noteCheckpoint(ctx, recording.FieldRecording)
	if err != nil || row.ID == "" {
		return err
	}
	return (deletionBinding{exec: b.exec}).remove(ctx, recording.NoteCheckpointObject, row.ID)
}
