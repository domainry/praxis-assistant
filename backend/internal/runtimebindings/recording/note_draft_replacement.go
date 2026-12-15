package recording

import (
	"context"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func (b noteGenerationBinding) planNoteReplacement(ctx context.Context, drafts []recording.BoundNoteDraft) ([]runtimeext.Record, []recording.BoundNoteDraft, error) {
	var prior []runtimeext.Record
	wanted := make(map[recording.NoteDraftKey]bool, len(drafts))
	for _, draft := range drafts {
		wanted[draft.Key()] = true
	}
	for _, object := range []string{recording.RecordingSummaryObject, recording.ActionItemObject} {
		query := runtimeext.RecordQuery{
			Operation: runtimeext.QueryList, ObjectKey: object, Limit: 200,
			Filters: []runtimeext.Filter{
				{Field: recording.FieldRecording, Operator: "eq", Value: b.recordingID},
				{Field: recording.FieldStatus, Operator: "in", Values: []any{recording.NoteDraft, recording.NoteConfirmed, recording.NoteEdited}},
			},
			Sorts: []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		}
		if err := eachVoicePage(ctx, b.exec, query, func(rows []runtimeext.Record) error {
			for _, row := range rows {
				if row.Fields[recording.FieldStatus] == recording.NoteDraft && row.Fields[recording.FieldDraftOrigin] == recording.NoteModelDraft {
					prior = append(prior, row)
					continue
				}
				delete(wanted, noteKeyForRow(row, object))
			}
			return nil
		}); err != nil {
			return nil, nil, err
		}
	}
	remaining := make([]recording.BoundNoteDraft, 0, len(wanted))
	for _, draft := range drafts {
		key := draft.Key()
		if wanted[key] {
			remaining = append(remaining, draft)
			delete(wanted, key)
		}
	}
	return prior, remaining, nil
}

func noteKeyForRow(row runtimeext.Record, object string) recording.NoteDraftKey {
	text, _ := row.Fields[recording.FieldText].(string)
	kind, _ := row.Fields[recording.FieldNoteKind].(string)
	assignee, _ := row.Fields[recording.FieldAssignee].(string)
	if object == recording.ActionItemObject {
		kind = string(recording.NoteTask)
	}
	return recording.NewNoteDraftKey(recording.NoteKind(kind), text, assignee)
}

func (b noteGenerationBinding) replaceNoteDrafts(ctx context.Context, model string, attempt int64, prior []runtimeext.Record, drafts []recording.BoundNoteDraft) error {
	for _, row := range prior {
		revision := recordInteger(row.Fields[recording.FieldRevision])
		fields := map[string]any{recording.FieldStatus: recording.NoteRemoved, recording.FieldRevision: revision + 1,
			recording.FieldText: nil, recording.FieldSourceFragments: nil}
		if row.ObjectKey == recording.ActionItemObject {
			setNoteTaskFields(fields, "", 0)
		}
		result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationConditionalUpdate, ObjectKey: row.ObjectKey, RecordID: row.ID, Fields: fields,
			Predicates: []runtimeext.Predicate{{Field: recording.FieldRevision, Operator: "eq", Value: revision, ErrorCode: recording.CodeNoteConflict}},
		})
		if err != nil {
			return err
		}
		if !result.Applied {
			return recording.ErrNoteConflict
		}
	}
	for _, draft := range drafts {
		if _, err := b.createNoteDraft(ctx, draft.Input, draft.Evidence, model, attempt); err != nil {
			return err
		}
	}
	return nil
}
