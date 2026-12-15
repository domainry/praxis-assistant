package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

const PreviewBlockMS = CaptureChunkSamples * 1000 / PCMSampleRate
const MaxPreviewTurns = 96

// Preview speakers are local to one block. Never use these identifiers as
// contact keys or as speaker labels in the authoritative transcript.
type PreviewTurn struct {
	StartMS     int64  `json:"start_ms"`
	EndMS       int64  `json:"end_ms"`
	TemporaryID string `json:"temporary_id,omitempty"`
}

type PreviewLine struct {
	PreviewTurn
	Text string `json:"text"`
}

type PreviewResult struct {
	Block int64         `json:"block"`
	Items []PreviewLine `json:"items"`
}

type PreviewStamp struct {
	PreviewTurn
	Fingerprint string `json:"fingerprint"`
}

type PreviewBlock struct {
	Block    int64          `json:"block"`
	AudioSHA string         `json:"audio_sha"`
	Turns    []PreviewStamp `json:"turns"`
}

func previewFingerprint(audioSHA, text string) string {
	digest := sha256.Sum256([]byte(audioSHA + "\x00" + text))
	return hex.EncodeToString(digest[:])
}

func PreviewTranscript(chunk CaptureChunk, transcript Transcript) (PreviewResult, PreviewBlock, error) {
	result := PreviewResult{Block: chunk.Sequence, Items: make([]PreviewLine, 0)}
	history := PreviewBlock{Block: chunk.Sequence, AudioSHA: chunk.SHA256}
	if !chunk.Valid(MaxCaptureDurationMS*PCMSampleRate/1000) || chunk.Samples != CaptureChunkSamples || len(transcript.Segments) > MaxPreviewTurns {
		return result, history, ErrInvalidTranscript
	}
	base := chunk.Sequence * PreviewBlockMS
	for _, seg := range transcript.Segments {
		if !seg.fitsWindow(PreviewBlockMS) || !validSpeaker(seg.Speaker) || !fieldText(seg.Text).nonBlank(MaxTranscriptTextLength) {
			return PreviewResult{}, PreviewBlock{}, ErrInvalidTranscript
		}
		turn := PreviewTurn{StartMS: base + seg.StartMS, EndMS: base + seg.EndMS}
		if seg.Speaker != nil {
			speaker, _ := strconv.ParseUint(*seg.Speaker, 10, 32)
			turn.TemporaryID = strconv.FormatInt(chunk.Sequence+1, 10) + "-" + strconv.FormatUint(speaker+1, 10)
		}
		result.Items = append(result.Items, PreviewLine{turn, seg.Text})
		history.Turns = append(history.Turns, PreviewStamp{turn, previewFingerprint(chunk.SHA256, seg.Text)})
	}
	return result, history, nil
}

type PreviewChange struct {
	PreviewTurn
	TextChanged   bool `json:"text_changed"`
	BoundsChanged bool `json:"bounds_changed"`
}

// Keep every overlap. A preview turn may split, several may merge, and two
// people may speak simultaneously. Overlap is provenance, never proof of identity.
type PreviewHistory map[int64]PreviewBlock

func (history PreviewHistory) Changes(start, end int64, text string) []PreviewChange {
	if len(history) == 0 || !(AudioInterval{start, end}).within(0, MaxCaptureDurationMS) {
		return nil
	}
	var refs []PreviewChange
	for index := start / PreviewBlockMS; index <= (end-1)/PreviewBlockMS; index++ {
		block, ok := history[index]
		if !ok {
			continue
		}
		fingerprint := previewFingerprint(block.AudioSHA, text)
		for _, turn := range block.Turns {
			if turn.StartMS >= end || turn.EndMS <= start {
				continue
			}
			refs = append(refs, PreviewChange{turn.PreviewTurn, turn.Fingerprint != fingerprint, turn.StartMS != start || turn.EndMS != end})
		}
	}
	return refs
}
