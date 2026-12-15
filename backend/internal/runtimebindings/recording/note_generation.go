package recording

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/domainry/domainry-foundation/apperror"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

type NoteModelCall func(context.Context, string, recording.NoteGenerationJob, recording.NoteTranscriptInput, string) (recording.GeneratedNoteBatch, error)

func NoteGenerationHandlers(configured bool, call NoteModelCall, workerID string) ([]runtimeext.BusinessHandler, error) {
	queue, err := runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.GenerateNoteDrafts, ObjectKey: recording.ObjectKey, Label: "请求生成笔记草稿",
		Kind: runtimeext.HandlerKindObjectOperation, RiskLevel: runtimeext.HandlerRiskMedium,
		AuditEvent: recording.NoteQueueAudit, HandlerRevision: recording.NoteQueueRevision,
		InputType: runtimeext.TypeIdentity[recording.QueueNoteGenerationRequest](), OutputType: runtimeext.TypeIdentity[recording.NoteGenerationState](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.QueueNoteGenerationRequest](),
		OutputFields:     runtimeext.GeneratedActionOutputFields(noteGenerationOutput()...),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.NoteCheckpointObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityDelete}},
		},
	}, func(exec runtimeext.ActionExecution) (*noteGenerationBinding, error) {
		return &noteGenerationBinding{noteBinding: noteBinding{exec: exec}, worker: workerID}, nil
	}, func(ctx context.Context, caps *noteGenerationBinding, request recording.QueueNoteGenerationRequest) (recording.NoteGenerationState, error) {
		if !configured {
			return recording.NoteGenerationState{}, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorUnavailable,
				Code: recording.CodeNoteGenerationUnavailable, Message: recording.ErrNoteModelUnavailable.Error()}
		}
		caps.recordingID = request.RecordingID
		state, err := usecase.QueueNoteGeneration(ctx, caps, request.Generation, workerID)
		_, err = noteResult(recording.IdentifiedRecord{}, err)
		return state, err
	})
	if err != nil {
		return nil, err
	}
	draftOps := []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityConditionalUpdate}
	worker, err := runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.ProcessNoteDrafts, ObjectKey: recording.ObjectKey, Label: "后台生成笔记草稿",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskMedium, PermissionGrantMode: runtimeext.PermissionGrantInternal,
		AuditEvent: recording.NoteGeneratedAudit, HandlerRevision: recording.NoteGenerationRevision,
		InputType: runtimeext.TypeIdentity[recording.NoteGenerationJob](), OutputType: runtimeext.TypeIdentity[recording.NoteGenerationState](),
		PayloadFields:    runtimeext.TypedPayloadFields[recording.NoteGenerationJob](),
		OutputFields:     runtimeext.GeneratedActionOutputFields(noteGenerationOutput()...),
		FileCapabilities: []string{runtimeext.FileOperationRunJob},
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGetForUpdate}},
			{ObjectKey: recording.RecordingSummaryObject, Operations: draftOps},
			{ObjectKey: recording.ActionItemObject, Operations: draftOps},
			{ObjectKey: recording.NoteCheckpointObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityUpdate, runtimeext.ObjectCapabilityDelete}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.GenerateNoteDraftsCapabilities, error) {
		return noteGenerationBinding{noteBinding: noteBinding{exec: exec, recordingID: exec.Identity().RecordID}, call: call, worker: workerID}, nil
	}, usecase.GenerateNoteDrafts)
	if err != nil {
		return nil, err
	}
	return []runtimeext.BusinessHandler{queue, worker}, nil
}

func noteGenerationOutput() []runtimeext.GeneratedActionOutputField {
	return []runtimeext.GeneratedActionOutputField{
		{Key: recording.FieldStatus, Type: "text", Required: true},
		{Key: recording.FieldNoteRunAttempt, Type: "integer", Required: true},
		{Key: recording.FieldFailure, Type: "text"},
		{Key: recording.FieldNoteDraftCount, Type: "integer", Required: true},
		{Key: recording.FieldNoteCompletedBatches, Type: "integer", Required: true},
		{Key: recording.FieldNoteRunModelKey, Type: "text"},
	}
}

type noteGenerationBinding struct {
	noteBinding
	call   NoteModelCall
	worker string
}

func (b noteGenerationBinding) CurrentNoteGeneration(ctx context.Context) (recording.NoteGenerationState, error) {
	if !recording.ValidReference(b.recordingID) {
		return recording.NoteGenerationState{}, recording.ErrNoteInvalid
	}
	row, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, b.recordingID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.NoteGenerationState{}, err
	}
	if row.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.NoteGenerationState{}, recording.ErrNoteSource
	}
	return noteGenerationState(row), nil
}

