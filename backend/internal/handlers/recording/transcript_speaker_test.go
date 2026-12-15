package recording

import (
	"context"
	"errors"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type segmentSpeakerProbe struct {
	current recording.SegmentSpeaker
	written string
	changes []recording.SpeakerEvidenceChange
}

func (p *segmentSpeakerProbe) LockSegmentSpeaker(context.Context, string) (recording.SegmentSpeaker, error) {
	return p.current, nil
}

func (*segmentSpeakerProbe) RequireRecordingSpeaker(_ context.Context, label string) error {
	if label != "1" {
		return recording.ErrSegmentSpeakerInvalid
	}
	return nil
}

func (*segmentSpeakerProbe) NewSpeakerLabel() string {
	return recording.ManualSpeakerLabel("manual-test-execution")
}

func (p *segmentSpeakerProbe) WriteSegmentSpeaker(_ context.Context, _, label string) error {
	p.written, p.current.Current = label, label
	return nil
}

func (p *segmentSpeakerProbe) InvalidateSpeakerEvidence(_ context.Context, change recording.SpeakerEvidenceChange) error {
	p.changes = append(p.changes, change)
	return nil
}

func TestReassignSegmentSpeakerPreservesModelAndInvalidatesOnlyChangedEvidence(t *testing.T) {
	probe := &segmentSpeakerProbe{current: recording.SegmentSpeaker{Current: "0", Original: "0", StartMS: 2500, EndMS: 4200}}
	edit := recording.SegmentSpeakerEdit{SegmentID: "segment-a", ExpectedSHA: recording.SegmentSpeakerSHA("0"), Mode: recording.SpeakerUseExisting, Speaker: "1"}
	if _, err := ReassignSegmentSpeaker(t.Context(), probe, edit); err != nil || probe.written != "1" || probe.current.Original != "0" {
		t.Fatalf("reassignment changed the model label: %+v, %v", probe, err)
	}
	if len(probe.changes) != 1 || probe.changes[0] != (recording.SpeakerEvidenceChange{Previous: "0", Next: "1", StartMS: 2500, EndMS: 4200}) {
		t.Fatalf("incorrect scope for changed voice evidence: %+v", probe.changes)
	}
	if _, err := ReassignSegmentSpeaker(t.Context(), probe, edit); !errors.Is(err, recording.ErrSegmentSpeakerConflict) || len(probe.changes) != 1 {
		t.Fatalf("stale reassignment changed evidence or state: %+v, %v", probe, err)
	}
	edit.ExpectedSHA, edit.Mode, edit.Speaker = recording.SegmentSpeakerSHA("1"), recording.SpeakerRestore, ""
	if _, err := ReassignSegmentSpeaker(t.Context(), probe, edit); err != nil || probe.written != "0" {
		t.Fatalf("model label was not restored: %+v, %v", probe, err)
	}
}

func TestConfirmingSpeakerRejectsSegmentWhenItsLocalGroupChanged(t *testing.T) {
	probe := &speakerCapabilities{current: recording.SpeakerAssignment{Label: "1", Revision: 0}}
	_, err := LabelSpeaker(t.Context(), probe, recording.SpeakerInput{SegmentID: "segment-a", ContactName: "新联系人", ExpectedSpeaker: "0"})
	if !errors.Is(err, recording.ErrSpeakerLabelChanged) || probe.newContactName != "" || len(probe.writes) != 0 {
		t.Fatalf("old segment label was used after reassignment: %+v, %v", probe, err)
	}
}
