package recording

import (
	"context"
	"errors"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func EditTranscriptLayoutHandler() (runtimeext.BusinessHandler, error) {
	descriptor := runtimeext.HandlerDescriptor{
		ActionKey: recording.EditTranscriptLayout, ObjectKey: recording.ObjectKey, Label: "合并或拆分转录片段",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.EditTranscriptLayoutAudit, HandlerRevision: recording.EditTranscriptLayoutRevision,
		InputType: runtimeext.TypeIdentity[recording.TranscriptLayoutRequest](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.TranscriptLayoutRequest](),
		OutputFields:  runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.TranscriptObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCount, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.TranscriptSegmentOrigin, Operations: []string{runtimeext.ObjectCapabilityCreate}},
		},
	}
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (*transcriptLayoutBinding, error) {
		return &transcriptLayoutBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *transcriptLayoutBinding, request recording.TranscriptLayoutRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		result, err := usecase.EditTranscriptLayout(ctx, caps, request.Edit)
		if errors.Is(err, recording.ErrTranscriptLayoutInvalid) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeTranscriptLayoutInvalid, Message: err.Error()}
		}
		return result, transcriptStateError(err)
	})
}

func transcriptStateError(err error) error {
	switch {
	case errors.Is(err, recording.ErrTranscriptLayoutConflict):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeTranscriptLayoutConflict, Message: err.Error()}
	case errors.Is(err, recording.ErrTranscriptEditPending):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeTranscriptEditPending, Message: err.Error()}
	case errors.Is(err, recording.ErrTranscriptSegmentGone):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorNotFound, Code: recording.CodeTranscriptSegmentGone, Message: err.Error()}
	default:
		return err
	}
}

type transcriptLayoutBinding struct {
	exec        runtimeext.ActionExecution
	recordingID string
}

func (binding transcriptLayoutBinding) LockTranscriptLayout(ctx context.Context) error {
	if !recording.ValidReference(binding.recordingID) {
		return recording.ErrTranscriptLayoutInvalid
	}
	item, err := getAnalysisRecord(ctx, binding.exec, recording.ObjectKey, binding.recordingID, runtimeext.QueryGetForUpdate)
	if err == nil && item.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.ErrTranscriptEditPending
	}
	return err
}

func (binding transcriptLayoutBinding) LoadLayoutSegment(ctx context.Context, id string) (recording.LayoutSegment, error) {
	result, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{Operation: runtimeext.QueryGetForUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: id})
	if err != nil {
		return recording.LayoutSegment{}, err
	}
	if len(result.Records) != 1 || result.Records[0].ID != id || result.Records[0].Fields[recording.FieldRecording] != binding.recordingID {
		return recording.LayoutSegment{}, recording.ErrTranscriptSegmentGone
	}
	record := result.Records[0]
	transcript, _ := record.Fields[recording.FieldTranscript].(string)
	text, _ := record.Fields[recording.FieldText].(string)
	speaker, _ := record.Fields[recording.FieldSpeakerLabel].(string)
	superseded, _ := record.Fields[recording.FieldSuperseded].(bool)
	return recording.LayoutSegment{
		ID: id, TranscriptID: transcript, Text: text, Speaker: speaker, Superseded: superseded,
		StartMS: recordInteger(record.Fields[recording.FieldStartMS]), EndMS: recordInteger(record.Fields[recording.FieldEndMS]),
	}, nil
}

func (binding transcriptLayoutBinding) activeSegmentFilters() []runtimeext.Filter {
	return []runtimeext.Filter{
		{Field: recording.FieldRecording, Operator: "eq", Value: binding.recordingID},
		{Field: recording.FieldSuperseded, Operator: "eq", Value: false},
	}
}

func (binding transcriptLayoutBinding) RequireSplitCapacity(ctx context.Context) error {
	result, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{Operation: runtimeext.QueryCount,
		ObjectKey: recording.TranscriptSegmentObject, Filters: binding.activeSegmentFilters(),
	})
	if err == nil && result.Count >= recording.MaxTranscriptSegments {
		return recording.ErrTranscriptLayoutInvalid
	}
	return err
}