func (b noteGenerationBinding) QueueNoteGeneration(ctx context.Context, job recording.NoteGenerationJob) error {
	id := b.recordingID
	if job.Batch == 0 {
		if err := b.clearNoteCheckpoint(ctx); err != nil {
			return err
		}
	}
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: id,
		Fields: map[string]any{
			recording.FieldNoteGenerationTemplate: job.Template,
			recording.FieldNoteGenerationAttempt:  job.Attempt, recording.FieldNoteGenerationStatus: string(recording.Queued),
			recording.FieldNoteGenerationRequestedAt: runtimeInstant(time.Now().UnixMilli()),
			recording.FieldNoteGenerationCount:       0, recording.FieldNoteGenerationFailure: nil,
			recording.FieldNoteGenerationModelKey:  nil,
			recording.FieldNoteGenerationNextBatch: job.Batch, recording.FieldNoteGenerationWorker: b.worker,
		},
	}); err != nil {
		return err
	}
	return b.queueNoteBatch(ctx, job)
}

func (b noteGenerationBinding) queueNoteBatch(ctx context.Context, job recording.NoteGenerationJob) error {
	id := b.recordingID
	data, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, err = runtimeext.RunBusinessJob(ctx, b.exec, runtimeext.BusinessJobRequest{
		JobKey: id + ".note." + strconv.FormatInt(job.Attempt, 10) + "." + strconv.FormatInt(job.Batch, 10), ObjectKey: recording.ObjectKey, RecordID: id,
		ActionKey: recording.ProcessNoteDrafts, Payload: data, MaxAttempts: 3, RetryDelaySeconds: 5, RetryMaxDelaySeconds: 30,
	})
	return err
}

func (b noteGenerationBinding) LoadNoteGeneration(ctx context.Context, job recording.NoteGenerationJob) (recording.NoteTranscriptInput, recording.NoteGenerationProgress, recording.NoteGenerationState, error) {
	var input recording.NoteTranscriptInput
	var progress recording.NoteGenerationProgress
	row, err := recordingForJob(ctx, b.exec, runtimeext.QueryGet)
	if err != nil || row.ID == "" {
		return input, progress, recording.NoteGenerationState{Status: recording.NoteGenerationIdle}, err
	}
	current := noteGenerationState(row)
	if current.Attempt != job.Attempt || current.NextBatch != job.Batch || current.Status != string(recording.Queued) {
		return input, progress, current, nil
	}
	expired := current.Expired(time.Now().UnixMilli())
	if expired && job.Batch == 0 {
		return input, progress, current, &recording.NoteGenerationFailure{Code: recording.CodeNoteGenerationExpired}
	}
	if row.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return input, progress, current, &recording.NoteGenerationFailure{Code: recording.CodeNoteSource}
	}
	input, err = b.noteTranscript(ctx)
	if err != nil {
		return input, progress, current, err
	}
	progress.Fingerprint = input.Fingerprint()
	if job.Batch > 0 {
		progress, err = b.loadNoteCheckpoint(ctx, progress.Fingerprint)
		if err == nil && expired {
			err = &recording.NoteGenerationFailure{Code: recording.CodeNoteGenerationExpired, Temporary: true}
		}
	}
	return input, progress, current, err
}

func (b noteGenerationBinding) GenerateNoteBatch(ctx context.Context, job recording.NoteGenerationJob, input recording.NoteTranscriptInput, modelKey string) (recording.GeneratedNoteBatch, error) {
	return b.call(ctx, b.recordingID, job, input, modelKey)
}

