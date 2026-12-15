package recording

import (
	"context"
	"slices"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

type ExtractVoiceAudio func(context.Context, string, string, recording.VoiceprintInput) (recording.VoiceprintSample, error)
type ReadCaptureTimeline func(tenant, owner, key string) (recording.CaptureTimeline, error)

func (read ReadCaptureTimeline) forAudio(source, tenant, owner, key string) (recording.CaptureTimeline, error) {
	if source != recording.SourceMicrophone {
		return recording.CaptureTimeline{}, nil
	}
	timeline, err := read(tenant, owner, key)
	if err != nil {
		return recording.CaptureTimeline{}, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorUnavailable,
			Code: recording.CodeAudioStorage, Message: "暂时无法读取声纹所需的采集时间线。"}
	}
	return timeline, nil
}

func VoiceprintHandler(extract ExtractVoiceAudio, readTimeline ReadCaptureTimeline) (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.ProcessVoiceprint, ObjectKey: recording.ObjectKey, Label: "后台登记声纹",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskLow,
		PermissionGrantMode: runtimeext.PermissionGrantInternal, AuditEvent: recording.VoiceprintAudit, HandlerRevision: recording.VoiceprintProcessRevision,
		InputType: runtimeext.TypeIdentity[recording.VoiceprintJob](), OutputType: runtimeext.TypeIdentity[recording.VoiceprintOutcome](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.VoiceprintJob](),
		OutputFields: runtimeext.GeneratedActionOutputFields(
			runtimeext.GeneratedActionOutputField{Key: recording.FieldStatus, Type: "text", Required: true},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldFailure, Type: "text"},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldEnrollment, Type: "text"},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldVoiceConfirmationSegment, Type: "text"},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldVoiceProbes, Type: "object", Repeated: true},
		),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate}},
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.TranscriptObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.OccasionRangeObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
			{ObjectKey: recording.JobObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.VoiceEmbeddingObject, Operations: []string{runtimeext.ObjectCapabilityCreate}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.VoiceprintCapabilities, error) {
		return voiceprintBinding{exec: exec, extract: extract, readTimeline: readTimeline}, nil
	}, usecase.ProcessVoiceprint)
}

type voiceprintBinding struct {
	exec         runtimeext.ActionExecution
	extract      ExtractVoiceAudio
	readTimeline ReadCaptureTimeline
}

func (b voiceprintBinding) findEnrollment(ctx context.Context, request recording.VoiceprintJob, operation runtimeext.QueryOperation) (runtimeext.Record, recording.VoiceprintOutcome, error) {
	enrollment, err := getAnalysisRecord(ctx, b.exec, recording.VoiceEnrollmentObject, request.EnrollmentID, operation)
	if err != nil {
		return runtimeext.Record{}, recording.VoiceprintOutcome{}, err
	}
	if enrollment.Fields[recording.FieldRecording] != b.exec.Identity().RecordID {
		return runtimeext.Record{}, recording.VoiceprintOutcome{}, invalidAnalysis()
	}
	status, _ := enrollment.Fields[recording.FieldStatus].(string)
	if recordInteger(enrollment.Fields[recording.FieldAttempts]) != request.Attempt {
		status = recording.VoiceCancelled
	}
	failure, _ := enrollment.Fields[recording.FieldFailure].(string)
	return enrollment, recording.VoiceprintOutcome{Status: status, FailureCode: failure}, nil
}

func retainedFor(row runtimeext.Record, owner string) bool {
	return owner != "" && row.Fields[recording.FieldRetainedOwner] == owner &&
		row.Fields[recording.FieldStatus] == recording.VoiceRegistered &&
		galleryKey(row, recording.FieldRecording) == "" && galleryKey(row, recording.FieldAssignment) == ""
}

