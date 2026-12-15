package recording

import (
	"context"
	"errors"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	usecase "verdent.ai/verdent-recorder/backend/backend/internal/handlers/recording"
)

func OccasionHandlers(readTimeline ReadCaptureTimeline) ([]runtimeext.BusinessHandler, error) {
	create, err := occasionHandler(recording.CreateOccasion, recording.OccasionCreatedAudit, "创建场合", runtimeext.MutationCreate)
	if err != nil {
		return nil, err
	}
	edit, err := occasionHandler(recording.EditOccasion, recording.OccasionEditedAudit, "更新场合", runtimeext.MutationUpdate)
	if err != nil {
		return nil, err
	}
	participant, err := participantHandler()
	if err != nil {
		return nil, err
	}
	assign, err := assignOccasionHandler()
	if err != nil {
		return nil, err
	}
	ranges, err := editOccasionRangeHandler(readTimeline)
	if err != nil {
		return nil, err
	}
	archive, err := archiveContactHandler()
	if err != nil {
		return nil, err
	}
	createContact, err := contactProfileHandler(recording.ContactCreate, recording.ContactCreatedAudit, "创建联系人", runtimeext.MutationCreate)
	if err != nil {
		return nil, err
	}
	editContact, err := contactProfileHandler(recording.ContactUpdate, recording.ContactEditedAudit, "编辑联系人", runtimeext.MutationUpdate)
	if err != nil {
		return nil, err
	}
	createScene, err := sceneHandler(recording.SceneCreate, recording.SceneCreatedAudit, "创建场景", runtimeext.MutationCreate)
	if err != nil {
		return nil, err
	}
	editScene, err := sceneHandler(recording.SceneUpdate, recording.SceneEditedAudit, "编辑场景", runtimeext.MutationUpdate)
	if err != nil {
		return nil, err
	}
	return []runtimeext.BusinessHandler{create, edit, participant, assign, ranges, archive, createContact, editContact, createScene, editScene}, nil
}

func occasionDescriptor[Input any](action, object, label, audit, kind string, capabilities ...runtimeext.ActionObjectCapability) runtimeext.HandlerDescriptor {
	return runtimeext.HandlerDescriptor{
		ActionKey: action, ObjectKey: object, Label: label, AuditEvent: audit, Kind: kind,
		RiskLevel: runtimeext.HandlerRiskLow, HandlerRevision: recording.OccasionRevision,
		InputType: runtimeext.TypeIdentity[Input](), OutputType: runtimeext.TypeIdentity[recording.IdentifiedRecord](),
		PayloadFields: runtimeext.TypedPayloadFields[Input](), ObjectCapabilities: capabilities,
		OutputFields: runtimeext.GeneratedActionOutputFields(runtimeext.GeneratedActionOutputField{Key: recording.FieldID, Type: "text", Required: true}),
	}
}

func occasionHandler(action, audit, label string, operation runtimeext.MutationOperation) (runtimeext.BusinessHandler, error) {
	descriptor := occasionDescriptor[recording.OccasionInput](action, recording.OccasionObject, label, audit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.OccasionObject, Operations: []string{string(operation)}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.SceneObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
	)
	descriptor.HandlerRevision = recording.OccasionEvidenceRevision
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (usecase.OccasionCapabilities, error) {
		return occasionBinding{exec: exec, operation: operation}, nil
	}, func(ctx context.Context, caps usecase.OccasionCapabilities, input recording.OccasionInput) (recording.IdentifiedRecord, error) {
		result, err := usecase.SaveOccasion(ctx, caps, input)
		return result, occasionError(err)
	})
}

type occasionBinding struct {
	exec      runtimeext.ActionExecution
	operation runtimeext.MutationOperation
}

func sceneHandler(action, audit, label string, operation runtimeext.MutationOperation) (runtimeext.BusinessHandler, error) {
	operations := []string{string(operation)}
	if operation == runtimeext.MutationUpdate {
		operations = append(operations, runtimeext.ObjectCapabilityGetForUpdate)
	}
	descriptor := occasionDescriptor[recording.SceneInput](action, recording.SceneObject, label, audit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.SceneObject, Operations: operations},
	)
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (usecase.SceneCapabilities, error) {
		return occasionBinding{exec: exec, operation: operation}, nil
	}, func(ctx context.Context, caps usecase.SceneCapabilities, input recording.SceneInput) (recording.IdentifiedRecord, error) {
		result, err := usecase.SaveScene(ctx, caps, input)
		if errors.Is(err, recording.ErrSceneNameInvalid) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidOccasion, Message: err.Error()}
		}
		return result, err
	})
}

func (b occasionBinding) WriteScene(ctx context.Context, input recording.SceneInput) (recording.IdentifiedRecord, error) {
	if (b.operation == runtimeext.MutationUpdate) != (input.SceneID != "") {
		return recording.IdentifiedRecord{}, recording.ErrSceneNameInvalid
	}
	if b.operation == runtimeext.MutationUpdate {
		if _, err := getAnalysisRecord(ctx, b.exec, recording.SceneObject, input.SceneID, runtimeext.QueryGetForUpdate); err != nil {
			return recording.IdentifiedRecord{}, err
		}
	}
	result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: b.operation, ObjectKey: recording.SceneObject, RecordID: input.SceneID,
		Fields: map[string]any{recording.FieldName: input.Name},
	})
	return recording.IdentifiedRecord{ID: result.Record.ID}, err
}

