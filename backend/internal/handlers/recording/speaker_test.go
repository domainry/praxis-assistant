package recording

import (
	"context"
	"errors"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type speakerCapabilities struct {
	current           recording.SpeakerAssignment
	newContactName    string
	checkedContact    string
	writes            []recording.SpeakerAssignment
	confirmationID    string
	newSpeakerSegment string
}

func (s *speakerCapabilities) LoadSpeaker(context.Context, string) (recording.SpeakerAssignment, error) {
	return s.current, nil
}

func (s *speakerCapabilities) RequireContact(_ context.Context, id string) error {
	s.checkedContact = id
	return nil
}

func (s *speakerCapabilities) ResolveMatch(context.Context, string, string, int64) (string, error) {
	return "", recording.ErrVoiceMatchStale
}

func (s *speakerCapabilities) CreateContact(_ context.Context, name string, _ bool) (string, error) {
	s.newContactName = name
	return "new-contact", nil
}

func (s *speakerCapabilities) AssignUnknownSpeaker(_ context.Context, segmentID string) (string, error) {
	s.newSpeakerSegment = segmentID
	return recording.ManualSpeakerLabel("manual-action"), nil
}

func (s *speakerCapabilities) SaveSpeaker(_ context.Context, assignment recording.SpeakerAssignment) (string, error) {
	s.writes = append(s.writes, assignment)
	return "assignment", nil
}

func (s *speakerCapabilities) ScheduleVoiceprint(_ context.Context, _ recording.SpeakerAssignment, confirmationID string, _ bool) error {
	s.confirmationID = confirmationID
	return nil
}

func TestLabelSpeakerRejectsStaleIdentityBeforeCreatingContact(t *testing.T) {
	caps := &speakerCapabilities{current: recording.SpeakerAssignment{Label: "0", ContactID: "old-contact", Revision: 2}}
	_, err := LabelSpeaker(context.Background(), caps, recording.SpeakerInput{
		SegmentID: "segment", ExpectedSpeaker: "0", ContactName: "新联系人", ExpectedRevision: 1,
	})
	if !errors.Is(err, recording.ErrSpeakerLabelChanged) || caps.newContactName != "" || len(caps.writes) > 0 {
		t.Fatalf("stale command made changes: err=%v, caps=%+v", err, caps)
	}
}

func TestLabelSpeakerAssignsAndClearsTheSameRecordingLocalIdentity(t *testing.T) {
	ctx := context.Background()
	caps := &speakerCapabilities{current: recording.SpeakerAssignment{ID: "assignment", Label: "0"}}
	label, err := LabelSpeaker(ctx, caps, recording.SpeakerInput{SegmentID: "segment", ExpectedSpeaker: "0", ContactName: "  新联系人  "})
	if err != nil || label.ID != "segment" || caps.newContactName != "新联系人" || len(caps.writes) != 1 {
		t.Fatalf("new label: output=%+v, err=%v, caps=%+v", label, err, caps)
	}
	if caps.confirmationID != "segment" {
		t.Fatalf("scheduled with confirmation %q", caps.confirmationID)
	}
	assigned := caps.writes[0]
	if want := (recording.SpeakerAssignment{ID: "assignment", Label: "0", ContactID: "new-contact", Revision: 1}); assigned != want {
		t.Fatalf("saved assignment = %+v, want %+v", assigned, want)
	}
	caps.current = assigned
	_, err = LabelSpeaker(ctx, caps, recording.SpeakerInput{SegmentID: "segment", ExpectedSpeaker: "0", ExpectedRevision: 1})
	if err != nil || len(caps.writes) != 2 || caps.writes[1].ContactID != "" || caps.writes[1].Revision != 2 {
		t.Fatalf("clear label: err=%v, caps=%+v", err, caps)
	}
}

func TestLabelSpeakerAssignsOnlyTheSelectedUnknownUtterance(t *testing.T) {
	caps := &speakerCapabilities{}
	result, err := LabelSpeaker(t.Context(), caps, recording.SpeakerInput{
		SegmentID: "unknown-utterance", ContactID: "known-contact",
	})
	if err != nil || result.ID != "unknown-utterance" || caps.checkedContact != "known-contact" ||
		caps.newSpeakerSegment != result.ID || caps.confirmationID != result.ID || len(caps.writes) != 1 {
		t.Fatalf("direct label: result=%+v, err=%v, caps=%+v", result, err, caps)
	}
	if want := (recording.SpeakerAssignment{Label: recording.ManualSpeakerLabel("manual-action"), ContactID: "known-contact", Revision: 1}); caps.writes[0] != want {
		t.Fatalf("assignment = %+v, want %+v", caps.writes[0], want)
	}
}

func TestUnknownLabelRejectsAStaleOrUnusableConfirmation(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		input   recording.SpeakerInput
		current recording.SpeakerAssignment
		want    error
	}{
		{"assigned elsewhere", recording.SpeakerInput{SegmentID: "segment", ContactName: "新联系人"},
			recording.SpeakerAssignment{Label: "1"}, recording.ErrSpeakerLabelChanged},
		{"clearing unknown", recording.SpeakerInput{SegmentID: "segment"}, recording.SpeakerAssignment{}, recording.ErrInvalidSpeaker},
		{"candidate for unknown", recording.SpeakerInput{SegmentID: "segment", CandidateID: "candidate"},
			recording.SpeakerAssignment{}, recording.ErrInvalidSpeaker},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			caps := &speakerCapabilities{current: scenario.current}
			_, err := LabelSpeaker(t.Context(), caps, scenario.input)
			if !errors.Is(err, scenario.want) || caps.newSpeakerSegment != "" || caps.newContactName != "" ||
				len(caps.writes) != 0 || caps.confirmationID != "" {
				t.Fatalf("unsafe command affected data: err=%v, caps=%+v", err, caps)
			}
		})
	}
}
