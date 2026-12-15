package recording

import (
	"context"
	"slices"
	"time"

	"github.com/domainry/domainry-foundation/apperror"
	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

type CompareVoiceAudio func(context.Context, string, string, recording.VoiceMatchInput) (recording.VoiceMatchResult, error)
type ReviewVoiceAudio func(context.Context, string, string, recording.VoiceprintInput, recording.VoiceMatchResult, recording.VoiceReferenceAudio) (bool, error)

// Runtime filters use record_id for the public text identifier.
const galleryRecordID = "record_id"
const galleryLookupPageSize = 100

func VoiceMatchHandler(compare CompareVoiceAudio, review ReviewVoiceAudio, readTimeline ReadCaptureTimeline) (runtimeext.BusinessHandler, error) {
	return runtimeext.NewTypedBusinessHandler(runtimeext.HandlerDescriptor{
		ActionKey: recording.ProcessVoiceMatch, ObjectKey: recording.ObjectKey, Label: "后台比对说话人声纹",
		Kind: runtimeext.HandlerKindRecordOperation, RiskLevel: runtimeext.HandlerRiskLow,
		PermissionGrantMode: runtimeext.PermissionGrantInternal, AuditEvent: recording.VoiceMatchAudit, HandlerRevision: recording.VoiceMatchRevision,
		InputType: runtimeext.TypeIdentity[recording.VoiceMatchJob](), OutputType: runtimeext.TypeIdentity[recording.VoiceMatchOutcome](),
		PayloadFields: runtimeext.TypedPayloadFields[recording.VoiceMatchJob](),
		OutputFields: runtimeext.GeneratedActionOutputFields(
			runtimeext.GeneratedActionOutputField{Key: recording.FieldStatus, Type: "text", Required: true},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldFailure, Type: "text"},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldVoiceGallerySHA256, Type: "text"},
			runtimeext.GeneratedActionOutputField{Key: recording.FieldVoiceSelectionSHA256, Type: "text"},
		),
		ObjectCapabilities: []runtimeext.ActionObjectCapability{
			{ObjectKey: recording.RecordingDeletionObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.JobObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
			{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
			{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
			{ObjectKey: recording.TranscriptObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGet, runtimeext.ObjectCapabilityGetForUpdate}},
			{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGetForUpdate}},
			{ObjectKey: recording.VoiceEmbeddingObject, Operations: []string{runtimeext.ObjectCapabilityList}},
			{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGetForUpdate}},
		},
	}, func(exec runtimeext.ActionExecution) (usecase.VoiceMatchCapabilities, error) {
		return voiceMatchBinding{exec: exec, compare: compare, review: review, readTimeline: readTimeline}, nil
	}, usecase.ProcessVoiceMatch)
}

type voiceMatchBinding struct {
	exec         runtimeext.ActionExecution
	compare      CompareVoiceAudio
	review       ReviewVoiceAudio
	readTimeline ReadCaptureTimeline
}

func (b voiceMatchBinding) match(ctx context.Context, id string, operation runtimeext.QueryOperation) (runtimeext.Record, error) {
	row, err := getAnalysisRecord(ctx, b.exec, recording.VoiceMatchObject, id, operation)
	if err == nil && row.Fields[recording.FieldRecording] != b.exec.Identity().RecordID {
		err = invalidAnalysis()
	}
	return row, err
}

func (b voiceMatchBinding) alreadyLabeled(ctx context.Context, label any) (bool, error) {
	rows, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: b.exec.Identity().RecordID},
			{Field: recording.FieldSpeakerLabel, Operator: "eq", Value: label},
		},
	})
	if err != nil || len(rows.Records) == 0 {
		return false, err
	}
	contact, _ := rows.Records[0].Fields[recording.FieldContact].(string)
	return contact != "", nil
}

