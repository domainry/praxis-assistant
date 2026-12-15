package recording

import (
	"errors"
	"strings"
)

const (
	SceneObject               = "scene"
	OccasionObject            = "occasion"
	ContactObject             = "contact"
	ParticipantObject         = "occasion_participant"
	SceneRead                 = "scene.read"
	SceneCreate               = "scene.create_label"
	SceneUpdate               = "scene.edit_label"
	SceneCreatedAudit         = "recorder.scene_created"
	SceneEditedAudit          = "recorder.scene_edited"
	OccasionRead              = "occasion.read"
	ContactRead               = "contact.read"
	ContactCreate             = "contact.create_profile"
	ContactUpdate             = "contact.edit_profile"
	ContactCreatedAudit       = "recorder.contact_created"
	ContactEditedAudit        = "recorder.contact_edited"
	ArchiveContact            = "contact.archive"
	ContactArchivedAudit      = "recorder.contact_archived"
	CreateOccasion            = "occasion.create_context"
	EditOccasion              = "occasion.edit_context"
	SetParticipant            = "occasion.set_participant"
	AssignOccasion            = "recording.assign_occasion"
	OccasionCreatedAudit      = "recorder.occasion_created"
	OccasionEditedAudit       = "recorder.occasion_edited"
	ParticipantChangedAudit   = "recorder.occasion_participant_changed"
	OccasionAssignedAudit     = "recorder.recording_occasion_changed"
	OccasionRevision          = "1"
	OccasionEvidenceRevision  = "2"
	AssignOccasionRevision    = "2"
	FieldID                   = "id"
	FieldRecordID             = "record_id"
	ParamDirectoryKeyword     = "keyword"
	ParamDeletingContact      = "deleting_contact"
	OccasionParticipantsQuery = "recording.occasion_participants"
	ContactOccasionsQuery     = "recording.contact_occasions"
	FieldName                 = "name"
	FieldOccasion             = "occasion"
	FieldScene                = "scene"
	FieldContact              = "contact"
	FieldStartsAt             = "starts_at"
	FieldEndsAt               = "ends_at"
	FieldLocation             = "location"
	FieldOccasionLocation     = "occasion_location"
	FieldNotes                = "notes"
	FieldActive               = "active"
	FieldParticipantsChanged  = "participants_changed_at"
	ManualParticipant         = "manual"
	ParticipantAdd            = "add"
	ParticipantRemove         = "remove"
	ContactActive             = "active"
	ContactArchived           = "archived"
	CodeContactArchiveConfirm = "recorder.contact_archive_confirmation_required"
	CodeContactDeleting       = "recorder.contact_deleting"
	CodeInvalidOccasion       = "recorder.occasion_input_invalid"
)

var ErrInvalidOccasion = errors.New("场合名称、场景或时间无效。结束时间须晚于开始时间。")
var ErrInvalidParticipant = errors.New("请选择有效的联系人。")
var ErrInvalidReference = errors.New("关联记录格式无效。")
var ErrContactArchiveConfirm = errors.New("请确认停用联系人。")
var ErrContactDeleting = errors.New("联系人正在删除。")
var ErrContactProfileInvalid = errors.New("联系人姓名或备注格式无效。")
var ErrSceneNameInvalid = errors.New("请填写有效的场景名称。")

type SceneInput struct {
	SceneID string `json:"scene_id,omitempty"`
	Name    string `json:"name"`
}

func (s *SceneInput) Prepare() error {
	s.Name = strings.TrimSpace(s.Name)
	if !ValidateName(s.Name, 80) || !referenceID(s.SceneID).optional() {
		return ErrSceneNameInvalid
	}
	return nil
}

type ContactProfileInput struct {
	ContactID string `json:"contact_id,omitempty"`
	Name      string `json:"name"`
	Notes     string `json:"notes,omitempty"`
}

func (p *ContactProfileInput) Prepare() error {
	p.Name, p.Notes = strings.TrimSpace(p.Name), strings.TrimSpace(p.Notes)
	if !ValidateName(p.Name, 120) || !fieldText(p.Notes).storable(4000) {
		return ErrContactProfileInvalid
	}
	return nil
}

type ArchiveContactInput struct {
	ContactID string `json:"contact_id"`
	Confirmed bool   `json:"confirmed"`
}

type OccasionInput struct {
	OccasionID string `json:"occasion_id,omitempty"`
	Title      string `json:"title"`
	SceneID    string `json:"scene_id"`
	StartsAt   int64  `json:"starts_at"`
	EndsAt     int64  `json:"ends_at,omitempty"`
	Location   string `json:"location,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

func (o *OccasionInput) Prepare() error {
	o.Title = strings.TrimSpace(o.Title)
	o.Location = strings.TrimSpace(o.Location)
	o.Notes = strings.TrimSpace(o.Notes)
	if !o.hasValidIdentity() || !o.hasValidDates() ||
		!fieldText(o.Location).storable(240) || !fieldText(o.Notes).storable(4000) {
		return ErrInvalidOccasion
	}
	return nil
}

func (o OccasionInput) hasValidIdentity() bool {
	return ValidateName(o.Title, 160) && ValidReference(o.SceneID) && referenceID(o.OccasionID).optional()
}

func (o OccasionInput) hasValidDates() bool {
	return o.StartsAt > 0 && recordingInstant(o.StartsAt).valid() && o.hasValidEnd()
}

func (o OccasionInput) hasValidEnd() bool {
	return o.EndsAt == 0 || (o.EndsAt > o.StartsAt && recordingInstant(o.EndsAt).valid())
}

func ValidDirectorySearch(value string) bool {
	return fieldText(value).storable(120)
}

type ParticipantInput struct {
	OccasionID string `json:"occasion_id"`
	ContactID  string `json:"contact_id"`
	Operation  string `json:"operation"`
}

func (p ParticipantInput) Valid() bool {
	return ValidReference(p.OccasionID) && ValidReference(p.ContactID) && (p.Operation == ParticipantAdd || p.Operation == ParticipantRemove)
}

type OccasionAssignment struct {
	RecordingID string `json:"recording_id"`
	OccasionID  string `json:"occasion_id,omitempty"`
}

func (a OccasionAssignment) Valid() bool {
	return ValidReference(a.RecordingID) && referenceID(a.OccasionID).optional()
}

type IdentifiedRecord struct {
	ID string `json:"id"`
}