func (b voiceprintBinding) validMatchSource(ctx context.Context, enrollment runtimeext.Record, owner string) (bool, error) {
	if enrollment.Fields[recording.FieldStatus] != recording.VoiceRegistered {
		return false, nil
	}
	if galleryKey(enrollment, recording.FieldRecording) != "" {
		label, err := b.verifiedSpeaker(ctx, enrollment, runtimeext.QueryGetForUpdate)
		return label != "", err
	}
	if !retainedFor(enrollment, owner) {
		return false, nil
	}
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, galleryKey(enrollment, recording.FieldContact), runtimeext.QueryGetForUpdate)
	return err == nil && enrollmentConsentValid(enrollment, contact), err
}

func (b voiceprintBinding) verifiedSpeaker(ctx context.Context, enrollment runtimeext.Record, operation runtimeext.QueryOperation) (string, error) {
	sourceID, _ := enrollment.Fields[recording.FieldRecording].(string)
	source, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{Operation: operation, ObjectKey: recording.ObjectKey, RecordID: sourceID})
	if err != nil {
		return "", err
	}
	if len(source.Records) != 1 || source.Records[0].Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return "", nil
	}
	assignmentID, _ := enrollment.Fields[recording.FieldAssignment].(string)
	assignment, err := getAnalysisRecord(ctx, b.exec, recording.SpeakerAssignmentObject, assignmentID, operation)
	if err != nil {
		return "", err
	}
	label := enrollmentSpeaker(enrollment, assignment)
	if label == "" {
		return "", nil
	}
	contact, _ := enrollment.Fields[recording.FieldContact].(string)
	item, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, contact, operation)
	if err != nil {
		return "", err
	}
	if !enrollmentConsentValid(enrollment, item) {
		return "", nil
	}
	return label, nil
}

func enrollmentSpeaker(enrollment, assignment runtimeext.Record) string {
	if assignment.ID == "" || assignment.Fields[recording.FieldContact] != enrollment.Fields[recording.FieldContact] ||
		assignment.Fields[recording.FieldRecording] != enrollment.Fields[recording.FieldRecording] ||
		recordInteger(assignment.Fields[recording.FieldRevision]) != recordInteger(enrollment.Fields[recording.FieldAssignmentRevision]) {
		return ""
	}
	label, _ := assignment.Fields[recording.FieldSpeakerLabel].(string)
	return label
}

func enrollmentConsentValid(enrollment, contact runtimeext.Record) bool {
	consent := consentFromRecord(contact)
	return consent.active && consent.authorized != "" && consent.epoch == recordInteger(enrollment.Fields[recording.FieldConsentEpoch])
}

func (b voiceprintBinding) verifiedConfirmation(ctx context.Context, job recording.VoiceprintJob, speaker string, operation runtimeext.QueryOperation) (bool, error) {
	if !recording.ValidReference(job.ConfirmationSegmentID) {
		return false, nil
	}
	result, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: operation, ObjectKey: recording.TranscriptSegmentObject, RecordID: job.ConfirmationSegmentID,
	})
	if err != nil || len(result.Records) != 1 {
		return false, err
	}
	row := result.Records[0]
	return row.Fields[recording.FieldRecording] == b.exec.Identity().RecordID && row.Fields[recording.FieldSuperseded] != true &&
		job.Confirms(voiceprintSegment(row), speaker), nil
}

