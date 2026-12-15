package recording

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func NoteHandlers() ([]runtimeext.BusinessHandler, error) {
	draft, err := runtimeext.NewTypedBusinessHandler(noteDescriptor[recording.NoteDraftRequest](
		recording.DraftNoteEntry, "添加笔记草稿", recording.NoteDraftAudit, []string{runtimeext.ObjectCapabilityCreate}, true,
	), func(exec runtimeext.ActionExecution) (*noteBinding, error) {
		return &noteBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *noteBinding, request recording.NoteDraftRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		return noteResult(usecase.DraftNoteEntry(ctx, caps, request.Draft))
	})
	if err != nil {
		return nil, err
	}
	change := []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}
	review, err := runtimeext.NewTypedBusinessHandler(noteDescriptor[recording.NoteReviewRequest](
		recording.ReviewNoteEntry, "确认或修改笔记条目", recording.NoteReviewAudit, change, true,
	), func(exec runtimeext.ActionExecution) (*noteBinding, error) {
		return &noteBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *noteBinding, request recording.NoteReviewRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		return noteResult(usecase.ReviewNoteEntry(ctx, caps, request.Review))
	})
	if err != nil {
		return nil, err
	}
	remove, err := runtimeext.NewTypedBusinessHandler(noteDescriptor[recording.NoteRemoveRequest](
		recording.RemoveNoteEntry, "删除笔记条目", recording.NoteRemovalAudit, change, false,
	), func(exec runtimeext.ActionExecution) (*noteBinding, error) {
		return &noteBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *noteBinding, request recording.NoteRemoveRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		return noteResult(usecase.RemoveNoteEntry(ctx, caps, request.Removal))
	})
	if err != nil {
		return nil, err
	}
	return []runtimeext.BusinessHandler{draft, review, remove}, nil
}

func noteDescriptor[Input any](action, label, audit string, entryOps []string, evidence bool) runtimeext.HandlerDescriptor {
	capabilities := []runtimeext.ActionObjectCapability{
		{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
		{ObjectKey: recording.RecordingSummaryObject, Operations: entryOps},
		{ObjectKey: recording.ActionItemObject, Operations: entryOps},
	}
	if evidence {
		capabilities = append(capabilities,
			runtimeext.ActionObjectCapability{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityExists}},
			runtimeext.ActionObjectCapability{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			runtimeext.ActionObjectCapability{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
		)
	}
	return runtimeext.HandlerDescriptor{
		ActionKey: action, ObjectKey: recording.ObjectKey, Label: label, Kind: runtimeext.HandlerKindObjectOperation,
		AuditEvent: audit, HandlerRevision: recording.NoteRevision, RiskLevel: runtimeext.HandlerRiskLow,
		InputType: runtimeext.TypeIdentity[Input](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields:      runtimeext.TypedPayloadFields[Input](),
		OutputFields:       runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: capabilities,
	}
}

func noteResult(result recording.IdentifiedRecord, err error) (recording.IdentifiedRecord, error) {
	switch {
	case errors.Is(err, recording.ErrNoteInvalid):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeNoteInvalid, Message: err.Error()}
	case errors.Is(err, recording.ErrNoteConflict):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeNoteConflict, Message: err.Error()}
	case errors.Is(err, recording.ErrNoteSource):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeNoteSource, Message: err.Error()}
	case errors.Is(err, recording.ErrNoteAssignee):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeNoteAssignee, Message: err.Error()}
	}
	return result, err
}

type noteBinding struct {
	exec        runtimeext.ActionExecution
	recordingID string
}

func (b noteBinding) LockNote(ctx context.Context) error {
	if !recording.ValidReference(b.recordingID) {
		return recording.ErrNoteInvalid
	}
	parent, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, b.recordingID, runtimeext.QueryGetForUpdate)
	if err == nil && parent.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.ErrNoteSource
	}
	return err
}