func (b voiceMatchBinding) LoadMatch(ctx context.Context, request recording.VoiceMatchJob) (recording.VoiceMatchInput, recording.VoiceMatchOutcome, error) {
	item, err := recordingForJob(ctx, b.exec, runtimeext.QueryGet)
	if err != nil || item.ID == "" {
		return recording.VoiceMatchInput{}, recording.VoiceMatchOutcome{Status: recording.VoiceMatchSkipped}, err
	}
	row, err := b.match(ctx, request.MatchID, runtimeext.QueryGet)
	if err != nil {
		return recording.VoiceMatchInput{}, recording.VoiceMatchOutcome{}, err
	}
	state := matchOutcome(row)
	if state.Status != string(recording.Queued) || row.UpdatedAt != request.MatchUpdatedAt {
		return recording.VoiceMatchInput{}, recording.VoiceMatchOutcome{Status: recording.VoiceMatchSuperseded}, nil
	}
	label := row.Fields[recording.FieldSpeakerLabel]
	labeled, err := b.alreadyLabeled(ctx, label)
	if err != nil || labeled {
		return recording.VoiceMatchInput{}, recording.VoiceMatchOutcome{Status: recording.VoiceMatchSkipped}, err
	}
	id := b.exec.Identity().RecordID
	job, err := getAnalysisRecord(ctx, b.exec, recording.JobObject, request.AnalysisJobID, runtimeext.QueryGet)
	if err != nil {
		return recording.VoiceMatchInput{}, state, err
	}
	owner, _ := job.Fields[recording.FieldAudioOwner].(string)
	if owner == "" || job.Fields[recording.FieldRecording] != id || job.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return recording.VoiceMatchInput{}, state, invalidAnalysis()
	}
	assetID, _ := item.Fields[recording.FieldAudio].(string)
	asset, err := getAnalysisRecord(ctx, b.exec, recording.AudioObject, assetID, runtimeext.QueryGet)
	if err != nil {
		return recording.VoiceMatchInput{}, state, err
	}
	duration := recordInteger(asset.Fields[recording.FieldLength])
	if asset.Fields[recording.FieldWAVFormat] != recording.PCMFormat ||
		duration != recordInteger(item.Fields[recording.FieldLength]) ||
		len(request.Probes) == 0 || len(request.Probes) > recording.MaxVoiceProbes {
		return recording.VoiceMatchInput{}, state, invalidAnalysis()
	}
	for _, probe := range request.Probes {
		segment, err := getAnalysisRecord(ctx, b.exec, recording.TranscriptSegmentObject, probe.SegmentID, runtimeext.QueryGet)
		if err != nil {
			return recording.VoiceMatchInput{}, state, err
		}
		source := voiceprintSegment(segment)
		if segment.Fields[recording.FieldRecording] != id || segment.Fields[recording.FieldSpeakerLabel] != label ||
			segment.Fields[recording.FieldSuperseded] == true || probe.StartMS < source.StartMS || probe.StartMS >= source.EndMS ||
			probe.EndMS > duration ||
			probe.Duration() < recording.MinVoiceSampleMS || probe.Duration() > recording.MaxVoiceSampleMS {
			return recording.VoiceMatchInput{}, state, invalidAnalysis()
		}
	}
	storage, _ := asset.Fields[recording.FieldStorage].(string)
	source, _ := item.Fields[recording.FieldSource].(string)
	timeline, err := b.readTimeline.forAudio(source, b.exec.Tenant().ID, owner, storage)
	if err != nil {
		return recording.VoiceMatchInput{}, state, err
	}
	clustering, err := recordingSpeakerClustering(ctx, b.exec, id)
	if err != nil {
		return recording.VoiceMatchInput{}, state, err
	}
	input := recording.VoiceMatchInput{VoiceprintInput: recording.VoiceprintInput{
		AnalysisInput:     recording.AnalysisInput{RecordingID: id, AudioOwner: owner, StorageKey: storage, WAVBytes: recordInteger(asset.Fields[recording.FieldWAVBytes]), DurationMS: duration},
		Probes:            request.Probes,
		Timeline:          timeline,
		SpeakerClustering: clustering,
	}}
	input.References, err = b.voiceReferences(ctx, owner, id)
	return input, state, err
}

