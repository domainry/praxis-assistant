package recording

import (
	"context"
	"errors"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type transcriptLayoutProbe struct {
	items   map[string]recording.LayoutSegment
	next    string
	sources []recording.LayoutSegment
	outputs []recording.LayoutSegment
}

func (*transcriptLayoutProbe) LockTranscriptLayout(context.Context) error { return nil }

func (p *transcriptLayoutProbe) LoadLayoutSegment(_ context.Context, id string) (recording.LayoutSegment, error) {
	if segment, ok := p.items[id]; ok {
		return segment, nil
	}
	return recording.LayoutSegment{}, recording.ErrTranscriptSegmentGone
}

func (p *transcriptLayoutProbe) RequireNextSegment(_ context.Context, _ recording.LayoutSegment, next string) error {
	if next != p.next {
		return recording.ErrTranscriptLayoutConflict
	}
	return nil
}

func (*transcriptLayoutProbe) RequireSplitCapacity(context.Context) error { return nil }

func (p *transcriptLayoutProbe) SaveLayout(_ context.Context, sources, outputs []recording.LayoutSegment) (recording.IdentifiedRecord, error) {
	p.sources, p.outputs = sources, outputs
	return recording.IdentifiedRecord{ID: "output-a"}, nil
}

func TestTranscriptSplitPreservesOriginalSourceAndAudioBoundaries(t *testing.T) {
	source := recording.LayoutSegment{ID: "segment-a", TranscriptID: "transcript-a", Speaker: "0", Text: "前半句，后半句。", StartMS: 400, EndMS: 3200}
	probe := &transcriptLayoutProbe{items: map[string]recording.LayoutSegment{source.ID: source}}
	edit := recording.TranscriptLayoutEdit{SegmentID: source.ID, ExpectedSHA: layoutSHA(source), Split: &recording.TranscriptSplit{AtMS: 1800, Left: "前半句。", Right: "后半句。"}}
	if _, err := EditTranscriptLayout(t.Context(), probe, edit); err != nil {
		t.Fatal(err)
	}
	if len(probe.sources) != 1 || probe.sources[0] != source || len(probe.outputs) != 2 || probe.outputs[0].StartMS != 400 ||
		probe.outputs[0].EndMS != 1800 || probe.outputs[1].StartMS != 1800 || probe.outputs[1].EndMS != 3200 ||
		probe.outputs[0].Speaker != source.Speaker || probe.outputs[1].Speaker != source.Speaker {
		t.Fatalf("split changed the source, speaker or boundaries: %+v", probe)
	}
	edit.Split.AtMS = source.EndMS
	if _, err := EditTranscriptLayout(t.Context(), probe, edit); !errors.Is(err, recording.ErrTranscriptLayoutInvalid) {
		t.Fatalf("edge split should fail: %v", err)
	}
}

func TestTranscriptMergeRejectsDifferentSpeakersAndStaleNeighbors(t *testing.T) {
	left := recording.LayoutSegment{ID: "segment-a", TranscriptID: "transcript-a", Speaker: "0", Text: "第一句。", StartMS: 400, EndMS: 1900}
	right := recording.LayoutSegment{ID: "segment-b", TranscriptID: left.TranscriptID, Speaker: "1", Text: "第二句。", StartMS: 2000, EndMS: 3300}
	probe := &transcriptLayoutProbe{items: map[string]recording.LayoutSegment{left.ID: left, right.ID: right}, next: right.ID}
	edit := recording.TranscriptLayoutEdit{SegmentID: left.ID, ExpectedSHA: layoutSHA(left), Merge: &recording.TranscriptMerge{NextID: right.ID, ExpectedSHA: layoutSHA(right)}}
	if _, err := EditTranscriptLayout(t.Context(), probe, edit); !errors.Is(err, recording.ErrTranscriptLayoutInvalid) || len(probe.outputs) != 0 {
		t.Fatalf("different speakers merged: %v", err)
	}
	right.Speaker = left.Speaker
	probe.items[right.ID] = right
	if _, err := EditTranscriptLayout(t.Context(), probe, edit); !errors.Is(err, recording.ErrTranscriptLayoutConflict) || len(probe.outputs) != 0 {
		t.Fatalf("stale neighbor snapshot merged: %v", err)
	}
	edit.Merge.ExpectedSHA = layoutSHA(right)
	probe.next = "another-segment"
	if _, err := EditTranscriptLayout(t.Context(), probe, edit); !errors.Is(err, recording.ErrTranscriptLayoutConflict) || len(probe.outputs) != 0 {
		t.Fatalf("non-adjacent segments merged: %v", err)
	}
	probe.next = right.ID
	if _, err := EditTranscriptLayout(t.Context(), probe, edit); err != nil || len(probe.sources) != 2 || len(probe.outputs) != 1 ||
		probe.outputs[0].Text != "第一句。\n第二句。" || probe.outputs[0].EndMS != right.EndMS {
		t.Fatalf("adjacent merge lost source evidence: %+v, %v", probe, err)
	}
}

func layoutSHA(segment recording.LayoutSegment) string {
	return recording.TranscriptLayoutSHA(segment.StartMS, segment.EndMS, segment.Text, segment.Speaker)
}