func (b noteBinding) NoteEvidence(ctx context.Context, segmentID string) (recording.NoteEvidence, error) {
	recordingID := b.recordingID
	row, err := getAnalysisRecord(ctx, b.exec, recording.TranscriptSegmentObject, segmentID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.NoteEvidence{}, err
	}
	if row.Fields[recording.FieldRecording] != recordingID || row.Fields[recording.FieldSuperseded] == true {
		return recording.NoteEvidence{}, recording.ErrNoteSource
	}
	text, _ := row.Fields[recording.FieldText].(string)
	speaker, _ := row.Fields[recording.FieldSpeakerLabel].(string)
	evidence := recording.NoteEvidence{
		SegmentID: segmentID, TextSHA: recording.TranscriptTextSHA(text), Speaker: speaker,
		StartMS: recordInteger(row.Fields[recording.FieldStartMS]), EndMS: recordInteger(row.Fields[recording.FieldEndMS]),
	}
	if speaker == "" {
		return evidence, nil
	}
	assignment, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: recordingID},
			{Field: recording.FieldSpeakerLabel, Operator: "eq", Value: speaker},
		},
		Projection: []string{recording.FieldContact},
	})
	if err == nil && len(assignment.Records) == 1 {
		evidence.ContactID, _ = assignment.Records[0].Fields[recording.FieldContact].(string)
	}
	return evidence, err
}

func (b noteBinding) RequireNoteAssignee(ctx context.Context, contactID string) error {
	if contactID == "" {
		return nil
	}
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, contactID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return err
	}
	if contact.Fields[recording.FieldStatus] != recording.ContactActive {
		return recording.ErrNoteAssignee
	}
	recordingID := b.recordingID
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: 100,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: recordingID},
			{Field: recording.FieldContact, Operator: "eq", Value: contactID},
		},
		Sorts:      []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldSpeakerLabel},
	}
	found := false
	err = eachVoicePage(ctx, b.exec, query, func(rows []runtimeext.Record) error {
		if found || len(rows) == 0 {
			return nil
		}
		labels := make([]any, 0, len(rows))
		for _, row := range rows {
			labels = append(labels, row.Fields[recording.FieldSpeakerLabel])
		}
		speech, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
			Operation: runtimeext.QueryExists, ObjectKey: recording.TranscriptSegmentObject,
			Filters: []runtimeext.Filter{
				{Field: recording.FieldRecording, Operator: "eq", Value: recordingID},
				{Field: recording.FieldSpeakerLabel, Operator: "in", Values: labels},
				{Field: recording.FieldSuperseded, Operator: "eq", Value: false},
			},
		})
		found = speech.Exists
		return err
	})
	if err == nil && !found {
		return recording.ErrNoteAssignee
	}
	return err
}

func (b noteBinding) LockNoteEntry(ctx context.Context, kind recording.NoteKind, id string) (recording.NoteEntry, error) {
	row, err := getAnalysisRecord(ctx, b.exec, noteObject(kind), id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.NoteEntry{}, err
	}
	if row.Fields[recording.FieldRecording] != b.recordingID ||
		(kind != recording.NoteTask && row.Fields[recording.FieldNoteKind] != string(kind)) {
		return recording.NoteEntry{}, recording.ErrNoteConflict
	}
	status, _ := row.Fields[recording.FieldStatus].(string)
	segment, _ := row.Fields[recording.FieldSegment].(string)
	speaker, _ := row.Fields[recording.FieldSourceSpeaker].(string)
	contact, _ := row.Fields[recording.FieldSourceContact].(string)
	hash, _ := row.Fields[recording.FieldSourceTextSHA].(string)
	citation, _ := row.Fields[recording.FieldSourceFragments].(string)
	return recording.NoteEntry{ID: id, Kind: kind, Status: status, Revision: recordInteger(row.Fields[recording.FieldRevision]),
		Evidence: recording.NoteEvidence{SegmentID: segment, TextSHA: hash, Speaker: speaker, ContactID: contact}, Citation: citation}, nil
}

func (b noteBinding) WriteNoteDraft(ctx context.Context, input recording.NoteDraftInput, source recording.NoteEvidence) (recording.IdentifiedRecord, error) {
	if err := b.stageNote(ctx); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	return b.createNoteDraft(ctx, input, source, "", 0)
}