func (b voiceMatchBinding) voiceReferences(ctx context.Context, owner, target string) ([]recording.VoiceMatchReference, error) {
	registered := runtimeext.Filter{Field: recording.FieldStatus, Operator: "eq", Value: recording.VoiceRegistered}
	refs, err := b.recordingReferences(ctx, owner, target, registered)
	if err != nil {
		return nil, err
	}
	// A retained enrollment no longer has a source job. Scope it to the original
	// account before looking up its contact or encrypted vector.
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceEnrollmentObject, Limit: galleryLookupPageSize,
		Filters: []runtimeext.Filter{registered, {Field: recording.FieldRetainedOwner, Operator: "eq", Value: owner}},
	}
	err = eachVoicePage(ctx, b.exec, query, func(rows []runtimeext.Record) error {
		rows = slices.DeleteFunc(rows, func(row runtimeext.Record) bool { return !retainedFor(row, owner) })
		batch, err := b.authorizedReferences(ctx, rows)
		refs = append(refs, batch...)
		return err
	})
	return refs, err
}

func (b voiceMatchBinding) recordingReferences(ctx context.Context, owner, target string, registered runtimeext.Filter) ([]recording.VoiceMatchReference, error) {
	otherRecording := runtimeext.Filter{Field: recording.FieldRecording, Operator: "ne", Value: target}
	possibleSources, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceEnrollmentObject, Limit: galleryLookupPageSize,
		Filters: []runtimeext.Filter{registered, otherRecording}, Projection: []string{recording.FieldRecording},
	})
	if err != nil {
		return nil, err
	}
	jobs := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.JobObject, Limit: galleryLookupPageSize,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldAudioOwner, Operator: "eq", Value: owner},
			otherRecording,
			{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded)},
		},
		Projection: []string{recording.FieldRecording},
	}
	// A complete page gives a bounded list of source recording IDs to check.
	// For larger tenant galleries, page only the target account's analysis jobs.
	if possibleSources.NextCursor == "" {
		ids := galleryIDs(possibleSources.Records, recording.FieldRecording)
		if len(ids) == 0 {
			return nil, nil
		}
		jobs.Filters = append(jobs.Filters, runtimeext.Filter{Field: recording.FieldRecording, Operator: "in", Values: ids})
	}
	var references []recording.VoiceMatchReference
	err = eachVoicePage(ctx, b.exec, jobs, func(records []runtimeext.Record) error {
		ids := galleryIDs(records, recording.FieldRecording)
		if len(ids) == 0 {
			return nil
		}
		enrollments := runtimeext.RecordQuery{
			Operation: runtimeext.QueryList, ObjectKey: recording.VoiceEnrollmentObject, Limit: galleryLookupPageSize,
			Filters: []runtimeext.Filter{
				{Field: recording.FieldRecording, Operator: "in", Values: ids},
				registered,
			},
		}
		return eachVoicePage(ctx, b.exec, enrollments, func(rows []runtimeext.Record) error {
			batch, err := b.voiceReferenceBatch(ctx, rows)
			references = append(references, batch...)
			return err
		})
	})
	return references, err
}

func eachVoicePage(ctx context.Context, exec runtimeext.ActionExecution, query runtimeext.RecordQuery, consume func([]runtimeext.Record) error) error {
	for {
		page, err := exec.QueryRecords(ctx, query)
		if err != nil {
			return err
		}
		if err := consume(page.Records); err != nil {
			return err
		}
		if page.NextCursor == "" {
			return nil
		}
		if page.NextCursor == query.Cursor {
			return invalidAnalysis()
		}
		query.Cursor = page.NextCursor
	}
}

func (b voiceMatchBinding) voiceReferenceBatch(ctx context.Context, rows []runtimeext.Record) ([]recording.VoiceMatchReference, error) {
	sources, err := b.galleryRecords(ctx, recording.ObjectKey, galleryRecordID, galleryIDs(rows, recording.FieldRecording),
		[]string{recording.FieldStatus}, runtimeext.Filter{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded)})
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row runtimeext.Record) bool {
		return sources[galleryKey(row, recording.FieldRecording)].ID == ""
	})
	assignments, err := b.galleryRecords(ctx, recording.SpeakerAssignmentObject, galleryRecordID, galleryIDs(rows, recording.FieldAssignment),
		[]string{recording.FieldContact, recording.FieldRecording, recording.FieldRevision, recording.FieldSpeakerLabel})
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row runtimeext.Record) bool {
		return enrollmentSpeaker(row, assignments[galleryKey(row, recording.FieldAssignment)]) == ""
	})
	return b.authorizedReferences(ctx, rows)
}