func (binding transcriptLayoutBinding) RequireNextSegment(ctx context.Context, left recording.LayoutSegment, nextID string) error {
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.TranscriptSegmentObject, Limit: 20,
		Filters: append(binding.activeSegmentFilters(),
			runtimeext.Filter{Field: recording.FieldStartMS, Operator: "gte", Value: left.StartMS}),
		Sorts: []runtimeext.Sort{
			{Field: recording.FieldStartMS, Direction: "asc"}, {Field: recording.FieldEndMS, Direction: "asc"}, {Field: recording.FieldID, Direction: "asc"},
		},
		Projection: []string{recording.FieldStartMS},
	}
	seenLeft := false
	for {
		page, err := binding.exec.QueryRecords(ctx, query)
		if err != nil {
			return err
		}
		for _, item := range page.Records {
			if seenLeft {
				if item.ID == nextID {
					return nil
				}
				return recording.ErrTranscriptLayoutConflict
			}
			seenLeft = item.ID == left.ID
		}
		if page.NextCursor == "" || page.NextCursor == query.Cursor {
			return recording.ErrTranscriptLayoutConflict
		}
		query.Cursor = page.NextCursor
	}
}

func (binding transcriptLayoutBinding) SaveLayout(ctx context.Context, original, revised []recording.LayoutSegment) (recording.IdentifiedRecord, error) {
	id := binding.recordingID
	parent, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.ObjectKey, RecordID: id,
		Fields:     map[string]any{recording.FieldStatus: string(recording.Succeeded)},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded), ErrorCode: recording.CodeTranscriptEditPending}},
	})
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if !parent.Applied {
		return recording.IdentifiedRecord{}, recording.ErrTranscriptEditPending
	}
	var first string
	for _, segment := range revised {
		created, err := binding.createLayoutSegment(ctx, id, segment, original)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
		if first == "" {
			first = created
		}
	}
	for _, source := range original {
		updated, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: source.ID,
			Fields:     map[string]any{recording.FieldSuperseded: true},
			Predicates: []runtimeext.Predicate{{Field: recording.FieldSuperseded, Operator: "eq", Value: false, ErrorCode: recording.CodeTranscriptLayoutConflict}},
		})
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
		if !updated.Applied {
			return recording.IdentifiedRecord{}, recording.ErrTranscriptLayoutConflict
		}
	}
	return recording.IdentifiedRecord{ID: first}, nil
}

func (binding transcriptLayoutBinding) createLayoutSegment(ctx context.Context, recordingID string, segment recording.LayoutSegment, sources []recording.LayoutSegment) (string, error) {
	// Derived segments' restore baseline is the text and speaker at the edit.
	// Their model evidence stays in the unchanged source segments.
	fields := map[string]any{
		recording.FieldRecording: recordingID, recording.FieldTranscript: segment.TranscriptID,
		recording.FieldStartMS: segment.StartMS, recording.FieldEndMS: segment.EndMS, recording.FieldDerived: true,
		recording.FieldText: segment.Text, recording.FieldModelText: segment.Text,
	}
	if segment.Speaker != "" {
		fields[recording.FieldSpeakerLabel] = segment.Speaker
		fields[recording.FieldOriginalSpeakerLabel] = segment.Speaker
	}
	result, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.TranscriptSegmentObject, Fields: fields,
	})
	if err != nil {
		return "", err
	}
	for _, source := range sources {
		if _, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationCreate, ObjectKey: recording.TranscriptSegmentOrigin,
			Fields: map[string]any{recording.FieldRecording: recordingID, recording.FieldSegment: result.Record.ID, recording.FieldSourceSegment: source.ID},
		}); err != nil {
			return "", err
		}
	}
	return result.Record.ID, nil
}