func (b voiceprintBinding) LoadVoiceprint(ctx context.Context, request recording.VoiceprintJob) (recording.VoiceprintInput, recording.VoiceprintOutcome, error) {
	item, err := recordingForJob(ctx, b.exec, runtimeext.QueryGet)
	if err != nil || item.ID == "" || item.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.VoiceprintInput{}, recording.VoiceprintOutcome{Status: recording.VoiceCancelled}, err
	}
	enrollment, status, err := b.findEnrollment(ctx, request, runtimeext.QueryGet)
	if err != nil || status.Status != string(recording.Queued) {
		return recording.VoiceprintInput{}, status, err
	}
	speaker, err := b.verifiedSpeaker(ctx, enrollment, runtimeext.QueryGet)
	if err != nil || speaker == "" {
		return recording.VoiceprintInput{}, recording.VoiceprintOutcome{Status: recording.VoiceCancelled}, err
	}
	confirmed, err := b.verifiedConfirmation(ctx, request, speaker, runtimeext.QueryGet)
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	if !confirmed {
		return recording.VoiceprintInput{}, voiceConfirmationFailure(), nil
	}
	id := b.exec.Identity().RecordID
	assetID, _ := item.Fields[recording.FieldAudio].(string)
	asset, err := getAnalysisRecord(ctx, b.exec, recording.AudioObject, assetID, runtimeext.QueryGet)
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	storage, _ := asset.Fields[recording.FieldStorage].(string)
	jobs, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.JobObject, Limit: 1,
		Filters:    []runtimeext.Filter{{Field: recording.FieldRecording, Operator: "eq", Value: id}},
		Projection: []string{recording.FieldAudioOwner},
	})
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	if len(jobs.Records) != 1 {
		return recording.VoiceprintInput{}, status, invalidAnalysis()
	}
	owner, _ := jobs.Records[0].Fields[recording.FieldAudioOwner].(string)
	input := recording.AnalysisInput{
		RecordingID: id, AudioOwner: owner, StorageKey: storage,
		WAVBytes: recordInteger(asset.Fields[recording.FieldWAVBytes]), DurationMS: recordInteger(asset.Fields[recording.FieldLength]),
	}
	if input.AudioOwner == "" || asset.Fields[recording.FieldWAVFormat] != recording.PCMFormat || input.DurationMS != recordInteger(item.Fields[recording.FieldLength]) {
		return recording.VoiceprintInput{}, status, invalidAnalysis()
	}
	segments, err := listVoiceSegments(ctx, b.exec, id)
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	ranges, err := activeOccasionRanges(ctx, b.exec, id)
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	source, _ := item.Fields[recording.FieldSource].(string)
	timeline, err := b.readTimeline.forAudio(source, b.exec.Tenant().ID, owner, storage)
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	clustering, err := recordingSpeakerClustering(ctx, b.exec, id)
	if err != nil {
		return recording.VoiceprintInput{}, status, err
	}
	probes := request.OccasionProbes(segments, speaker, input.DurationMS, ranges, timeline)
	var anchor recording.VoiceProbe
	if _, fits := recording.ResolveOccasionRange(ranges, request.ConfirmationStartMS, request.ConfirmationEndMS); fits {
		anchor = recording.VoiceProbe{SegmentID: request.ConfirmationSegmentID,
			StartMS: request.ConfirmationStartMS, EndMS: request.ConfirmationEndMS}
	}
	return recording.VoiceprintInput{AnalysisInput: input, Timeline: timeline, SpeakerClustering: clustering,
		Confirmation:   anchor,
		Probes:         probes,
		OnsetProbe:     request.OnsetProbe(segments, speaker, input.DurationMS, ranges, timeline, probes),
		ConfirmedProbe: request.ConfirmedProbe(segments, speaker, input.DurationMS, ranges, timeline)}, status, nil
}

func recordingSpeakerClustering(ctx context.Context, exec runtimeext.ActionExecution, recordingID string) (string, error) {
	rows, err := exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.TranscriptObject, Limit: 1,
		Filters:    []runtimeext.Filter{{Field: recording.FieldRecording, Operator: "eq", Value: recordingID}},
		Projection: []string{recording.FieldSpeakerClustering},
	})
	if err != nil {
		return "", err
	}
	if len(rows.Records) != 1 {
		return "", invalidAnalysis()
	}
	clustering, _ := rows.Records[0].Fields[recording.FieldSpeakerClustering].(string)
	if clustering == "" {
		return "", invalidAnalysis()
	}
	return clustering, nil
}

func voiceprintSegment(row runtimeext.Record) recording.VoiceprintSegment {
	label, _ := row.Fields[recording.FieldSpeakerLabel].(string)
	return recording.VoiceprintSegment{
		ID: row.ID, Speaker: label, StartMS: recordInteger(row.Fields[recording.FieldStartMS]), EndMS: recordInteger(row.Fields[recording.FieldEndMS]),
	}
}

