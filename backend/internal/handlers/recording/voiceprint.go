package recording

import (
	"context"
	"errors"
	"slices"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type VoiceConsentCapabilities interface {
	CurrentConsent(context.Context) (recording.VoiceConsentState, error)
	RevokeConsent(context.Context, int64) error
}

func RevokeVoiceConsent(ctx context.Context, caps VoiceConsentCapabilities, input recording.RevokeVoiceInput) (recording.IdentifiedRecord, error) {
	state, err := caps.CurrentConsent(ctx)
	if err != nil {
		return recording.IdentifiedRecord{}, err
	}
	if input.ExpectedEpoch != state.Epoch {
		return recording.IdentifiedRecord{}, recording.ErrVoiceConsentChanged
	}
	if state.Authorized {
		err = caps.RevokeConsent(ctx, state.Epoch+1)
	}
	return recording.IdentifiedRecord{ID: state.ContactID}, err
}

type PurgeVoiceprintCapabilities interface {
	CurrentPurge(context.Context) (recording.VoicePurgeState, error)
	QueueVoiceprintPurge(context.Context, int64, int64) error
}

func PurgeRevokedVoiceprints(ctx context.Context, caps PurgeVoiceprintCapabilities, input recording.PurgeVoiceprintInput) (recording.PurgeVoiceprintResult, error) {
	if input.Confirmed == input.RetryOnly {
		return recording.PurgeVoiceprintResult{}, recording.ErrVoicePurgeConfirm
	}
	state, err := caps.CurrentPurge(ctx)
	if err != nil {
		return recording.PurgeVoiceprintResult{}, err
	}
	if state.ContactDeleting {
		return recording.PurgeVoiceprintResult{}, recording.ErrContactDeleting
	}
	if input.ExpectedEpoch != state.ConsentEpoch {
		return recording.PurgeVoiceprintResult{}, recording.ErrVoiceConsentChanged
	}
	// Retrying must never start a purge or extend it to another consent epoch.
	if input.RetryOnly && !state.HasPurgeRequest(input.ExpectedEpoch) {
		return recording.PurgeVoiceprintResult{}, recording.ErrVoiceConsentChanged
	}
	if state.ConsentEpoch <= 1 {
		return recording.PurgeVoiceprintResult{Status: recording.VoicePurgeSucceeded}, nil
	}
	var deleted int64
	if state.RequestedEpoch == state.ConsentEpoch {
		if !state.CanRetry {
			return recording.PurgeVoiceprintResult{Status: state.Status, DeletedVectors: state.DeletedVectors}, nil
		}
		deleted = state.DeletedVectors
	}
	if err := caps.QueueVoiceprintPurge(ctx, state.ConsentEpoch, deleted); err != nil {
		return recording.PurgeVoiceprintResult{}, err
	}
	return recording.PurgeVoiceprintResult{Status: string(recording.Queued), DeletedVectors: deleted}, nil
}

type ProcessVoicePurgeCapabilities interface {
	CurrentPurge(context.Context) (recording.VoicePurgeState, error)
	DeleteRevokedVoiceprintBatch(context.Context, recording.VoicePurgeJob) (int64, string, error)
	SaveVoiceprintPurgeBatch(context.Context, recording.VoicePurgeJob, recording.PurgeVoiceprintResult) error
}

func ProcessVoiceprintPurge(ctx context.Context, caps ProcessVoicePurgeCapabilities, input recording.VoicePurgeJob) (recording.PurgeVoiceprintResult, error) {
	state, err := caps.CurrentPurge(ctx)
	if err != nil {
		return recording.PurgeVoiceprintResult{}, err
	}
	if !state.CanProcess(input) {
		return recording.PurgeVoiceprintResult{Status: recording.VoicePurgeSkipped}, nil
	}
	deleted, next, err := caps.DeleteRevokedVoiceprintBatch(ctx, input)
	if err != nil {
		return recording.PurgeVoiceprintResult{}, err
	}
	status := recording.VoicePurgeSucceeded
	if next != "" {
		status = string(recording.Queued)
	}
	result := recording.PurgeVoiceprintResult{Status: status, DeletedVectors: state.DeletedVectors + deleted}
	input.Cursor = next
	if err := caps.SaveVoiceprintPurgeBatch(ctx, input, result); err != nil {
		return recording.PurgeVoiceprintResult{}, err
	}
	return result, nil
}

type VoiceprintCapabilities interface {
	LoadVoiceprint(context.Context, recording.VoiceprintJob) (recording.VoiceprintInput, recording.VoiceprintOutcome, error)
	ExtractVoiceprint(context.Context, recording.VoiceprintJob, recording.VoiceprintInput) (recording.VoiceprintSample, error)
	FinishVoiceprint(context.Context, recording.VoiceprintJob, recording.VoiceprintOutcome, recording.VoiceprintSample, recording.CaptureTimeline) (recording.VoiceprintOutcome, error)
}

func ProcessVoiceprint(ctx context.Context, caps VoiceprintCapabilities, request recording.VoiceprintJob) (recording.VoiceprintOutcome, error) {
	input, status, err := caps.LoadVoiceprint(ctx, request)
	if err == nil && status.NeedsFinalization() {
		return caps.FinishVoiceprint(ctx, request, status, recording.VoiceprintSample{}, input.Timeline)
	}
	if err != nil || status.Status != string(recording.Queued) {
		return status, err
	}
	sample, err := caps.ExtractVoiceprint(ctx, request, input)
	if ctx.Err() != nil {
		return recording.VoiceprintOutcome{}, ctx.Err()
	}
	outcome := recording.VoiceprintOutcome{Status: recording.VoiceRegistered}
	if err != nil {
		outcome = recording.VoiceprintOutcome{Status: string(recording.Failed), FailureCode: recording.VoiceExtractionFailed}
		var failure *recording.InferenceFailure
		if errors.As(err, &failure) {
			outcome.FailureCode = failure.Code
			if recording.VoiceProbeRejected(failure.Code) || failure.Code == recording.VoiceConfirmationConflict {
				outcome.Status = recording.VoiceRejected
			}
		}
	}
	if outcome.Status == recording.VoiceRegistered || outcome.Status == recording.VoiceRejected {
		probes := input.Probes
		if outcome.Status == recording.VoiceRegistered && input.IsConfirmationProbe(sample.Probe) &&
			!slices.Contains(probes, sample.Probe) {
			probes = append(slices.Clone(probes), sample.Probe)
		}
		if probes == nil {
			probes = []recording.VoiceProbe{}
		}
		outcome.Probes = &probes
	}
	return caps.FinishVoiceprint(ctx, request, outcome, sample, input.Timeline)
}
