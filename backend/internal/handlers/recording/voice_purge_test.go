package recording

import (
	"context"
	"errors"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestPurgeCanRequeueStalledConsentEpoch(t *testing.T) {
	cases := []struct {
		name          string
		state         recording.VoicePurgeState
		expectedEpoch int64
		queued        int64
		wantError     error
	}{
		{name: "first request", state: recording.VoicePurgeState{ConsentEpoch: 3}, expectedEpoch: 3, queued: 3},
		{name: "pending request", state: recording.VoicePurgeState{ConsentEpoch: 3, RequestedEpoch: 3, Status: string(recording.Queued)}, expectedEpoch: 3},
		{name: "stalled request", state: recording.VoicePurgeState{ConsentEpoch: 3, RequestedEpoch: 3, Status: string(recording.Queued), CanRetry: true, DeletedVectors: 80}, expectedEpoch: 3, queued: 3},
		{name: "new cutoff", state: recording.VoicePurgeState{ConsentEpoch: 5, RequestedEpoch: 3, Status: string(recording.Queued), DeletedVectors: 80}, expectedEpoch: 5, queued: 5},
		{name: "completed request", state: recording.VoicePurgeState{ConsentEpoch: 3, RequestedEpoch: 3, Status: recording.VoicePurgeSucceeded, DeletedVectors: 1}, expectedEpoch: 3},
		{name: "superseded consent", state: recording.VoicePurgeState{ConsentEpoch: 3, RequestedEpoch: 2, CanRetry: true}, expectedEpoch: 2, wantError: recording.ErrVoiceConsentChanged},
		{name: "deleted contact", state: recording.VoicePurgeState{ConsentEpoch: 3, ContactDeleting: true}, expectedEpoch: 3, wantError: recording.ErrContactDeleting},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe := &purgeRetryProbe{state: tc.state}
			result, err := PurgeRevokedVoiceprints(t.Context(), probe, recording.PurgeVoiceprintInput{Confirmed: true, ExpectedEpoch: tc.expectedEpoch})
			if !errors.Is(err, tc.wantError) || probe.queued != tc.queued {
				t.Fatalf("purge queued epoch %d, error %v", probe.queued, err)
			}
			if err == nil {
				want := recording.PurgeVoiceprintResult{Status: tc.state.Status, DeletedVectors: tc.state.DeletedVectors}
				if tc.queued != 0 {
					want.Status = string(recording.Queued)
					if tc.state.RequestedEpoch != tc.state.ConsentEpoch {
						want.DeletedVectors = 0
					}
				}
				if result != want || tc.queued != 0 && probe.deleted != want.DeletedVectors {
					t.Fatalf("purge result = %+v, queued count = %d, want %+v", result, probe.deleted, want)
				}
			}
		})
	}
}

type purgeRetryProbe struct {
	state   recording.VoicePurgeState
	queued  int64
	deleted int64
}

func TestAutomaticPurgeRetryCannotExpandPriorConsent(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		current, requested, expected int64
		status                       string
		stale, confirmed             bool
		queued                       int64
		want                         error
	}{
		{"no request", 3, 0, 3, recording.VoicePurgeIdle, false, false, 0, recording.ErrVoiceConsentChanged},
		{"no consent history", 1, 1, 1, "queued", true, false, 0, recording.ErrVoiceConsentChanged},
		{"newer consent", 5, 3, 3, "queued", true, false, 0, recording.ErrVoiceConsentChanged},
		{"cannot extend cutoff", 5, 3, 5, "queued", true, false, 0, recording.ErrVoiceConsentChanged},
		{"ambiguous command", 3, 3, 3, "queued", true, true, 0, recording.ErrVoicePurgeConfirm},
		{"still processing", 3, 3, 3, "queued", false, false, 0, nil},
		{"complete", 3, 3, 3, recording.VoicePurgeSucceeded, false, false, 0, nil},
		{"resume existing cutoff", 3, 3, 3, "queued", true, false, 3, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &purgeRetryProbe{state: recording.VoicePurgeState{ConsentEpoch: tc.current, RequestedEpoch: tc.requested,
				Status: tc.status, CanRetry: tc.stale, DeletedVectors: 80}}
			got, err := PurgeRevokedVoiceprints(t.Context(), probe, recording.PurgeVoiceprintInput{
				ExpectedEpoch: tc.expected, Confirmed: tc.confirmed, RetryOnly: true})
			if !errors.Is(err, tc.want) || probe.queued != tc.queued || (err == nil && got.DeletedVectors != 80) {
				t.Fatalf("result=%+v, queue=%d, error=%v", got, probe.queued, err)
			}
		})
	}
}

func (p *purgeRetryProbe) CurrentPurge(context.Context) (recording.VoicePurgeState, error) {
	return p.state, nil
}

func (p *purgeRetryProbe) QueueVoiceprintPurge(_ context.Context, cutoff, deleted int64) error {
	p.queued, p.deleted = cutoff, deleted
	return nil
}

func TestVoicePurgeCommitsBatchProgressBeforeContinuation(t *testing.T) {
	probe := &purgeBatchProbe{purgeRetryProbe: purgeRetryProbe{state: recording.VoicePurgeState{
		ConsentEpoch: 5, RequestedEpoch: 3, Status: string(recording.Queued), DeletedVectors: 80,
	}}, count: 10, next: "next-page"}
	job := recording.VoicePurgeJob{Cutoff: 3, Cursor: "previous-page"}
	result, err := ProcessVoiceprintPurge(t.Context(), probe, job)
	if err != nil || probe.read != job || probe.saved.Cursor != "next-page" || probe.saved.Cutoff != 3 ||
		result != (recording.PurgeVoiceprintResult{Status: string(recording.Queued), DeletedVectors: 90}) || probe.progress != result {
		t.Fatalf("continuation read %+v, save %+v, progress %+v, result %+v, error %v", probe.read, probe.saved, probe.progress, result, err)
	}

	probe.state.DeletedVectors, probe.count, probe.next = result.DeletedVectors, 3, ""
	result, err = ProcessVoiceprintPurge(t.Context(), probe, probe.saved)
	if err != nil || probe.saved.Cursor != "" || result != (recording.PurgeVoiceprintResult{Status: recording.VoicePurgeSucceeded, DeletedVectors: 93}) || probe.progress != result {
		t.Fatalf("final save %+v, progress %+v, result %+v, error %v", probe.saved, probe.progress, result, err)
	}
}

type purgeBatchProbe struct {
	purgeRetryProbe
	count       int64
	next        string
	read, saved recording.VoicePurgeJob
	progress    recording.PurgeVoiceprintResult
}

func (p *purgeBatchProbe) DeleteRevokedVoiceprintBatch(_ context.Context, job recording.VoicePurgeJob) (int64, string, error) {
	p.read = job
	return p.count, p.next, nil
}

func (p *purgeBatchProbe) SaveVoiceprintPurgeBatch(_ context.Context, job recording.VoicePurgeJob, result recording.PurgeVoiceprintResult) error {
	p.saved, p.progress = job, result
	return nil
}