func voiceConfirmationFailure() recording.VoiceprintOutcome {
	return recording.VoiceprintOutcome{Status: string(recording.Failed), FailureCode: recording.VoiceConfirmationChanged}
}

func listVoiceSegments(ctx context.Context, exec runtimeext.ActionExecution, id string) ([]recording.VoiceprintSegment, error) {
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.TranscriptSegmentObject, Limit: 200,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: id},
			{Field: recording.FieldSuperseded, Operator: "eq", Value: false},
		},
		Sorts: []runtimeext.Sort{
			{Field: recording.FieldStartMS, Direction: "asc"}, {Field: recording.FieldEndMS, Direction: "asc"}, {Field: recording.FieldID, Direction: "asc"},
		},
		Projection: []string{recording.FieldStartMS, recording.FieldEndMS, recording.FieldSpeakerLabel},
	}
	var segments []recording.VoiceprintSegment
	for {
		page, err := exec.QueryRecords(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, row := range page.Records {
			segments = append(segments, voiceprintSegment(row))
		}
		if len(segments) > recording.MaxTranscriptSegments {
			return nil, invalidAnalysis()
		}
		if page.NextCursor == "" {
			return segments, nil
		}
		if page.NextCursor == query.Cursor {
			return nil, invalidAnalysis()
		}
		query.Cursor = page.NextCursor
	}
}

func (b voiceprintBinding) ExtractVoiceprint(ctx context.Context, request recording.VoiceprintJob, input recording.VoiceprintInput) (recording.VoiceprintSample, error) {
	logVoiceProbes(ctx, b.exec.Identity(), request.EnrollmentID, input.Probes)
	return b.extract(ctx, b.exec.Tenant().ID, request.EnrollmentID, input)
}

func logVoiceProbes(ctx context.Context, identity runtimeext.ExecutionIdentity, sourceID string, probes []recording.VoiceProbe) {
	if probes == nil {
		probes = []recording.VoiceProbe{}
	}
	logging.FromContext(ctx).Info("recording_voice_probes_selected",
		zap.String("recording_id", identity.RecordID), zap.String("action_execution_id", identity.ExecutionID),
		zap.String("action_key", identity.ActionKey), zap.String("source_id", sourceID), zap.Any("probes", probes),
	)
}