func (b noteGenerationBinding) FinishNoteBatch(ctx context.Context, job recording.NoteGenerationJob, state recording.NoteGenerationState, progress recording.NoteGenerationProgress, contacts []string) (recording.NoteGenerationState, error) {
	id := b.recordingID
	row, err := recordingForJob(ctx, b.exec, runtimeext.QueryGetForUpdate)
	if err != nil {
		return state, err
	}
	if row.ID == "" {
		return recording.NoteGenerationState{Status: recording.NoteGenerationIdle}, nil
	}
	current := noteGenerationState(row)
	if current.Attempt != job.Attempt || current.NextBatch != job.Batch || current.Status != string(recording.Queued) {
		return current, nil
	}
	if state.Status != string(recording.Failed) || state.NextBatch > 0 {
		if err := b.checkNoteSnapshot(ctx, row, progress.Fingerprint, contacts); err != nil {
			var failure *recording.NoteGenerationFailure
			if !errors.As(err, &failure) {
				return current, err
			}
			state.Status, state.FailureCode = string(recording.Failed), failure.Code
			state.NextBatch = 0
		}
	}

	var prior []runtimeext.Record
	drafts := progress.Drafts
	if state.Status == string(recording.Succeeded) {
		prior, drafts, err = b.planNoteReplacement(ctx, drafts)
		if err != nil {
			return current, err
		}
		state.Count = int64(len(drafts))
		state.ModelKey = progress.ModelKey
	}
	fields := map[string]any{
		recording.FieldNoteGenerationStatus: state.Status, recording.FieldNoteGenerationCount: state.Count,
		recording.FieldNoteGenerationFailure: nil, recording.FieldNoteGenerationNextBatch: state.NextBatch,
		recording.FieldNoteGenerationWorker: nil,
	}
	if state.Status == string(recording.Succeeded) {
		fields[recording.FieldNoteGenerationModelKey] = state.ModelKey
	}
	if state.Status == string(recording.Queued) {
		fields[recording.FieldNoteGenerationWorker] = b.worker
		fields[recording.FieldNoteGenerationRequestedAt] = runtimeInstant(time.Now().UnixMilli())
	}
	if state.FailureCode != "" {
		fields[recording.FieldNoteGenerationFailure] = state.FailureCode
	}
	updated, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.ObjectKey, RecordID: id, Fields: fields,
		Predicates: []runtimeext.Predicate{
			{Field: recording.FieldNoteGenerationAttempt, Operator: "eq", Value: state.Attempt, ErrorCode: recording.CodeNoteConflict},
			{Field: recording.FieldNoteGenerationNextBatch, Operator: "eq", Value: job.Batch, ErrorCode: recording.CodeNoteConflict},
			{Field: recording.FieldNoteGenerationStatus, Operator: "eq", Value: string(recording.Queued), ErrorCode: recording.CodeNoteConflict},
		},
	})
	if err != nil || !updated.Applied {
		if err == nil {
			err = recording.ErrNoteConflict
		}
		return current, err
	}
	if state.Status == string(recording.Queued) {
		if err := b.saveNoteCheckpoint(ctx, progress, contacts); err != nil {
			return current, err
		}
		return state, b.queueNoteBatch(ctx, recording.NoteGenerationJob{Attempt: state.Attempt, Batch: state.NextBatch, Template: job.Template})
	}
	if state.Status == string(recording.Failed) && state.NextBatch > 0 {
		return state, nil
	}
	if err := b.clearNoteCheckpoint(ctx); err != nil {
		return current, err
	}
	if state.Status == string(recording.Succeeded) {
		if err := b.replaceNoteDrafts(ctx, progress.Model, state.Attempt, prior, drafts); err != nil {
			return current, err
		}
	}
	return state, nil
}

func (b noteGenerationBinding) checkNoteSnapshot(ctx context.Context, row runtimeext.Record, fingerprint string, contacts []string) error {
	sourceChanged := &recording.NoteGenerationFailure{Code: recording.CodeNoteSource}
	if row.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return sourceChanged
	}
	// Hold the same contact locks used to start deletion until the draft or
	// checkpoint commits. A checkpoint has no database foreign key to a contact.
	for _, id := range slices.Sorted(slices.Values(contacts)) {
		contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, id, runtimeext.QueryGetForUpdate)
		if apperror.CodeOf(err) == runtimeext.ErrorCodeRecordNotFound {
			return sourceChanged
		}
		if err != nil {
			return err
		}
		if contact.Fields[recording.FieldStatus] == string(recording.Deleting) {
			return sourceChanged
		}
	}
	current, err := b.noteTranscript(ctx)
	if err != nil {
		return err
	}
	if current.Fingerprint() != fingerprint {
		return sourceChanged
	}
	return nil
}

func noteGenerationState(row runtimeext.Record) recording.NoteGenerationState {
	status, _ := row.Fields[recording.FieldNoteGenerationStatus].(string)
	failure, _ := row.Fields[recording.FieldNoteGenerationFailure].(string)
	template, _ := row.Fields[recording.FieldNoteGenerationTemplate].(string)
	worker, _ := row.Fields[recording.FieldNoteGenerationWorker].(string)
	requested, _ := row.Fields[recording.FieldNoteGenerationRequestedAt].(string)
	modelKey, _ := row.Fields[recording.FieldNoteGenerationModelKey].(string)
	var requestedAt int64
	if value, err := time.Parse(time.RFC3339Nano, requested); err == nil {
		requestedAt = value.UnixMilli()
	}
	if status == "" {
		status = recording.NoteGenerationIdle
	}
	return recording.NoteGenerationState{
		Template: template,
		Status:   status, Attempt: recordInteger(row.Fields[recording.FieldNoteGenerationAttempt]),
		Count: recordInteger(row.Fields[recording.FieldNoteGenerationCount]), FailureCode: failure, RequestedAt: requestedAt,
		ModelKey:  modelKey,
		NextBatch: recordInteger(row.Fields[recording.FieldNoteGenerationNextBatch]),
		Worker:    worker,
	}
}

