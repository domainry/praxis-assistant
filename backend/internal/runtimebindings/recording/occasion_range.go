package recording

import (
	"context"
	"errors"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func editOccasionRangeHandler(readTimeline ReadCaptureTimeline) (runtimeext.BusinessHandler, error) {
	descriptor := occasionDescriptor[recording.OccasionRangeRequest](recording.EditOccasionRange, recording.ObjectKey,
		"编辑录音场合区间", recording.OccasionRangeAudit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.OccasionObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.OccasionRangeObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.VoiceEnrollmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.SpeakerAssignmentObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityConditionalUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.VoiceMatchObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.JobObject, Operations: []string{runtimeext.ObjectCapabilityList}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.AudioObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.TranscriptSegmentObject, Operations: []string{runtimeext.ObjectCapabilityList}},
	)
	descriptor.HandlerRevision = recording.OccasionRangeRevision
	descriptor.FileCapabilities = []string{runtimeext.FileOperationRunJob}
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (*occasionRangeBinding, error) {
		return &occasionRangeBinding{assignOccasionBinding: assignOccasionBinding{exec: exec}, readTimeline: readTimeline}, nil
	}, func(ctx context.Context, caps *occasionRangeBinding, request recording.OccasionRangeRequest) (recording.IdentifiedRecord, error) {
		caps.recordingID = request.RecordingID
		result, err := usecase.EditOccasionRange(ctx, caps, request.Edit)
		switch {
		case errors.Is(err, recording.ErrOccasionRangeInvalid):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidOccasion, Message: err.Error()}
		case errors.Is(err, recording.ErrOccasionRangeConflict):
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeRangeConflict, Message: err.Error()}
		}
		return result, err
	})
}

type occasionRangeBinding struct {
	assignOccasionBinding
	recordingID  string
	parent       runtimeext.Record
	readTimeline ReadCaptureTimeline
}

func (b *occasionRangeBinding) LockRecordingDuration(ctx context.Context) (int64, error) {
	if !recording.ValidReference(b.recordingID) {
		return 0, recording.ErrOccasionRangeInvalid
	}
	parent, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, b.recordingID, runtimeext.QueryGetForUpdate)
	b.parent = parent
	return recordInteger(parent.Fields[recording.FieldLength]), err
}

func (b occasionRangeBinding) ListOccasionRanges(ctx context.Context) ([]recording.OccasionRange, error) {
	return activeOccasionRanges(ctx, b.exec, b.recordingID)
}

func activeOccasionRanges(ctx context.Context, exec runtimeext.ActionExecution, recordingID string) ([]recording.OccasionRange, error) {
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.OccasionRangeObject, Limit: 200,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: recordingID},
			{Field: recording.FieldActive, Operator: "eq", Value: true},
		},
		Sorts:      []runtimeext.Sort{{Field: recording.FieldStartMS, Direction: "asc"}, {Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldStartMS, recording.FieldEndMS},
	}
	var ranges []recording.OccasionRange
	err := eachVoicePage(ctx, exec, query, func(rows []runtimeext.Record) error {
		for _, row := range rows {
			ranges = append(ranges, recording.OccasionRange{
				ID: row.ID, StartMS: recordInteger(row.Fields[recording.FieldStartMS]), EndMS: recordInteger(row.Fields[recording.FieldEndMS]),
			})
		}
		return nil
	})
	return ranges, err
}

func (b occasionRangeBinding) WriteOccasionRange(ctx context.Context, input recording.OccasionRangeEdit) (recording.IdentifiedRecord, error) {
	id := b.recordingID
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: id,
		Fields: map[string]any{recording.FieldSpeakersChanged: runtimeInstant(time.Now().UnixMilli())},
	}); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if input.RangeID != "" {
		if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationUpdate, ObjectKey: recording.OccasionRangeObject, RecordID: input.RangeID,
			Fields: map[string]any{recording.FieldActive: false},
		}); err != nil || input.Remove {
			return recording.IdentifiedRecord{ID: input.RangeID}, err
		}
	}
	created, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate, ObjectKey: recording.OccasionRangeObject,
		Fields: map[string]any{recording.FieldRecording: id, recording.FieldOccasion: input.OccasionID,
			recording.FieldStartMS: input.StartMS, recording.FieldEndMS: input.EndMS, recording.FieldActive: true},
	})
	return recording.IdentifiedRecord{ID: created.Record.ID}, err
}

func (b occasionRangeBinding) RefreshVoiceprintRanges(ctx context.Context, ranges []recording.OccasionRange) error {
	query := runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.VoiceEnrollmentObject, Limit: 200,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldRecording, Operator: "eq", Value: b.recordingID},
			{Field: recording.FieldStatus, Operator: "eq", Value: recording.VoiceRegistered},
		},
		Sorts: []runtimeext.Sort{{Field: recording.FieldID, Direction: "asc"}},
		Projection: []string{recording.FieldAssignment, recording.FieldAssignmentRevision, recording.FieldContact, recording.FieldConsentEpoch,
			recording.FieldOccasionRange, recording.FieldStartMS, recording.FieldEndMS},
	}
	return eachVoicePage(ctx, b.exec, query, func(rows []runtimeext.Record) error {
		for _, row := range rows {
			if err := b.refreshVoiceprintRange(ctx, row, ranges); err != nil {
				return err
			}
		}
		return nil
	})
}

func (b occasionRangeBinding) RefreshVoiceEvidence(ctx context.Context, ranges []recording.OccasionRange) error {
	if err := b.RefreshVoiceprintRanges(ctx, ranges); err != nil {
		return err
	}
	return b.refreshVoiceMatches(ctx, ranges)
}

func (b occasionRangeBinding) refreshVoiceprintRange(ctx context.Context, row runtimeext.Record, ranges []recording.OccasionRange) error {
	id, fits := recording.ResolveOccasionRange(ranges, recordInteger(row.Fields[recording.FieldStartMS]), recordInteger(row.Fields[recording.FieldEndMS]))
	prior, _ := row.Fields[recording.FieldOccasionRange].(string)
	if fits && id == prior {
		return nil
	}
	contactID, _ := row.Fields[recording.FieldContact].(string)
	contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, contactID, runtimeext.QueryGetForUpdate)
	if err != nil || !enrollmentConsentValid(row, contact) {
		return err
	}
	assignmentID, _ := row.Fields[recording.FieldAssignment].(string)
	assignment, err := getAnalysisRecord(ctx, b.exec, recording.SpeakerAssignmentObject, assignmentID, runtimeext.QueryGetForUpdate)
	if err != nil {
		return err
	}
	revision := recordInteger(row.Fields[recording.FieldAssignmentRevision])
	if recordInteger(assignment.Fields[recording.FieldRevision]) != revision {
		return nil
	}
	if !fits {
		// Keep the old assignment and sample provenance verifiable. Saving the
		// confirmed label again can select a sample for the new revision.
		result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
			Operation: runtimeext.MutationConditionalUpdate, ObjectKey: recording.SpeakerAssignmentObject, RecordID: assignmentID,
			Fields:     map[string]any{recording.FieldRevision: revision + 1},
			Predicates: []runtimeext.Predicate{{Field: recording.FieldRevision, Operator: "eq", Value: revision, ErrorCode: recording.CodeRangeConflict}},
		})
		if err == nil && !result.Applied {
			return recording.ErrOccasionRangeConflict
		}
		return err
	}
	var reference any
	if id != "" {
		reference = id
	}
	_, err = b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.VoiceEnrollmentObject, RecordID: row.ID,
		Fields: map[string]any{recording.FieldOccasionRange: reference},
	})
	return err
}