func (b noteBinding) createNoteDraft(ctx context.Context, input recording.NoteDraftInput, source recording.NoteEvidence, model string, attempt int64) (recording.IdentifiedRecord, error) {
	fields := map[string]any{
		recording.FieldRecording: b.recordingID, recording.FieldSegment: source.SegmentID,
		recording.FieldText: input.Text, recording.FieldSourceTextSHA: source.TextSHA, recording.FieldSourceSpeaker: source.Speaker,
		recording.FieldStartMS: source.StartMS, recording.FieldEndMS: source.EndMS,
	}
	if source.ContactID != "" {
		contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, source.ContactID, runtimeext.QueryGetForUpdate)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
		if contact.Fields[recording.FieldStatus] != string(recording.Deleting) {
			fields[recording.FieldSourceContact] = source.ContactID
		}
	}
	if model != "" {
		fields[recording.FieldDraftOrigin] = recording.NoteModelDraft
		fields[recording.FieldDraftModel] = model
		fields[recording.FieldDraftGenerationAttempt] = attempt
	}
	if len(source.Following) > 0 {
		data, err := json.Marshal(source.Following)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
		fields[recording.FieldSourceFragments] = string(data)
		fields[recording.FieldEndMS] = source.Following[len(source.Following)-1].EndMS
	}
	if input.Kind == recording.NoteTask {
		if input.AssigneeID != "" {
			contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, input.AssigneeID, runtimeext.QueryGetForUpdate)
			if err != nil {
				return recording.IdentifiedRecord{}, err
			}
			if contact.Fields[recording.FieldStatus] == string(recording.Deleting) {
				input.AssigneeID = ""
			}
		}
		setNoteTaskFields(fields, input.AssigneeID, input.DueAt)
	} else {
		fields[recording.FieldNoteKind] = string(input.Kind)
	}
	row, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: noteObject(input.Kind), Fields: fields,
	})
	return recording.IdentifiedRecord{ID: row.Record.ID}, err
}

func (b noteBinding) WriteNoteReview(ctx context.Context, entry recording.NoteEntry, input recording.NoteReviewInput) error {
	fields := map[string]any{recording.FieldText: input.Text, recording.FieldStatus: entry.ReviewedStatus()}
	if entry.Kind == recording.NoteTask {
		setNoteTaskFields(fields, input.AssigneeID, input.DueAt)
	}
	return b.writeNoteEntry(ctx, entry, fields)
}

func (b noteBinding) RemoveNoteEntry(ctx context.Context, entry recording.NoteEntry) error {
	fields := map[string]any{recording.FieldText: nil, recording.FieldSourceFragments: nil, recording.FieldStatus: recording.NoteRemoved}
	if entry.Kind == recording.NoteTask {
		setNoteTaskFields(fields, "", 0)
	}
	return b.writeNoteEntry(ctx, entry, fields)
}

func (b noteBinding) writeNoteEntry(ctx context.Context, entry recording.NoteEntry, fields map[string]any) error {
	if err := b.stageNote(ctx); err != nil {
		return err
	}
	fields[recording.FieldRevision] = entry.Revision + 1
	result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: noteObject(entry.Kind), RecordID: entry.ID, Fields: fields,
		Predicates: []runtimeext.Predicate{{Field: recording.FieldRevision, Operator: "eq", Value: entry.Revision, ErrorCode: recording.CodeNoteConflict}},
	})
	if err == nil && !result.Applied {
		return recording.ErrNoteConflict
	}
	return err
}

func (b noteBinding) stageNote(ctx context.Context) error {
	applied, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.ObjectKey, RecordID: b.recordingID,
		Fields:     map[string]any{recording.FieldStatus: string(recording.Succeeded)},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded), ErrorCode: recording.CodeNoteSource}},
	})
	if err == nil && !applied.Applied {
		return recording.ErrNoteSource
	}
	return err
}

func setNoteTaskFields(fields map[string]any, assignee string, dueAt int64) {
	fields[recording.FieldAssignee] = nil
	fields[recording.FieldDueAt] = nil
	if assignee != "" {
		fields[recording.FieldAssignee] = assignee
	}
	if dueAt != 0 {
		fields[recording.FieldDueAt] = runtimeInstant(dueAt)
	}
}

func noteObject(kind recording.NoteKind) string {
	if kind == recording.NoteTask {
		return recording.ActionItemObject
	}
	return recording.RecordingSummaryObject
}
