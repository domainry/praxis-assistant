package recording

import (
	"context"
	"errors"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type VoiceMatchCapabilities interface {
	LoadMatch(context.Context, recording.VoiceMatchJob) (recording.VoiceMatchInput, recording.VoiceMatchOutcome, error)
	CompareVoice(context.Context, recording.VoiceMatchJob, recording.VoiceMatchInput) (recording.VoiceMatchResult, error)
	ReviewReference(context.Context, recording.VoiceMatchJob, recording.VoiceprintInput, recording.VoiceMatchResult) (bool, error)
	FinishMatch(context.Context, recording.VoiceMatchJob, recording.VoiceMatchResult) (recording.VoiceMatchOutcome, error)
}

func ProcessVoiceMatch(ctx context.Context, caps VoiceMatchCapabilities, request recording.VoiceMatchJob) (recording.VoiceMatchOutcome, error) {
	input, state, err := caps.LoadMatch(ctx, request)
	if err != nil || state.Status != string(recording.Queued) {
		if err == nil && state.Status == recording.VoiceMatchSkipped {
			return caps.FinishMatch(ctx, request, recording.VoiceMatchResult{Status: state.Status})
		}
		return state, err
	}
	ranked, err := caps.CompareVoice(ctx, request, input)
	if err == nil && ranked.CheckReference && ctx.Err() == nil {
		var conflict bool
		conflict, err = caps.ReviewReference(ctx, request, input.VoiceprintInput, ranked)
		if err == nil && conflict {
			// Preserve the evidence for listening and evaluation. A disputed
			// reference cannot be used as a shortcut to assign a contact.
			ranked.FailureCode = recording.VoiceReferenceConflict
		}
	}
	if ctx.Err() != nil {
		return recording.VoiceMatchOutcome{}, ctx.Err()
	}
	if err != nil {
		ranked = recording.VoiceMatchResult{Status: string(recording.Failed), FailureCode: recording.VoiceMatchUnavailable}
		var failure *recording.InferenceFailure
		if errors.As(err, &failure) {
			ranked.FailureCode = failure.Code
			if recording.VoiceProbeRejected(failure.Code) || failure.Code == recording.VoiceMatchStale {
				ranked.Status = recording.VoiceUnknown
			}
		}
	}
	return caps.FinishMatch(ctx, request, ranked)
}
