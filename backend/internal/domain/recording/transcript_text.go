package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
)

const (
	EditTranscriptText         = "recording.edit_transcript_text"
	EditTranscriptTextAudit    = "recorder.transcript_text_changed"
	EditTranscriptTextRevision = "3"
	CodeTranscriptTextInvalid  = "recorder.transcript_text_invalid"
	CodeTranscriptTextConflict = "recorder.transcript_text_conflict"
	CodeTranscriptEditPending  = "recorder.transcript_edit_pending"
	CodeTranscriptSegmentGone  = "recorder.transcript_segment_not_found"
	MaxTranscriptTextLength    = 8000
)

var (
	ErrTranscriptTextInvalid  = errors.New("请填写有效的转录文案，最多 8000 字符。")
	ErrTranscriptTextConflict = errors.New("这段文案已有更新，请重新读取后核对。")
	ErrTranscriptEditPending  = errors.New("录音转录完成后才可修正文案。")
	ErrTranscriptSegmentGone  = errors.New("在本条录音中找不到该转录片段。")
)

type TranscriptTextEdit struct {
	SegmentID       string  `json:"segment_id"`
	ExpectedTextSHA string  `json:"expected_text_sha256"`
	Text            *string `json:"text,omitempty"`
	RestoreOriginal bool    `json:"restore_original,omitempty"`
}

type TranscriptTextRequest struct {
	RecordingID string             `json:"recording_id"`
	Edit        TranscriptTextEdit `json:"edit"`
}

type SegmentText struct {
	Current  string
	Original string
}

func TranscriptTextSHA(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (edit *TranscriptTextEdit) Prepare() error {
	if !ValidReference(edit.SegmentID) || !SHA256(edit.ExpectedTextSHA) || edit.RestoreOriginal == (edit.Text != nil) {
		return ErrTranscriptTextInvalid
	}
	if edit.Text != nil {
		text, ok := prepareTranscriptText(*edit.Text)
		if !ok {
			return ErrTranscriptTextInvalid
		}
		edit.Text = &text
	}
	return nil
}

func prepareTranscriptText(text string) (string, bool) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	return text, fieldText(text).nonBlank(MaxTranscriptTextLength) && strings.IndexFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && unicode.IsControl(r)
	}) == -1
}

func (edit TranscriptTextEdit) Resolve(current SegmentText) (string, error) {
	if edit.ExpectedTextSHA != TranscriptTextSHA(current.Current) {
		return "", ErrTranscriptTextConflict
	}
	if edit.RestoreOriginal {
		return current.Original, nil
	}
	if edit.Text == nil {
		return "", ErrTranscriptTextInvalid
	}
	return *edit.Text, nil
}