func (b noteGenerationBinding) noteTranscript(ctx context.Context) (recording.NoteTranscriptInput, error) {
	recordingID := b.recordingID
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.TranscriptSegmentObject, Limit: 200,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: recordingID},
			{Field: recording.FieldSuperseded, Operator: "eq", Value: false},
		},
		Sorts: []runtimeext.Sort{
			{Field: recording.FieldStartMS, Direction: "asc"}, {Field: recording.FieldEndMS, Direction: "asc"}, {Field: recording.FieldID, Direction: "asc"},
		},
		Projection: []string{recording.FieldText, recording.FieldStartMS, recording.FieldEndMS, recording.FieldSpeakerLabel},
	}
	var input recording.NoteTranscriptInput
	size := 0
	err := eachVoicePage(ctx, b.exec, query, func(rows []runtimeext.Record) error {
		for _, row := range rows {
			text, _ := row.Fields[recording.FieldText].(string)
			if text == "" {
				continue
			}
			size += len(text) + 32
			if size > recording.MaxNoteTranscriptBytes {
				return &recording.NoteGenerationFailure{Code: recording.CodeNoteGenerationBudget}
			}
			speaker, _ := row.Fields[recording.FieldSpeakerLabel].(string)
			input.Lines = append(input.Lines, recording.NoteSourceLine{Text: text, Evidence: recording.NoteEvidence{
				SegmentID: row.ID, TextSHA: recording.TranscriptTextSHA(text), Speaker: speaker,
				StartMS: recordInteger(row.Fields[recording.FieldStartMS]), EndMS: recordInteger(row.Fields[recording.FieldEndMS]),
			}})
		}
		return nil
	})
	if err != nil {
		return recording.NoteTranscriptInput{}, err
	}
	if len(input.Lines) == 0 {
		return recording.NoteTranscriptInput{}, &recording.NoteGenerationFailure{Code: recording.CodeNoteGenerationNoSpeech}
	}
	err = b.loadNoteParticipants(ctx, &input)
	return input, err
}

func (b noteGenerationBinding) loadNoteParticipants(ctx context.Context, input *recording.NoteTranscriptInput) error {
	assignments := make(map[string]string)
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: 200,
		Filters:    []runtimeext.Filter{{Field: recording.FieldRecording, Operator: "eq", Value: b.recordingID}},
		Sorts:      []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldContact, recording.FieldSpeakerLabel},
	}
	if err := eachVoicePage(ctx, b.exec, query, func(rows []runtimeext.Record) error {
		for _, row := range rows {
			speaker, _ := row.Fields[recording.FieldSpeakerLabel].(string)
			contact, _ := row.Fields[recording.FieldContact].(string)
			if speaker != "" && contact != "" {
				assignments[speaker] = contact
			}
		}
		return nil
	}); err != nil {
		return err
	}
	var contacts []any
	seen := map[string]bool{}
	for _, line := range input.Lines {
		contact := assignments[line.Evidence.Speaker]
		if contact != "" && !seen[contact] {
			contacts = append(contacts, contact)
			seen[contact] = true
		}
	}
	eligible := make(map[string]bool, len(contacts))
	for ids := range slices.Chunk(contacts, 100) {
		lookup := runtimeext.RecordQuery{
			Operation: runtimeext.QueryList, ObjectKey: recording.ContactObject, Limit: len(ids),
			Filters: []runtimeext.Filter{
				{Field: recording.FieldRecordID, Operator: "in", Values: ids},
				{Field: recording.FieldStatus, Operator: "in", Values: []any{recording.ContactActive, recording.ContactArchived}},
			},
			Sorts:      []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
			Projection: []string{recording.FieldName, recording.FieldStatus},
		}
		if err := eachVoicePage(ctx, b.exec, lookup, func(rows []runtimeext.Record) error {
			for _, row := range rows {
				eligible[row.ID] = true
				if row.Fields[recording.FieldStatus] == recording.ContactActive {
					name, _ := row.Fields[recording.FieldName].(string)
					input.Participants = append(input.Participants, recording.NoteParticipant{ID: row.ID, Name: name})
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	for index := range input.Lines {
		line := &input.Lines[index]
		contact := assignments[line.Evidence.Speaker]
		if eligible[contact] {
			line.Evidence.ContactID = contact
		}
	}
	return nil
}
