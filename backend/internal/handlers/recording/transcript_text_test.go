package recording

import (
	"context"
	"errors"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type transcriptTextProbe struct {
	state  recording.SegmentText
	writes int
}

func (p *transcriptTextProbe) LockTranscriptText(context.Context, string) (recording.SegmentText, error) {
	return p.state, nil
}

func (p *transcriptTextProbe) WriteTranscriptText(_ context.Context, _, before, text string) error {
	if p.state.Current != before {
		return recording.ErrTranscriptTextConflict
	}
	p.state.Current = text
	p.writes++
	return nil
}

func TestEditTranscriptTextPreservesModelTextAndRejectsStaleUpdates(t *testing.T) {
	const model = "模型的原文。"
	probe := &transcriptTextProbe{state: recording.SegmentText{Original: model, Current: model}}
	text := "  用户修正第一行。\r\n第二行。  "
	edit := recording.TranscriptTextEdit{SegmentID: "segment-a", ExpectedTextSHA: recording.TranscriptTextSHA(model), Text: &text}
	result, err := EditTranscriptText(t.Context(), probe, edit)
	if err != nil || result.ID != edit.SegmentID || probe.state.Current != "用户修正第一行。\n第二行。" || probe.state.Original != model {
		t.Fatalf("correction did not preserve model text: %+v, %+v, %v", result, probe.state, err)
	}
	if _, err := EditTranscriptText(t.Context(), probe, edit); !errors.Is(err, recording.ErrTranscriptTextConflict) || probe.writes != 1 {
		t.Fatalf("stale text correction changed the segment: %v", err)
	}
	restore := recording.TranscriptTextEdit{SegmentID: edit.SegmentID, ExpectedTextSHA: recording.TranscriptTextSHA(probe.state.Current), RestoreOriginal: true}
	if _, err := EditTranscriptText(t.Context(), probe, restore); err != nil || probe.state.Current != model || probe.writes != 2 {
		t.Fatalf("restore did not use model text: %+v, %v", probe.state, err)
	}
}