func (b voiceMatchBinding) authorizedReferences(ctx context.Context, rows []runtimeext.Record) ([]recording.VoiceMatchReference, error) {
	contacts, err := b.galleryRecords(ctx, recording.ContactObject, galleryRecordID, galleryIDs(rows, recording.FieldContact),
		[]string{recording.FieldStatus, recording.FieldVoiceAuthorizedAt, recording.FieldVoiceConsentEpoch})
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row runtimeext.Record) bool {
		return !enrollmentConsentValid(row, contacts[galleryKey(row, recording.FieldContact)])
	})
	embeddings, err := b.galleryRecords(ctx, recording.VoiceEmbeddingObject, recording.FieldEnrollment, galleryIDs(rows, galleryRecordID),
		[]string{recording.FieldEnrollment, recording.FieldVoiceVector}, runtimeext.Filter{Field: recording.FieldVectorEncoding, Operator: "eq", Value: recording.VoiceprintEncoding})
	if err != nil {
		return nil, err
	}
	var references []recording.VoiceMatchReference
	for _, row := range rows {
		if embedding, found := embeddings[row.ID]; found {
			reference, err := voiceReference(row, embedding)
			if err != nil {
				return nil, err
			}
			references = append(references, reference)
		}
	}
	return references, nil
}

func (b voiceMatchBinding) galleryRecords(ctx context.Context, object, key string, ids []any, projection []string, filters ...runtimeext.Filter) (map[string]runtimeext.Record, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: object, Limit: len(ids), Projection: projection,
		Filters: append(filters, runtimeext.Filter{Field: key, Operator: "in", Values: ids}),
	}
	records := make(map[string]runtimeext.Record, len(ids))
	err := eachVoicePage(ctx, b.exec, query, func(page []runtimeext.Record) error {
		for _, row := range page {
			records[galleryKey(row, key)] = row
		}
		return nil
	})
	return records, err
}

