package recording

import (
	"context"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestAdvanceContactDeletionPersistsProgressBeforeReportingCompletion(t *testing.T) {
	probe := &contactDeletionProbe{state: recording.ContactDeletionState{ContactID: "contact-a", Sequence: 4, Step: 3}}
	status, err := AdvanceContactDeletion(t.Context(), probe, recording.DeletionJob{Sequence: 3})
	if err != nil || status.Status != string(recording.Deleting) || probe.cleanups != 0 {
		t.Fatalf("stale delivery processed cleanup: receipt=%+v, err=%v, cleanups=%d", status, err, probe.cleanups)
	}
	probe.more = true
	status, err = AdvanceContactDeletion(t.Context(), probe, recording.DeletionJob{Sequence: 4})
	if err != nil || status.Status != string(recording.Deleting) || probe.state.Sequence != 5 || probe.state.Step != 3 {
		t.Fatalf("partial batch advanced the stage: receipt=%+v, err=%v, state=%+v", status, err, probe.state)
	}
	probe.more, probe.done = false, true
	status, err = AdvanceContactDeletion(t.Context(), probe, recording.DeletionJob{Sequence: 5})
	if err != nil || status.Status != recording.DeletionComplete || !probe.state.Complete || probe.state.Sequence != 6 {
		t.Fatalf("last batch did not persist completion: receipt=%+v, err=%v, state=%+v", status, err, probe.state)
	}
}

type contactDeletionProbe struct {
	state      recording.ContactDeletionState
	more, done bool
	cleanups   int
}

func (p *contactDeletionProbe) LoadContactDeletion(context.Context) (recording.ContactDeletionState, error) {
	return p.state, nil
}

func (p *contactDeletionProbe) CleanContactDeletion(context.Context, recording.ContactDeletionState) (bool, bool, error) {
	p.cleanups++
	return p.more, p.done, nil
}

func (p *contactDeletionProbe) SaveContactDeletion(_ context.Context, state recording.ContactDeletionState) error {
	p.state = state
	return nil
}
