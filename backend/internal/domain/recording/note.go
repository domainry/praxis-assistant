package recording

import (
	"encoding/json"
	"errors"
	"strings"
)

const (
	RecordingSummaryObject = "recording_summary"
	ActionItemObject       = "action_item"
	DraftNoteEntry         = "recording.draft_note_entry"
	ReviewNoteEntry        = "recording.review_note_entry"
	RemoveNoteEntry        = "recording.remove_note_entry"

	NoteSummariesQuery = "recording.note_summaries"
	NoteActionsQuery   = "recording.note_actions"
	NoteAssigneesQuery = "recording.note_assignees"
	NoteCitationQuery  = "recording.note_citation"

	NoteDraftAudit   = "recorder.note_entry_drafted"
	NoteReviewAudit  = "recorder.note_entry_reviewed"
	NoteRemovalAudit = "recorder.note_entry_removed"
	NoteRevision     = "3"

	NoteDraft                = "draft"
	NoteConfirmed            = "confirmed"
	NoteEdited               = "edited"
	NoteRemoved              = "removed"
	MaxNoteTextChars         = 1200
	MaxNoteCitationFragments = 3

	FieldNoteKind        = "kind"
	FieldAssignee        = "assignee"
	FieldAssigneeName    = "assignee_name"
	FieldDueAt           = "due_at"
	FieldSourceSpeaker   = "source_speaker"
	FieldSourceContact   = "source_contact"
	FieldSourceFragments = "source_fragments"
	FieldCurrentSpeaker  = "current_speaker"
	FieldCurrentContact  = "current_contact"

	CodeNoteInvalid  = "recorder.note_entry_invalid"
	CodeNoteConflict = "recorder.note_entry_conflict"
	CodeNoteSource   = "recorder.note_evidence_changed"
	CodeNoteAssignee = "recorder.note_assignee_unconfirmed"
)

var (
	ErrNoteInvalid  = errors.New("笔记条目的类型、内容或时间无效。")
	ErrNoteConflict = errors.New("条目已被修改或删除，请重新读取。")
	ErrNoteSource   = errors.New("来源发言已变更，请从当前转录重新添加。")
	ErrNoteAssignee = errors.New("请选择本次录音中的已确认发言人作为负责人。")
)

type NoteKind string

const (
	NoteDiscussion NoteKind = "discussion"
	NoteDecision   NoteKind = "decision"
	NoteTask       NoteKind = "task"
)

func (kind NoteKind) Valid() bool {
	return kind == NoteDiscussion || kind == NoteDecision || kind == NoteTask
}

type NoteDraftInput struct {
	Kind            NoteKind `json:"kind"`
	SegmentID       string   `json:"segment_id"`
	ExpectedSHA     string   `json:"expected_text_sha256"`
	ExpectedSpeaker string   `json:"expected_speaker,omitempty"`
	ExpectedContact string   `json:"expected_contact_id,omitempty"`
	Text            string   `json:"text"`
	AssigneeID      string   `json:"assignee_id,omitempty"`
	DueAt           int64    `json:"due_at,omitempty"`
}

type NoteDraftRequest struct {
	RecordingID string         `json:"recording_id"`
	Draft       NoteDraftInput `json:"draft"`
}

func (input *NoteDraftInput) Prepare() error {
	input.Text = strings.TrimSpace(input.Text)
	if !ValidReference(input.SegmentID) || !SHA256(input.ExpectedSHA) || !fieldText(input.ExpectedSpeaker).storable(40) ||
		(input.ExpectedContact != "" && !ValidReference(input.ExpectedContact)) ||
		!validNoteFields(input.Kind, input.Text, input.AssigneeID, input.DueAt) {
		return ErrNoteInvalid
	}
	return nil
}

type NoteReviewInput struct {
	EntryID          string   `json:"entry_id"`
	Kind             NoteKind `json:"kind"`
	ExpectedRevision int64    `json:"expected_revision"`
	Text             string   `json:"text"`
	AssigneeID       string   `json:"assignee_id,omitempty"`
	DueAt            int64    `json:"due_at,omitempty"`
	Confirmed        bool     `json:"confirmed"`
}

