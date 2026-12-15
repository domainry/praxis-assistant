package recording

import (
	"context"
	"errors"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func RetryAnalysisHandler(worker string) (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.RetryAnalysis, ObjectKey: recording.ObjectKey, Label: "继续录音转录",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskLow,
		AuditEvent: recording.RetryAnalysisAudit, HandlerRevision: recording.RetryAnalysisRevision,
		InputType: runtimeext.TypeIdentity[recording.RetryAnalysisRequest](), OutputType: runtimeext.TypeIdentity[recording.AnalysisOutcome](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.RetryAnalysisRequest](),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		OutputFields:     runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldStatus, Type: "text", Required: true}),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.JobObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate}},
		},
	}, func(exec runtimeext.ActionExecution) (*retryAnalysisBinding, error) {
		return &retryAnalysisBinding{exec: exec}, nil
	}, func(ctx context.Context, caps *retryAnalysisBinding, request recording.RetryAnalysisRequest) (recording.AnalysisOutcome, error) {
		if !recording.ValidReference(request.RecordingID) {
			return recording.AnalysisOutcome{}, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest,
				Code: recording.CodeInvalidInput, Message: "录音编号无效。"}
		}
		caps.recordingID = request.RecordingID
		result, err := usecase.RetryAnalysis(ctx, caps, request, worker, time.Now())
		if errors.Is(err, recording.ErrAnalysisNotRetryable) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeAnalysisNotRetryable, Message: err.Error()}
		}
		return result, err
	})
}

type retryAnalysisBinding struct {
	exec        runtimeext.ActionExecution
	recordingID string
	jobID       string
}

func (b *retryAnalysisBinding) LoadState(ctx context.Context) (recording.AnalysisState, error) {
	id := b.recordingID
	item, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.AnalysisState{}, err
	}
	jobs, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.JobObject, Limit: 1,
		Filters: []runtimeext.Filter{{Field: recording.FieldRecording, Operator: "eq", Value: id}},
	})
	if err != nil {
		return recording.AnalysisState{}, err
	}
	if len(jobs.Records) != 1 {
		return recording.AnalysisState{}, invalidAnalysis()
	}
	job := jobs.Records[0]
	value, _ := item.Fields[recording.FieldStatus].(string)
	status, valid := recording.ParseStatus(value)
	attempt := recordInteger(item.Fields[recording.FieldAttempts])
	if !valid || job.Fields[recording.FieldStatus] != value || recordInteger(job.Fields[recording.FieldAttempts]) != attempt {
		return recording.AnalysisState{}, invalidAnalysis()
	}
	b.jobID = job.ID
	worker, _ := item.Fields[recording.FieldAnalysisWorker].(string)
	timestamp, _ := item.Fields[recording.FieldAnalysisUpdatedAt].(string)
	updated, _ := time.Parse(time.RFC3339Nano, timestamp)
	return recording.AnalysisState{Status: status, Attempt: attempt, Worker: worker, UpdatedAt: updated}, nil
}

func (b *retryAnalysisBinding) QueueRetry(ctx context.Context, state recording.AnalysisState) error {
	id := b.recordingID
	if err := updateAnalysisState(ctx, b.exec, id, b.jobID, state, "", ""); err != nil {
		return err
	}
	return queueAnalysisWindow(ctx, b.exec, id, recording.AnalysisRequest{JobID: b.jobID, Attempt: state.Attempt, Begin: true})
}