func contactProfileHandler(action, audit, label string, operation runtimeext.MutationOperation) (runtimeext.BusinessHandler, error) {
	operations := []string{string(operation)}
	if operation == runtimeext.MutationUpdate {
		operations = append(operations, runtimeext.ObjectCapabilityGetForUpdate)
	}
	// A record operation persists the target's field snapshot in Runtime's
	// receipt. A scoped object operation needs only the explicit contact ID.
	descriptor := occasionDescriptor[recording.ContactProfileInput](action, recording.ContactObject, label, audit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.ContactObject, Operations: operations},
	)
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (usecase.ContactProfileCapabilities, error) {
		return occasionBinding{exec: exec, operation: operation}, nil
	}, func(ctx context.Context, caps usecase.ContactProfileCapabilities, input recording.ContactProfileInput) (recording.IdentifiedRecord, error) {
		result, err := usecase.SaveContactProfile(ctx, caps, input)
		if errors.Is(err, recording.ErrContactProfileInvalid) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidOccasion, Message: err.Error()}
		}
		return result, err
	})
}

func (b occasionBinding) WriteContactProfile(ctx context.Context, input recording.ContactProfileInput) (recording.IdentifiedRecord, error) {
	if b.operation == runtimeext.MutationUpdate {
		if !recording.ValidReference(input.ContactID) {
			return recording.IdentifiedRecord{}, recording.ErrContactProfileInvalid
		}
		contact, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, input.ContactID, runtimeext.QueryGetForUpdate)
		if err != nil {
			return recording.IdentifiedRecord{}, err
		}
		if contact.Fields[recording.FieldStatus] == string(recording.Deleting) {
			return recording.IdentifiedRecord{}, &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: recording.CodeContactDeleting, Message: "联系人正在清理。"}
		}
	} else if input.ContactID != "" {
		return recording.IdentifiedRecord{}, recording.ErrContactProfileInvalid
	}
	result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: b.operation, ObjectKey: recording.ContactObject, RecordID: input.ContactID,
		Fields: map[string]any{recording.FieldName: input.Name, recording.FieldNotes: input.Notes},
	})
	return recording.IdentifiedRecord{ID: result.Record.ID}, err
}

func (b occasionBinding) RequireScene(ctx context.Context, id string) error {
	_, err := getAnalysisRecord(ctx, b.exec, recording.SceneObject, id, runtimeext.QueryGet)
	return err
}

func (b occasionBinding) WriteContext(ctx context.Context, input recording.OccasionInput) (recording.IdentifiedRecord, error) {
	if (b.operation == runtimeext.MutationUpdate) != (input.OccasionID != "") {
		return recording.IdentifiedRecord{}, recording.ErrInvalidOccasion
	}
	var end any
	if input.EndsAt > 0 {
		end = runtimeInstant(input.EndsAt)
	}
	result, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: b.operation, ObjectKey: recording.OccasionObject, RecordID: input.OccasionID,
		Fields: map[string]any{
			recording.FieldTitle: input.Title, recording.FieldScene: input.SceneID, recording.FieldStartsAt: runtimeInstant(input.StartsAt),
			recording.FieldEndsAt: end, recording.FieldLocation: input.Location, recording.FieldNotes: input.Notes,
		},
	})
	return recording.IdentifiedRecord{ID: result.Record.ID}, err
}

func participantHandler() (runtimeext.BusinessHandler, error) {
	descriptor := occasionDescriptor[recording.ParticipantInput](recording.SetParticipant, recording.OccasionObject, "调整场合参与人",
		recording.ParticipantChangedAudit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.OccasionObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.ParticipantObject, Operations: []string{runtimeext.ObjectCapabilityList, runtimeext.ObjectCapabilityCreate, runtimeext.ObjectCapabilityUpdate}},
	)
	descriptor.HandlerRevision = recording.OccasionEvidenceRevision
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (usecase.ParticipantCapabilities, error) {
		return participantBinding{exec: exec}, nil
	}, func(ctx context.Context, caps usecase.ParticipantCapabilities, input recording.ParticipantInput) (recording.IdentifiedRecord, error) {
		result, err := usecase.ChangeParticipant(ctx, caps, input)
		return result, occasionError(err)
	})
}

type participantBinding struct{ exec runtimeext.ActionExecution }

func (b participantBinding) LockOccasion(ctx context.Context, occasionID string) error {
	_, err := getAnalysisRecord(ctx, b.exec, recording.OccasionObject, occasionID, runtimeext.QueryGetForUpdate)
	return err
}