type NoteReviewRequest struct {
	RecordingID string          `json:"recording_id"`
	Review      NoteReviewInput `json:"review"`
}

func (input *NoteReviewInput) Prepare() error {
	input.Text = strings.TrimSpace(input.Text)
	if !input.Confirmed || !ValidReference(input.EntryID) || input.ExpectedRevision < 1 ||
		!validNoteFields(input.Kind, input.Text, input.AssigneeID, input.DueAt) {
		return ErrNoteInvalid
	}
	return nil
}

type NoteRemoveInput struct {
	EntryID          string   `json:"entry_id"`
	Kind             NoteKind `json:"kind"`
	ExpectedRevision int64    `json:"expected_revision"`
	Confirmed        bool     `json:"confirmed"`
}

type NoteRemoveRequest struct {
	RecordingID string          `json:"recording_id"`
	Removal     NoteRemoveInput `json:"removal"`
}

func (input NoteRemoveInput) Valid() bool {
	return input.Confirmed && input.Kind.Valid() && ValidReference(input.EntryID) && input.ExpectedRevision >= 1
}

func validNoteFields(kind NoteKind, text, assignee string, dueAt int64) bool {
	if !kind.Valid() || text == "" || !fieldText(text).storable(MaxNoteTextChars) {
		return false
	}
	if kind != NoteTask {
		return assignee == "" && dueAt == 0
	}
	return (assignee == "" || ValidReference(assignee)) && dueAt >= 0 && dueAt <= 253402300799999
}

type NoteEvidence struct {
	SegmentID, TextSHA, Speaker, ContactID string
	StartMS, EndMS                         int64
	Following                              []NoteSourceFragment `json:",omitempty"`
}

func (source NoteEvidence) Matches(saved NoteEvidence) bool {
	return source.SegmentID == saved.SegmentID && source.TextSHA == saved.TextSHA &&
		source.sameSpeaker(saved)
}

func (source NoteEvidence) sameSpeaker(other NoteEvidence) bool {
	return source.Speaker == other.Speaker && source.ContactID == other.ContactID
}

func (source NoteEvidence) follows(end int64) bool {
	return source.StartMS >= end && source.EndMS > source.StartMS
}

func (source NoteEvidence) fragment() NoteSourceFragment {
	return NoteSourceFragment{SegmentID: source.SegmentID, TextSHA: source.TextSHA, StartMS: source.StartMS, EndMS: source.EndMS}
}

type NoteSourceFragment struct {
	SegmentID string `json:"segment_id"`
	TextSHA   string `json:"text_sha256"`
	StartMS   int64  `json:"start_ms"`
	EndMS     int64  `json:"end_ms"`
}

func (fragment NoteSourceFragment) Matches(saved, current NoteEvidence) bool {
	return fragment == current.fragment() && saved.sameSpeaker(current)
}

func ParseNoteSourceFragments(raw string) ([]NoteSourceFragment, error) {
	if raw == "" {
		return nil, nil
	}
	var fragments []NoteSourceFragment
	if err := json.Unmarshal([]byte(raw), &fragments); err != nil || len(fragments) == 0 || len(fragments) >= MaxNoteCitationFragments {
		return nil, ErrNoteSource
	}
	var end int64
	for _, fragment := range fragments {
		if !ValidReference(fragment.SegmentID) || !SHA256(fragment.TextSHA) || fragment.StartMS < end || fragment.EndMS <= fragment.StartMS {
			return nil, ErrNoteSource
		}
		end = fragment.EndMS
	}
	return fragments, nil
}

type NoteEntry struct {
	ID       string
	Kind     NoteKind
	Status   string
	Revision int64
	Evidence NoteEvidence
	Citation string
}

func (entry NoteEntry) CheckRevision(expected int64) error {
	if entry.Status == NoteRemoved || entry.Revision != expected {
		return ErrNoteConflict
	}
	return nil
}

func (entry NoteEntry) ReviewedStatus() string {
	if entry.Status == NoteDraft {
		return NoteConfirmed
	}
	return NoteEdited
}
