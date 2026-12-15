package recording

import (
	"errors"
	"strings"
)

const (
	SpeakerAssignmentObject   = "speaker_assignment"
	LabelSpeaker              = "recording.label_speaker"
	SpeakerLabelAudit         = "recorder.speaker_label_changed"
	SpeakerActionRevision     = "12"
	FieldSpeakersChanged      = "speakers_changed_at"
	FieldRevision             = "revision"
	FieldAssignmentRevision   = "assignment_revision"
	FieldContactName          = "contact_name"
	FieldContactStatus        = "contact_status"
	FieldOccasionTitle        = "occasion_title"
	FieldCrossesOccasionRange = "crosses_occasion_range"
	CodeInvalidSpeaker        = "recorder.speaker_label_invalid"
	CodeSpeakerLabelChanged   = "recorder.speaker_label_changed"
	TranscriptReadQuery       = "recording.transcript_segments"
	OccasionSpeakersQuery     = "recording.occasion_speakers"
	ContactSpeechQuery        = "recording.contact_speech"
)

var ErrInvalidSpeaker = errors.New("请选择本条录音中的说话人或填写有效的联系人姓名。")
var ErrSpeakerLabelChanged = errors.New("说话人标注已更新，请重新读取后再保存。")

type LabelSpeakerRequest struct {
	RecordingID string       `json:"recording_id"`
	Label       SpeakerInput `json:"label"`
}

type SpeakerInput struct {
	SegmentID          string `json:"segment_id"`
	ExpectedSpeaker    string `json:"expected_speaker,omitempty"`
	ContactID          string `json:"contact_id,omitempty"`
	ContactName        string `json:"contact_name,omitempty"`
	CandidateID        string `json:"candidate_id,omitempty"`
	CandidateUpdatedAt int64  `json:"candidate_updated_at,omitempty"`
	GrantVoiceprint    bool   `json:"grant_voiceprint,omitempty"`
	ExpectedRevision   int64  `json:"expected_revision"`
}

func (s *SpeakerInput) Prepare() error {
	s.ContactName = strings.TrimSpace(s.ContactName)
	if !s.hasValidTarget() || !s.hasValidContact() || !s.hasValidCandidate() || !s.canGrantVoiceprint() {
		return ErrInvalidSpeaker
	}
	return nil
}

func (s SpeakerInput) hasValidTarget() bool {
	if !ValidReference(s.SegmentID) {
		return false
	}
	if s.ExpectedSpeaker == "" {
		// A segment without a speaker can only start a new, explicit assignment.
		return s.ExpectedRevision == 0 && s.specifiesContact()
	}
	return IsSegmentSpeaker(s.ExpectedSpeaker) && s.ExpectedRevision >= 0
}

func (s SpeakerInput) specifiesContact() bool {
	return s.ContactID != "" || s.ContactName != ""
}

func (s SpeakerInput) hasValidContact() bool {
	if s.ContactID != "" {
		return ValidReference(s.ContactID) && s.ContactName == ""
	}
	return s.ContactName == "" || ValidateName(s.ContactName, 120)
}

func (s SpeakerInput) hasValidCandidate() bool {
	if s.CandidateID == "" {
		return s.CandidateUpdatedAt == 0
	}
	// Accepting a suggestion cannot also supply a different person or consent.
	return ValidReference(s.CandidateID) && s.CandidateUpdatedAt > 0 && !s.specifiesContact() && !s.GrantVoiceprint
}

func (s SpeakerInput) canGrantVoiceprint() bool {
	return !s.GrantVoiceprint || s.specifiesContact()
}

type SpeakerAssignment struct {
	ID        string
	Label     string
	ContactID string
	MatchID   string
	Revision  int64
}

func (s SpeakerAssignment) Confirm(contact string) SpeakerAssignment {
	if s.ContactID != contact {
		s.ContactID = contact
		s.Revision++
	}
	return s
}