func galleryIDs(rows []runtimeext.Record, key string) []any {
	ids := make([]any, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if id := galleryKey(row, key); id != "" && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ids
}

func galleryKey(row runtimeext.Record, key string) string {
	if key == galleryRecordID {
		return row.ID
	}
	value, _ := row.Fields[key].(string)
	return value
}

func voiceReference(row, embedding runtimeext.Record) (recording.VoiceMatchReference, error) {
	sealed, _ := embedding.Fields[recording.FieldVoiceVector].(string)
	contact, _ := row.Fields[recording.FieldContact].(string)
	model, _ := row.Fields[recording.FieldSpeakerID].(string)
	revision, _ := row.Fields[recording.FieldSpeakerRevision].(string)
	quality, _ := row.Fields[recording.FieldQualityRevision].(string)
	if row.ID == "" || embedding.ID == "" || sealed == "" || contact == "" || model == "" || revision == "" {
		return recording.VoiceMatchReference{}, invalidAnalysis()
	}
	return recording.VoiceMatchReference{
		EnrollmentID: row.ID, EmbeddingID: embedding.ID, ContactID: contact, Model: recording.ModelSnapshot{ID: model, Revision: revision},
		RecordingID: galleryKey(row, recording.FieldRecording), QualityRevision: quality, SealedVector: sealed,
	}, nil
}

func (b voiceMatchBinding) CompareVoice(ctx context.Context, request recording.VoiceMatchJob, input recording.VoiceMatchInput) (recording.VoiceMatchResult, error) {
	logVoiceProbes(ctx, b.exec.Identity(), request.MatchID, input.Probes)
	return b.compare(ctx, b.exec.Tenant().ID, request.MatchID, input)
}

func (b voiceMatchBinding) ReviewReference(ctx context.Context, request recording.VoiceMatchJob, input recording.VoiceprintInput, ranked recording.VoiceMatchResult) (bool, error) {
	ref := ranked.Best.Reference
	source, err := b.reviewSource(ctx, input.AudioOwner, ref)
	if err != nil && apperror.CodeOf(err) != runtimeext.ErrorCodeRecordNotFound {
		return false, err
	}
	if source.RecordingID == "" || source.RecordingID == input.RecordingID {
		stale := recording.PublicFailure(recording.VoiceMatchStale)
		return false, &stale
	}
	return b.review(ctx, b.exec.Tenant().ID, request.MatchID, input, ranked, source)
}

// Resolve only the winning sample. No paths from the client, scores or
// serialized timer payloads are trusted as authority to read audio.
func (b voiceMatchBinding) reviewSource(ctx context.Context, owner string, ref recording.VoiceMatchReference) (recording.VoiceReferenceAudio, error) {
	var empty recording.VoiceReferenceAudio
	enrollment, err := getAnalysisRecord(ctx, b.exec, recording.VoiceEnrollmentObject, ref.EnrollmentID, runtimeext.QueryGet)
	if err != nil || owner == "" || enrollment.Fields[recording.FieldStatus] != recording.VoiceRegistered ||
		enrollment.Fields[recording.FieldRecording] != ref.RecordingID || enrollment.Fields[recording.FieldContact] != ref.ContactID ||
		enrollment.Fields[recording.FieldQualityRevision] != ref.QualityRevision {
		return empty, err
	}
	label, err := (voiceprintBinding{exec: b.exec}).verifiedSpeaker(ctx, enrollment, runtimeext.QueryGet)
	if err != nil || label == "" {
		return empty, err
	}
	jobs, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.JobObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: ref.RecordingID},
			{Field: recording.FieldAudioOwner, Operator: "eq", Value: owner},
			{Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded)},
		}, Projection: []string{recording.FieldRecording},
	})
	if err != nil || len(jobs.Records) != 1 {
		return empty, err
	}
	item, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, ref.RecordingID, runtimeext.QueryGet)
	if err != nil || item.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return empty, err
	}
	id, _ := item.Fields[recording.FieldAudio].(string)
	asset, err := getAnalysisRecord(ctx, b.exec, recording.AudioObject, id, runtimeext.QueryGet)
	if err != nil {
		return empty, err
	}
	key, _ := asset.Fields[recording.FieldStorage].(string)
	source, _ := item.Fields[recording.FieldSource].(string)
	duration := recordInteger(asset.Fields[recording.FieldLength])
	segment, _ := enrollment.Fields[recording.FieldSourceSegment].(string)
	if key == "" || segment == "" || asset.Fields[recording.FieldWAVFormat] != recording.PCMFormat ||
		duration != recordInteger(item.Fields[recording.FieldLength]) || (source != recording.SourceMicrophone && source != recording.SourceFile) {
		return empty, invalidAnalysis()
	}
	timeline, err := b.readTimeline.forAudio(source, b.exec.Tenant().ID, owner, key)
	if err != nil {
		return empty, err
	}
	return recording.VoiceReferenceAudio{
		AnalysisInput: recording.AnalysisInput{RecordingID: ref.RecordingID, AudioOwner: owner, StorageKey: key, Source: source,
			WAVBytes: recordInteger(asset.Fields[recording.FieldWAVBytes]), DurationMS: duration},
		Timeline: timeline, Probe: recording.VoiceProbe{SegmentID: segment, StartMS: recordInteger(enrollment.Fields[recording.FieldStartMS]),
			EndMS: recordInteger(enrollment.Fields[recording.FieldEndMS])},
	}, nil
}

