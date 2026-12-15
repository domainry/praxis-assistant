package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

const (
	ReassignSegmentSpeaker         = "recording.reassign_segment_speaker"
	ReassignSegmentSpeakerAudit    = "recorder.transcript_speaker_changed"
	ReassignSegmentSpeakerRevision = "3"
	TranscriptSpeakersQuery        = "recording.transcript_speakers"
	CodeSegmentSpeakerInvalid      = "recorder.transcript_speaker_invalid"
	CodeSegmentSpeakerConflict     = "recorder.transcript_speaker_conflict"
	CodeSpeakerEvidenceChanged     = "recorder.voice_sample_speaker_changed"
	ManualSpeakerPrefix            = "m_"
)

type SpeakerEditMode string

const (
	SpeakerUseExisting SpeakerEditMode = "existing"
	SpeakerCreate      SpeakerEditMode = "new"
	SpeakerSetUnknown  SpeakerEditMode = "unknown"
	SpeakerRestore     SpeakerEditMode = "model"
)

var (
	ErrSegmentSpeakerInvalid  = errors.New("请选择本次录音中的说话人。")
	ErrSegmentSpeakerConflict = errors.New("这段发言的说话人已有更新，请重新读取。")
)

type SegmentSpeakerEdit struct {
	SegmentID   string          `json:"segment_id"`
	ExpectedSHA string          `json:"expected_speaker_sha256"`
	Mode        SpeakerEditMode `json:"mode"`
	Speaker     string          `json:"speaker_local_id,omitempty"`
}

type SegmentSpeakerRequest struct {
	RecordingID string             `json:"recording_id"`
	Edit        SegmentSpeakerEdit `json:"edit"`
}

type SegmentSpeaker struct {
	Current, Original string
	StartMS, EndMS    int64
}

type SpeakerEvidenceChange struct {
	Previous, Next string
	StartMS, EndMS int64
}

func IsSegmentSpeaker(label string) bool {
	if strings.HasPrefix(label, ManualSpeakerPrefix) {
		token := strings.TrimPrefix(label, ManualSpeakerPrefix)
		_, err := hex.DecodeString(token)
		return len(token) == 26 && token == strings.ToLower(token) && err == nil
	}
	return validSpeaker(&label)
}

func ManualSpeakerLabel(executionID string) string {
	id := sha256.Sum256([]byte(executionID))
	return ManualSpeakerPrefix + hex.EncodeToString(id[:13])
}

func SegmentSpeakerSHA(label string) string {
	digest := sha256.Sum256([]byte(label))
	return hex.EncodeToString(digest[:])
}

func (edit SegmentSpeakerEdit) Validate() error {
	if !ValidReference(edit.SegmentID) || !SHA256(edit.ExpectedSHA) {
		return ErrSegmentSpeakerInvalid
	}
	switch edit.Mode {
	case SpeakerUseExisting:
		if IsSegmentSpeaker(edit.Speaker) {
			return nil
		}
	case SpeakerCreate, SpeakerSetUnknown, SpeakerRestore:
		if edit.Speaker == "" {
			return nil
		}
	}
	return ErrSegmentSpeakerInvalid
}

func (change SpeakerEvidenceChange) Labels() []string {
	labels := make([]string, 0, 2)
	if change.Previous != "" {
		labels = append(labels, change.Previous)
	}
	if change.Next != "" && change.Next != change.Previous {
		labels = append(labels, change.Next)
	}
	return labels
}
