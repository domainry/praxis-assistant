package recording

import (
	"context"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func (b occasionRangeBinding) refreshVoiceMatches(ctx context.Context, ranges []recording.OccasionRange) error {
	if b.parent.Fields[recording.FieldStatus] != string(recording.Succeeded) {
		return nil
	}
	recordingFilter := runtimeext.Filter{Field: recording.FieldRecording, Operator: "eq", Value: b.recordingID}
	jobs, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.JobObject, Limit: 1,
		Filters:    []runtimeext.Filter{recordingFilter, {Field: recording.FieldStatus, Operator: "eq", Value: string(recording.Succeeded)}},
		Projection: []string{recording.FieldAudioOwner},
	})
	if err != nil {
		return err
	}
	if len(jobs.Records) != 1 {
		return invalidAnalysis()
	}
	job := jobs.Records[0]
	assetID, _ := b.parent.Fields[recording.FieldAudio].(string)
	asset, err := getAnalysisRecord(ctx, b.exec, recording.AudioObject, assetID, runtimeext.QueryGet)
	if err != nil {
		return err
	}
	owner, _ := job.Fields[recording.FieldAudioOwner].(string)
	source, _ := b.parent.Fields[recording.FieldSource].(string)
	storage, _ := asset.Fields[recording.FieldStorage].(string)
	timeline, err := b.readTimeline.forAudio(source, b.exec.Tenant().ID, owner, storage)
	if err != nil {
		return err
	}
	segments, err := listVoiceSegments(ctx, b.exec, b.recordingID)
	if err != nil {
		return err
	}
	confirmed := map[string]bool{}
	err = eachVoicePage(ctx, b.exec, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.SpeakerAssignmentObject, Limit: galleryLookupPageSize,
		Filters:    []runtimeext.Filter{recordingFilter},
		Sorts:      []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldSpeakerLabel, recording.FieldContact},
	}, func(rows []runtimeext.Record) error {
		for _, row := range rows {
			label, _ := row.Fields[recording.FieldSpeakerLabel].(string)
			contact, _ := row.Fields[recording.FieldContact].(string)
			if contact != "" {
				confirmed[label] = true
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	duration := recordInteger(b.parent.Fields[recording.FieldLength])
	return eachVoicePage(ctx, b.exec, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceMatchObject, Limit: galleryLookupPageSize,
		Filters:    []runtimeext.Filter{recordingFilter},
		Sorts:      []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldSpeakerLabel},
	}, func(rows []runtimeext.Record) error {
		for _, row := range rows {
			label, _ := row.Fields[recording.FieldSpeakerLabel].(string)
			if confirmed[label] {
				continue
			}
			request := recording.VoiceMatchJob{AnalysisJobID: job.ID, MatchID: row.ID,
				Probes: recording.VoiceProbes(segments, label, duration, ranges, timeline)}
			if err := b.replaceVoiceMatch(ctx, request); err != nil {
				return err
			}
		}
		return nil
	})
}

func (b occasionRangeBinding) replaceVoiceMatch(ctx context.Context, request recording.VoiceMatchJob) error {
	fields := clearedVoiceMatchFields()
	fields[recording.FieldFailure] = recording.VoiceNoCandidate
	if len(request.Probes) != 0 {
		fields[recording.FieldStatus], fields[recording.FieldFailure] = string(recording.Queued), nil
	}
	updated, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.VoiceMatchObject, RecordID: request.MatchID, Fields: fields,
	})
	if err != nil || len(request.Probes) == 0 {
		return err
	}
	// Each edit can supersede an in-flight request for the same match row.
	request.MatchUpdatedAt = updated.Record.UpdatedAt
	return queueVoiceMatchJob(ctx, b.exec, b.recordingID, request.MatchID+"-"+b.exec.Identity().ExecutionID, request)
}
