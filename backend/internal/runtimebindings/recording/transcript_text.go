package recording

import (
	"context"
	"errors"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func EditTranscriptTextHandler() (runtimeext.BusinessHandler, error) {
	descriptor := runtimeext.HandlerDescriptor{
		ActionKey: recording.EditTranscriptText, ObjectKey: recording.ObjectKey, Label: "修正转录文案",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.EditTranscriptTextAudit, HandlerRevision: recording.EditTranscriptTextRevision,
		InputType: runtimeext.TypeIdentity[recording.TranscriptTextRequest](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.TranscriptTextRequest](),
		OutputFields:  runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
		},
	}
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (*transcriptTextBinding, error) {
		return &transcriptTextBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *transcriptTextBinding, request recording.TranscriptTextRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		output, err := usecase.EditTranscriptText(ctx, caps, request.Edit)
		switch {
		case errors.Is(err, recording.ErrTranscriptTextInvalid):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeTranscriptTextInvalid, Message: err.Error()}
		case errors.Is(err, recording.ErrTranscriptTextConflict):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeTranscriptTextConflict, Message: err.Error()}
		}
		return output, transcriptStateError(err)
	})
}

type transcriptTextBinding struct {
	exec        runtimeext.ActionExecution
	recordingID string
}

func (binding transcriptTextBinding) LockTranscriptText(ctx context.Context, segmentID string) (recording.SegmentText, error) {
	recordingID := binding.recordingID
	if !recording.ValidReference(binding.recordingID) {
		return recording.SegmentText{}, recording.ErrTranscriptTextInvalid
	}
	item, err := getAnalysisRecord(ctx, binding.exec, recording.ObjectKey, recordingID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.SegmentText{}, err
	}
	if item.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.SegmentText{}, recording.ErrTranscriptEditPending
	}
	result, err := binding.exec.QueryRecords(ctx, runtimeext.RecordQuery{Operation: runtimeext.QueryGetForUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: segmentID})
	if err != nil {
		return recording.SegmentText{}, err
	}
	if len(result.Records) != 1 || result.Records[0].ID != segmentID || result.Records[0].Fields[recording.FieldRecording] != recordingID {
		return recording.SegmentText{}, recording.ErrTranscriptSegmentGone
	}
	segment := result.Records[0]
	if segment.Fields[recording.FieldSuperseded] == true {
		return recording.SegmentText{}, recording.ErrTranscriptLayoutConflict
	}
	current, _ := segment.Fields[recording.FieldText].(string)
	original, _ := segment.Fields[recording.FieldModelText].(string)
	return recording.SegmentText{Current: current, Original: original}, nil
}

func (binding transcriptTextBinding) WriteTranscriptText(ctx context.Context, segmentID, before, text string) error {
	// Runtime authorizes a write to the produced segment through the recording
	// mutation in this transaction. The recording retains its completed state.
	parent, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.ObjectKey, RecordID: binding.recordingID,
		Fields:     map[string]any{recording.FieldStatus: string(recording.Succeeded)},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded), ErrorCode: recording.CodeTranscriptEditPending}},
	})
	if err != nil {
		return err
	}
	if !parent.Applied {
		return recording.ErrTranscriptEditPending
	}
	updated, err := binding.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.TranscriptSegmentObject, RecordID: segmentID,
		Fields:     map[string]any{recording.FieldText: text},
		Predicates: []runtimeext.Predicate{{Field: recording.FieldText, Operator: "eq", Value: before, ErrorCode: recording.CodeTranscriptTextConflict}},
	})
	if err == nil && !updated.Applied {
		return recording.ErrTranscriptTextConflict
	}
	return err
}
