package recording

import (
	"context"
	"errors"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func PersonMemoryHandlers() ([]runtimeext.BusinessHandler, error) {
	source := []runtimeext.ActionObjectCapability{
		{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
		{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
		{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList}},
		{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
	}
	create, err := runtimeext.NewTypedBusinessHandler(personMemoryDescriptor[recording.PersonMemoryCreate](
		recording.CreatePersonMemory, "确认人物记忆", recording.MemoryCreatedAudit, runtimeext.HandlerKindObjectOperation,
		append(append([]runtimeext.ActionObjectCapability{}, source...),
			runtimeext.ActionObjectCapability{ObjectKey: recording.PersonMemoryObject, Operations: []string{runtimeext.ObjectCapabilityCreate}},
			runtimeext.ActionObjectCapability{ObjectKey: recording.MemoryEvidenceObject, Operations: []string{runtimeext.ObjectCapabilityCreate}}),
	), func(exec runtimeext.ActionExecution) (usecase.CreatePersonMemoryCapabilities, error) {
		return personMemoryBinding{exec: exec}, nil
	}, func(ctx context.Context, caps usecase.CreatePersonMemoryCapabilities, input recording.PersonMemoryCreate) (recording.IdentifiedRecord, error) {
		return personMemoryResult(usecase.CreatePersonMemory(ctx, caps, input))
	})
	if err != nil {
		return nil, err
	}
	mutate := runtimeext.ActionObjectCapability{ObjectKey: recording.PersonMemoryObject,
		Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}}
	// A scoped object operation persists the explicit ID without the memory snapshot.
	edit, err := runtimeext.NewTypedBusinessHandler(personMemoryDescriptor[recording.PersonMemoryEdit](
		recording.EditPersonMemory, "修改人物记忆", recording.MemoryEditedAudit, runtimeext.HandlerKindObjectOperation,
		append(source, mutate, runtimeext.ActionObjectCapability{ObjectKey: recording.MemoryEvidenceObject, Operations: []string{runtimeext.ObjectCapabilityList}}),
	), func(exec runtimeext.ActionExecution) (usecase.EditPersonMemoryCapabilities, error) {
		return personMemoryBinding{exec: exec}, nil
	}, func(ctx context.Context, caps usecase.EditPersonMemoryCapabilities, input recording.PersonMemoryEdit) (recording.IdentifiedRecord, error) {
		return personMemoryResult(usecase.EditPersonMemory(ctx, caps, input))
	})
	if err != nil {
		return nil, err
	}
	remove, err := runtimeext.NewTypedBusinessHandler(personMemoryDescriptor[recording.PersonMemoryRemove](
		recording.RemovePersonMemory, "删除人物记忆", recording.MemoryRemovedAudit, runtimeext.HandlerKindObjectOperation,
		[]runtimeext.ActionObjectCapability{mutate},
	), func(exec runtimeext.ActionExecution) (usecase.RemovePersonMemoryCapabilities, error) {
		return personMemoryBinding{exec: exec}, nil
	}, func(ctx context.Context, caps usecase.RemovePersonMemoryCapabilities, input recording.PersonMemoryRemove) (recording.IdentifiedRecord, error) {
		return personMemoryResult(usecase.RemovePersonMemory(ctx, caps, input))
	})
	if err != nil {
		return nil, err
	}
	return []runtimeext.BusinessHandler{create, edit, remove}, nil
}

func personMemoryDescriptor[Input any](action, label, audit, kind string, capabilities []runtimeext.ActionObjectCapability) runtimeext.HandlerDescriptor {
	return runtimeext.HandlerDescriptor{
		ActionKey: action, ObjectKey: recording.PersonMemoryObject, Label: label, Kind: kind,
		AuditEvent: audit, HandlerRevision: recording.MemoryRevision, RiskLevel: runtimeext.HandlerRiskLow,
		InputType: runtimeext.TypeIdentity[Input](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields:      runtimeext.TypedPayloadFields[Input](),
		OutputFields:       runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: capabilities,
	}
}

func personMemoryResult(result recording.IdentifiedRecord, err error) (recording.IdentifiedRecord, error) {
	switch {
	case errors.Is(err, recording.ErrMemoryInvalid):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeMemoryInvalid, Message: err.Error()}
	case errors.Is(err, recording.ErrMemoryConflict):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeMemoryConflict, Message: err.Error()}
	case errors.Is(err, recording.ErrMemorySource):
		err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeMemorySource, Message: err.Error()}
	}
	return result, err
}

type personMemoryBinding struct{ exec runtimeext.ActionExecution }