func (b voiceprintBinding) FinishVoiceprint(ctx context.Context, request recording.VoiceprintJob, outcome recording.VoiceprintOutcome, sample recording.VoiceprintSample, timeline recording.CaptureTimeline) (recording.VoiceprintOutcome, error) {
	id := b.exec.Identity().RecordID
	item, err := recordingForJob(ctx, b.exec, runtimeext.QueryGetForUpdate)
	if err != nil {
		return outcome, err
	}
	if item.ID == "" {
		return recording.VoiceprintOutcome{Status: recording.VoiceCancelled}, nil
	}
	enrollment, current, err := b.findEnrollment(ctx, request, runtimeext.QueryGetForUpdate)
	if err != nil || current.Status != string(recording.Queued) {
		return current, err
	}
	speaker, err := b.verifiedSpeaker(ctx, enrollment, runtimeext.QueryGetForUpdate)
	if err != nil {
		return outcome, err
	}
	if speaker == "" {
		outcome = recording.VoiceprintOutcome{Status: recording.VoiceCancelled}
	}
	if outcome.Status == recording.VoiceRegistered {
		confirmed, err := b.verifiedConfirmation(ctx, request, speaker, runtimeext.QueryGetForUpdate)
		if err != nil {
			return outcome, err
		}
		if !confirmed {
			outcome = voiceConfirmationFailure()
		}
	}
	var rangeID string
	if outcome.Status == recording.VoiceRegistered {
		ranges, err := activeOccasionRanges(ctx, b.exec, id)
		if err != nil {
			return outcome, err
		}
		var fits bool
		rangeID, fits = recording.ResolveOccasionRange(ranges, sample.Probe.StartMS, sample.Probe.EndMS)
		duration := recordInteger(item.Fields[recording.FieldLength])
		if !fits || !request.AllowsProbeOccasion(sample.Probe, duration, ranges) {
			outcome = recording.VoiceprintOutcome{Status: string(recording.Failed), FailureCode: recording.CodeVoiceRangeChanged}
		} else {
			segments, err := listVoiceSegments(ctx, b.exec, id)
			if err != nil {
				return outcome, err
			}
			current := request.OccasionProbes(segments, speaker, duration, ranges, timeline)
			confirmed := request.ConfirmedProbe(segments, speaker, duration, ranges, timeline)
			refined := sample.Probe == confirmed && slices.ContainsFunc(current, func(probe recording.VoiceProbe) bool {
				return probe.CanNarrowToConfirmation(confirmed)
			})
			onset := request.OnsetProbe(segments, speaker, duration, ranges, timeline, current)
			if !slices.Contains(current, sample.Probe) && !refined && (onset.SegmentID == "" || sample.Probe != onset) {
				outcome = recording.VoiceprintOutcome{Status: string(recording.Failed), FailureCode: recording.CodeSpeakerEvidenceChanged}
			}
		}
	}
	outcome.EnrollmentID, outcome.ConfirmationSegmentID = enrollment.ID, request.ConfirmationSegmentID
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: id,
		Fields: map[string]any{recording.FieldSpeakersChanged: runtimeInstant(time.Now().UnixMilli())},
	}); err != nil {
		return outcome, err
	}

	fields := map[string]any{recording.FieldStatus: outcome.Status, recording.FieldFailure: nil}
	if outcome.FailureCode != "" {
		fields[recording.FieldFailure] = outcome.FailureCode
	}
	if outcome.Status == recording.VoiceRegistered {
		fields[recording.FieldSourceSegment] = sample.Probe.SegmentID
		fields[recording.FieldConfirmationDefaultOccasion] = nil
		fields[recording.FieldOccasionRange] = nil
		if rangeID != "" {
			fields[recording.FieldOccasionRange] = rangeID
		}
		fields[recording.FieldStartMS], fields[recording.FieldEndMS] = sample.Probe.StartMS, sample.Probe.EndMS
		fields[recording.FieldSpeakerID], fields[recording.FieldSpeakerRevision] = sample.Measurement.Model.ID, sample.Measurement.Model.Revision
		fields[recording.FieldQualityRevision] = sample.Measurement.QualityRevision
		fields[recording.FieldVoiceQuality], fields[recording.FieldVoiceActivity] = sample.Measurement.Quality, sample.Measurement.VoicedMS
	}
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.VoiceEnrollmentObject, RecordID: enrollment.ID, Fields: fields,
	}); err != nil {
		return outcome, err
	}
	if outcome.Status == recording.VoiceRegistered {
		_, err = b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationCreate, ObjectKey: recording.VoiceEmbeddingObject, Fields: map[string]any{
				recording.FieldEnrollment: enrollment.ID, recording.FieldVectorEncoding: recording.VoiceprintEncoding, recording.FieldVoiceVector: sample.Vector,
			},
		})
	}
	if err == nil {
		fields := []zap.Field{
			zap.String("recording_id", id), zap.String("enrollment_id", enrollment.ID),
			zap.String("confirmation_segment_id", request.ConfirmationSegmentID),
			zap.String("action_execution_id", b.exec.Identity().ExecutionID),
			zap.Int64("attempt", request.Attempt), zap.String("status", outcome.Status),
		}
		if outcome.FailureCode != "" {
			notice := recording.VoiceprintFailureNotice(outcome.FailureCode)
			fields = append(fields, zap.String("error_code", notice.Code), zap.String("error_message", notice.Message))
		}
		// Runtime commits the enrollment and its receipt after the Handler returns.
		logging.FromContext(ctx).Info("recording_voiceprint_outcome_staged", fields...)
	}
	return outcome, err
}
