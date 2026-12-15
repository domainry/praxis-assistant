package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

const (
	EditTranscriptLayout         = "recording.edit_transcript_layout"
	EditTranscriptLayoutAudit    = "recorder.transcript_layout_changed"
	EditTranscriptLayoutRevision = "2"
	CodeTranscriptLayoutInvalid  = "recorder.transcript_layout_invalid"
	CodeTranscriptLayoutConflict = "recorder.transcript_layout_conflict"
	TranscriptSegmentOrigin      = "transcript_segment_origin"
	TranscriptOriginsQuery       = "recording.transcript_origins"
	FieldSegment                 = "segment"
	FieldSuperseded              = "superseded"
	FieldDerived                 = "derived"
)

var (
	ErrTranscriptLayoutInvalid  = errors.New("拆分位置须在发言内。合并须选择紧接的两条同一说话人的发言，且合并后文案最多 8000 字符。")
	ErrTranscriptLayoutConflict = errors.New("转录片段的内容或顺序已变化，请重新读取。")
)

type TranscriptLayoutEdit struct {
	SegmentID   string           `json:"segment_id"`
	ExpectedSHA string           `json:"expected_layout_sha256"`
	Merge       *TranscriptMerge `json:"merge,omitempty"`
	Split       *TranscriptSplit `json:"split,omitempty"`
}

type TranscriptLayoutRequest struct {
	RecordingID string               `json:"recording_id"`
	Edit        TranscriptLayoutEdit `json:"edit"`
}

type TranscriptMerge struct {
	NextID      string `json:"next_id"`
	ExpectedSHA string `json:"expected_layout_sha256"`
}

type TranscriptSplit struct {
	AtMS  int64  `json:"at_ms"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

type LayoutSegment struct {
	ID, TranscriptID, Text, Speaker string
	StartMS, EndMS                  int64
	Superseded                      bool
}

func TranscriptLayoutSHA(startMS, endMS int64, text, speaker string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%q:%q", startMS, endMS, text, speaker)))
	return hex.EncodeToString(sum[:])
}

func (segment LayoutSegment) Matches(expected string) bool {
	return !segment.Superseded && expected == TranscriptLayoutSHA(segment.StartMS, segment.EndMS, segment.Text, segment.Speaker)
}

func (input *TranscriptLayoutEdit) Prepare() error {
	if !ValidReference(input.SegmentID) || !SHA256(input.ExpectedSHA) || (input.Merge == nil) == (input.Split == nil) {
		return ErrTranscriptLayoutInvalid
	}
	if merge := input.Merge; merge != nil {
		if !ValidReference(merge.NextID) || merge.NextID == input.SegmentID || !SHA256(merge.ExpectedSHA) {
			return ErrTranscriptLayoutInvalid
		}
		return nil
	}
	split := *input.Split
	var ok bool
	split.Left, ok = prepareTranscriptText(split.Left)
	if !ok {
		return ErrTranscriptLayoutInvalid
	}
	split.Right, ok = prepareTranscriptText(split.Right)
	if !ok || split.AtMS <= 0 || split.AtMS > MaxCaptureDurationMS {
		return ErrTranscriptLayoutInvalid
	}
	input.Split = &split
	return nil
}

func PlanSplit(source LayoutSegment, split TranscriptSplit) ([]LayoutSegment, error) {
	if split.AtMS <= source.StartMS || split.AtMS >= source.EndMS {
		return nil, ErrTranscriptLayoutInvalid
	}
	return []LayoutSegment{
		{TranscriptID: source.TranscriptID, Speaker: source.Speaker, StartMS: source.StartMS, EndMS: split.AtMS, Text: split.Left},
		{TranscriptID: source.TranscriptID, Speaker: source.Speaker, StartMS: split.AtMS, EndMS: source.EndMS, Text: split.Right},
	}, nil
}

func (left LayoutSegment) canMergeWith(right LayoutSegment) bool {
	return left.TranscriptID == right.TranscriptID && left.Speaker == right.Speaker && right.StartMS >= left.StartMS
}

func PlanMerge(left, right LayoutSegment) ([]LayoutSegment, error) {
	text, ok := prepareTranscriptText(left.Text + "\n" + right.Text)
	if !ok || !left.canMergeWith(right) {
		return nil, ErrTranscriptLayoutInvalid
	}
	return []LayoutSegment{{TranscriptID: left.TranscriptID, Speaker: left.Speaker, StartMS: left.StartMS, EndMS: max(left.EndMS, right.EndMS), Text: text}}, nil
}