func (b voiceMatchBinding) FinishMatch(ctx context.Context, request recording.VoiceMatchJob, result recording.VoiceMatchResult) (recording.VoiceMatchOutcome, error) {
	id := b.exec.Identity().RecordID
	item, err := recordingForJob(ctx, b.exec, runtimeext.QueryGetForUpdate)
	if err != nil || item.ID == "" {
		return recording.VoiceMatchOutcome{Status: recording.VoiceMatchSkipped}, err
	}
	row, err := b.match(ctx, request.MatchID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return recording.VoiceMatchOutcome{}, err
	}
	current := matchOutcome(row)
	// Requeuing the match changes its Runtime record version under the same
	// recording lock. An earlier inference can no longer publish a result.
	if current.Status != string(recording.Queued) || row.UpdatedAt != request.MatchUpdatedAt {
		return recording.VoiceMatchOutcome{Status: recording.VoiceMatchSuperseded}, nil
	}
	labeled, err := b.alreadyLabeled(ctx, row.Fields[recording.FieldSpeakerLabel])
	if err != nil {
		return current, err
	}
	if labeled {
		result = recording.VoiceMatchResult{Status: recording.VoiceMatchSkipped}
	}
	if result.Best.Reference.EnrollmentID != "" {
		enrollment, err := getAnalysisRecord(ctx, b.exec, recording.VoiceEnrollmentObject, result.Best.Reference.EnrollmentID, runtimeext.QueryGetForUpdate)
		var valid bool
		if err == nil && enrollment.Fields[recording.FieldContact] == result.Best.Reference.ContactID {
			var owner string
			if galleryKey(enrollment, recording.FieldRecording) == "" {
				job, readErr := getAnalysisRecord(ctx, b.exec, recording.JobObject, request.AnalysisJobID, runtimeext.QueryGet)
				if readErr != nil {
					return current, readErr
				}
				if job.Fields[recording.FieldRecording] == id {
					owner, _ = job.Fields[recording.FieldAudioOwner].(string)
				}
			}
			valid, err = (voiceprintBinding{exec: b.exec}).validMatchSource(ctx, enrollment, owner)
		}
		if err != nil && apperror.CodeOf(err) != runtimeext.ErrorCodeRecordNotFound {
			return current, err
		}
		if !valid {
			// Authorization or the speaker assignment may have changed during inference.
			result = recording.VoiceMatchResult{Status: recording.VoiceUnknown, FailureCode: recording.VoiceMatchStale}
		}
	}

	fields := map[string]any{recording.FieldStatus: result.Status, recording.FieldFailure: nil}
	var notice recording.InferenceFailure
	if result.FailureCode != "" {
		notice = recording.VoiceMatchFailureNotice(result.FailureCode)
		result.FailureCode = notice.Code
		fields[recording.FieldFailure] = notice.Code
	}
	if result.Best.Reference.EnrollmentID != "" {
		fields[recording.FieldEnrollment] = result.Best.Reference.EnrollmentID
		fields[recording.FieldContact] = result.Best.Reference.ContactID
		fields[recording.FieldSourceSegment] = result.Probe.SegmentID
		fields[recording.FieldMatchScore] = result.Best.Score
		fields[recording.FieldMatchedSamples] = result.SampleCount
		fields[recording.FieldSpeakerID] = result.Best.Reference.Model.ID
		fields[recording.FieldSpeakerRevision] = result.Best.Reference.Model.Revision
		if result.SecondScore != nil {
			fields[recording.FieldSecondScore] = *result.SecondScore
		}
		if result.Profile != nil {
			fields[recording.FieldMatchProfile] = result.Profile.Key
			fields[recording.FieldReviewThreshold] = result.Profile.Review
			fields[recording.FieldCandidateThreshold] = result.Profile.Candidate
			fields[recording.FieldMatchMargin] = result.Profile.MinimumGap
		}
	}
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: id,
		Fields: map[string]any{recording.FieldSpeakersChanged: runtimeInstant(time.Now().UnixMilli())},
	}); err != nil {
		return current, err
	}
	_, err = b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.VoiceMatchObject, RecordID: row.ID, Fields: fields,
	})
	if err == nil {
		fields := []zap.Field{
			zap.String("recording_id", id), zap.String("match_id", row.ID),
			zap.String("analysis_job_id", request.AnalysisJobID), zap.String("action_execution_id", b.exec.Identity().ExecutionID),
			zap.String("status", result.Status),
		}
		if notice.Code != "" {
			fields = append(fields, zap.String("error_code", notice.Code), zap.String("error_message", notice.Message))
		}
		// Runtime commits the comparison and its receipt after the Handler returns.
		logging.FromContext(ctx).Info("recording_voice_match_outcome_staged", fields...)
	}
	return recording.VoiceMatchOutcome{
		Status: result.Status, FailureCode: result.FailureCode, GallerySHA256: result.GallerySHA256,
		SelectionSHA256: result.SelectionSHA256(),
	}, err
}

func matchOutcome(row runtimeext.Record) recording.VoiceMatchOutcome {
	status, _ := row.Fields[recording.FieldStatus].(string)
	failure, _ := row.Fields[recording.FieldFailure].(string)
	return recording.VoiceMatchOutcome{Status: status, FailureCode: failure}
}