func (b personMemoryBinding) LockMemorySource(ctx context.Context, recordingID, segmentID string) (recording.MemorySource, error) {
	parent, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, recordingID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.MemorySource{}, err
	}
	if parent.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.MemorySource{}, recording.ErrMemorySource
	}
	segment, err := getAnalysisRecord(ctx, b.exec, recording.TranscriptSegmentObject, segmentID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.MemorySource{}, err
	}
	label, _ := segment.Fields[recording.FieldSpeakerLabel].(string)
	if segment.Fields[recording.FieldRecording] != recordingID || segment.Fields[recording.FieldSuperseded] == true || label == "" {
		return recording.MemorySource{}, recording.ErrMemorySource
	}
	assignments, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: recordingID},
			{Field: recording.FieldSpeakerLabel, Operator: "eq", Value: label},
		},
		Projection: []string{recording.FieldContact, recording.FieldRevision},
	})
	if err != nil {
		return recording.MemorySource{}, err
	}
	if len(assignments.Records) != 1 {
		return recording.MemorySource{}, recording.ErrMemorySource
	}
	assignment := assignments.Records[0]
	contactID, _ := assignment.Fields[recording.FieldContact].(string)
	if contactID == "" {
		return recording.MemorySource{}, recording.ErrMemorySource
	}
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, contactID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.MemorySource{}, err
	}
	if contact.Fields[recording.FieldStatus] != recording.ContactActive {
		return recording.MemorySource{}, recording.ErrMemorySource
	}
	text, _ := segment.Fields[recording.FieldText].(string)
	return recording.MemorySource{
		RecordingID: recordingID, SegmentID: segmentID, ContactID: contactID, AssignmentID: assignment.ID,
		StartMS: recordInteger(segment.Fields[recording.FieldStartMS]), EndMS: recordInteger(segment.Fields[recording.FieldEndMS]),
		TextSHA: recording.TranscriptTextSHA(text), AssignmentRevision: recordInteger(assignment.Fields[recording.FieldRevision]),
	}, nil
}

func (b personMemoryBinding) WriteNewPersonMemory(ctx context.Context, source recording.MemorySource, content string) (recording.IdentifiedRecord, error) {
	saved, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.PersonMemoryObject,
		Fields: map[string]any{
			recording.FieldContact: source.ContactID, recording.FieldMemoryContent: content,
			recording.FieldStatus:      recording.MemoryConfirmed,
			recording.FieldConfirmedAt: runtimeInstant(time.Now().UnixMilli()),
		},
	})
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	_, err = b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.MemoryEvidenceObject,
		Fields: map[string]any{
			recording.FieldMemory: saved.Record.ID, recording.FieldRecording: source.RecordingID,
			recording.FieldSegment: source.SegmentID, recording.FieldAssignment: source.AssignmentID,
			recording.FieldSourceTextSHA: source.TextSHA, recording.FieldStartMS: source.StartMS, recording.FieldEndMS: source.EndMS,
		},
	})
	return recording.IdentifiedRecord{ID: saved.Record.ID}, err
}

func (b personMemoryBinding) LockPersonMemory(ctx context.Context, memoryID string) (recording.PersonMemory, error) {
	row, err := getAnalysisRecord(ctx, b.exec, recording.PersonMemoryObject, memoryID, runtimeext.QueryGetForUpdate)
	contact, _ := row.Fields[recording.FieldContact].(string)
	status, _ := row.Fields[recording.FieldStatus].(string)
	return recording.PersonMemory{ID: row.ID, ContactID: contact, Status: status, Revision: recordInteger(row.Fields[recording.FieldRevision])}, err
}

func (b personMemoryBinding) MemoryEvidence(ctx context.Context, memory recording.PersonMemory) (recording.MemorySource, error) {
	rows, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.MemoryEvidenceObject, Limit: 1,
		Filters: []runtimeext.Filter{{Field: recording.FieldMemory, Operator: "eq", Value: memory.ID}},
	})
	if err != nil {
		return recording.MemorySource{}, err
	}
	if len(rows.Records) != 1 {
		return recording.MemorySource{}, recording.ErrMemorySource
	}
	fields := rows.Records[0].Fields
	parent, _ := fields[recording.FieldRecording].(string)
	segment, _ := fields[recording.FieldSegment].(string)
	assignment, _ := fields[recording.FieldAssignment].(string)
	textSHA, _ := fields[recording.FieldSourceTextSHA].(string)
	return recording.MemorySource{
		RecordingID: parent, SegmentID: segment, ContactID: memory.ContactID, AssignmentID: assignment, TextSHA: textSHA,
		StartMS: recordInteger(fields[recording.FieldStartMS]), EndMS: recordInteger(fields[recording.FieldEndMS]),
	}, nil
}

func (b personMemoryBinding) UpdatePersonMemory(ctx context.Context, memory recording.PersonMemory, content string) error {
	return b.writePersonMemory(ctx, memory, recording.MemoryEdited, content)
}

func (b personMemoryBinding) RemovePersonMemory(ctx context.Context, memory recording.PersonMemory) error {
	return b.writePersonMemory(ctx, memory, recording.MemoryRemoved, nil)
}

func (b personMemoryBinding) writePersonMemory(ctx context.Context, memory recording.PersonMemory, status string, content any) error {
	result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.PersonMemoryObject, RecordID: memory.ID,
		Fields: map[string]any{
			recording.FieldStatus: status, recording.FieldRevision: memory.Revision + 1, recording.FieldMemoryContent: content,
		},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldRevision, Operator: "eq", Value: memory.Revision,
			ErrorCode: recording.CodeMemoryConflict}},
	})
	if err == nil && !result.Applied {
		return recording.ErrMemoryConflict
	}
	return err
}
