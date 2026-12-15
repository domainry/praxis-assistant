package recording

import (
	"errors"
	"strings"
)

const (
	PersonMemoryObject    = "person_memory"
	MemoryEvidenceObject  = "memory_evidence"
	MemoryCandidateObject = "memory_candidate"
	CommitmentItemObject  = "commitment_item"
	ReadPersonMemory      = "person_memory.read"
	CreatePersonMemory   = "person_memory.create_confirmed"
	EditPersonMemory     = "person_memory.edit_confirmed"
	RemovePersonMemory   = "person_memory.remove_confirmed"
	PersonMemoryQuery    = "recording.person_memories"

	MemoryCreatedAudit = "recorder.person_memory_confirmed"
	MemoryEditedAudit  = "recorder.person_memory_edited"
	MemoryRemovedAudit = "recorder.person_memory_removed"
	MemoryRevision     = "2"

	MemoryConfirmed = "confirmed"
	MemoryEdited    = "edited"
	MemoryRemoved   = "removed"
	MaxMemoryLength = 800

	FieldMemory        = "memory"
	FieldMemoryContent = "content"
	FieldConfirmedAt   = "confirmed_at"
	FieldSourceTextSHA = "source_text_sha256"
	FieldEvidenceText  = "evidence_text"

	CodeMemoryInvalid  = "recorder.person_memory_invalid"
	CodeMemoryConflict = "recorder.person_memory_conflict"
	CodeMemorySource   = "recorder.person_memory_source_changed"
)

var (
	ErrMemoryInvalid  = errors.New("请填写记忆并确认保存。")
	ErrMemoryConflict = errors.New("记忆已被修改或删除，请刷新后重试。")
	ErrMemorySource   = errors.New("来源发言或联系人已变化，请从转录重新确认。")
)

type PersonMemoryCreate struct {
	RecordingID                string `json:"recording_id"`
	SegmentID                  string `json:"segment_id"`
	ContactID                  string `json:"contact_id"`
	ExpectedSourceSHA          string `json:"expected_source_sha256"`
	ExpectedAssignmentRevision int64  `json:"expected_assignment_revision"`
	Content                    string `json:"content"`
	Confirmed                  bool   `json:"confirmed"`
}

func (input PersonMemoryCreate) hasSourceEvidence() bool {
	return ValidReference(input.RecordingID) && ValidReference(input.SegmentID) && ValidReference(input.ContactID) &&
		SHA256(input.ExpectedSourceSHA) && input.ExpectedAssignmentRevision >= 1
}

func (input *PersonMemoryCreate) Prepare() error {
	input.Content = strings.TrimSpace(input.Content)
	if !input.Confirmed || !validMemoryContent(input.Content) || !input.hasSourceEvidence() {
		return ErrMemoryInvalid
	}
	return nil
}

type PersonMemoryEdit struct {
	MemoryID         string `json:"memory_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Content          string `json:"content"`
	Confirmed        bool   `json:"confirmed"`
}

func (input *PersonMemoryEdit) Prepare() error {
	input.Content = strings.TrimSpace(input.Content)
	if !input.Confirmed || !ValidReference(input.MemoryID) || !validMemoryContent(input.Content) || input.ExpectedRevision < 1 {
		return ErrMemoryInvalid
	}
	return nil
}

type PersonMemoryRemove struct {
	MemoryID         string `json:"memory_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Confirmed        bool   `json:"confirmed"`
}

type MemorySource struct {
	RecordingID, SegmentID, ContactID, AssignmentID, TextSHA string
	StartMS, EndMS, AssignmentRevision                       int64
}

func (source MemorySource) Matches(saved MemorySource) bool {
	return source.sameSegment(saved) && source.sameAssignment(saved) && source.sameExcerpt(saved)
}

func (source MemorySource) sameSegment(saved MemorySource) bool {
	return source.RecordingID == saved.RecordingID && source.SegmentID == saved.SegmentID
}

func (source MemorySource) sameAssignment(saved MemorySource) bool {
	return source.AssignmentID == saved.AssignmentID && source.ContactID == saved.ContactID
}

func (source MemorySource) sameExcerpt(saved MemorySource) bool {
	return source.TextSHA == saved.TextSHA && source.StartMS == saved.StartMS && source.EndMS == saved.EndMS
}

type PersonMemory struct {
	ID, ContactID, Status string
	Revision              int64
}

func (m PersonMemory) CheckRevision(expected int64) error {
	if m.Status == MemoryRemoved || m.Revision != expected {
		return ErrMemoryConflict
	}
	return nil
}

func validMemoryContent(value string) bool {
	return value != "" && fieldText(value).storable(MaxMemoryLength)
}