func (b participantBinding) FindParticipant(ctx context.Context, occasionID, contactID string) (string, bool, error) {
	result, err := b.exec.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList, ObjectKey: recording.ParticipantObject, Limit: 1,
		Filters: []runtimeext.Filter{
			{Field: recording.FieldOccasion, Operator: "eq", Value: occasionID},
			{Field: recording.FieldContact, Operator: "eq", Value: contactID},
		},
	})
	if err != nil || len(result.Records) == 0 {
		return "", false, err
	}
	item := result.Records[0]
	active, _ := item.Fields[recording.FieldActive].(bool)
	return item.ID, active, nil
}

func (b participantBinding) RequireContact(ctx context.Context, id string) error {
	item, err := getAnalysisRecord(ctx, b.exec, recording.ContactObject, id, runtimeext.QueryGetForUpdate)
	if err != nil {
		return err
	}
	if item.Fields[recording.FieldStatus] != recording.ContactActive {
		return recording.ErrInvalidParticipant
	}
	return nil
}

func (b participantBinding) WriteParticipant(ctx context.Context, id string, input recording.ParticipantInput, active bool) (recording.IdentifiedRecord, error) {
	if _, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.OccasionObject, RecordID: input.OccasionID,
		Fields: map[string]any{recording.FieldParticipantsChanged: runtimeInstant(time.Now().UnixMilli())},
	}); err != nil {
		return recording.IdentifiedRecord{}, err
	}
	operation := runtimeext.MutationUpdate
	fields := map[string]any{recording.FieldActive: active}
	if id == "" {
		operation = runtimeext.MutationCreate
		fields[recording.FieldOccasion] = input.OccasionID
		fields[recording.FieldContact] = input.ContactID
		fields[recording.FieldSource] = recording.ManualParticipant
	}
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: operation, ObjectKey: recording.ParticipantObject, RecordID: id, Fields: fields,
	})
	return recording.IdentifiedRecord{ID: input.ContactID}, err
}

func assignOccasionHandler() (runtimeext.BusinessHandler, error) {
	descriptor := occasionDescriptor[recording.OccasionAssignment](recording.AssignOccasion, recording.ObjectKey, "归类录音",
		recording.OccasionAssignedAudit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.ObjectKey, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
		runtimeext.ActionObjectCapability{ObjectKey: recording.OccasionObject, Operations: []string{runtimeext.ObjectCapabilityGet}},
	)
	descriptor.HandlerRevision = recording.AssignOccasionRevision
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (usecase.AssignOccasionCapabilities, error) {
		return assignOccasionBinding{exec: exec}, nil
	}, func(ctx context.Context, caps usecase.AssignOccasionCapabilities, input recording.OccasionAssignment) (recording.IdentifiedRecord, error) {
		result, err := usecase.AssignOccasion(ctx, caps, input)
		return result, occasionError(err)
	})
}

type assignOccasionBinding struct{ exec runtimeext.ActionExecution }

func (b assignOccasionBinding) LockRecording(ctx context.Context, id string) error {
	_, err := getAnalysisRecord(ctx, b.exec, recording.ObjectKey, id, runtimeext.QueryGetForUpdate)
	return err
}

func (b assignOccasionBinding) RequireOccasion(ctx context.Context, id string) error {
	_, err := getAnalysisRecord(ctx, b.exec, recording.OccasionObject, id, runtimeext.QueryGet)
	return err
}

func (b assignOccasionBinding) WriteOccasion(ctx context.Context, input recording.OccasionAssignment) (recording.IdentifiedRecord, error) {
	var occasion any
	if input.OccasionID != "" {
		occasion = input.OccasionID
	}
	_, err := b.exec.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate, ObjectKey: recording.ObjectKey, RecordID: input.RecordingID, Fields: map[string]any{recording.FieldOccasion: occasion},
	})
	return recording.IdentifiedRecord{ID: input.RecordingID}, err
}

func occasionError(err error) error {
	if errors.Is(err, recording.ErrInvalidOccasion) || errors.Is(err, recording.ErrInvalidParticipant) || errors.Is(err, recording.ErrInvalidReference) {
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeInvalidOccasion, Message: err.Error()}
	}
	return err
}

func archiveContactHandler() (runtimeext.BusinessHandler, error) {
	descriptor := occasionDescriptor[recording.ArchiveContactInput](recording.ArchiveContact, recording.ContactObject,
		"停用联系人", recording.ContactArchivedAudit, runtimeext.HandlerKindObjectOperation,
		runtimeext.ActionObjectCapability{ObjectKey: recording.ContactObject, Operations: []string{runtimeext.ObjectCapabilityGetForUpdate, runtimeext.ObjectCapabilityUpdate}},
	)
	return runtimeext.NewTypedBusinessHandler(descriptor, func(exec runtimeext.ActionExecution) (voiceConsentBinding, error) {
		return voiceConsentBinding{exec: exec}, nil
	}, func(ctx context.Context, caps voiceConsentBinding, input recording.ArchiveContactInput) (recording.IdentifiedRecord, error) {
		caps.contactID = input.ContactID
		result, err := usecase.ArchiveContact(ctx, caps, input)
		if errors.Is(err, recording.ErrContactArchiveConfirm) {
			err = &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: recording.CodeContactArchiveConfirm, Message: err.Error()}
		}
		return result, err
	})
}
