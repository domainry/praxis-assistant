package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const voiceConfirmationOperation = inferenceTracer + ".voice_confirmation"

func (pcm pcmRecording) confirmationBounds(input recording.VoiceprintInput, best recording.VoiceprintSample) (voiceBounds, bool) {
	anchor := input.Confirmation
	if !best.Measurement.ConfirmationGuard || anchor.SegmentID == "" ||
		(anchor.StartMS < best.Probe.EndMS && anchor.EndMS > best.Probe.StartMS) {
		return voiceBounds{}, false
	}
	// A 200 ms sustained lead needs three frames at the slowest 80 ms
	// model cadence. This duration never qualifies the utterance for enrollment.
	const minimum = 3 * 80 * recording.PCMSampleRate / 1000
	bounds, ok := voiceRangeBounds(pcm.samples, input.DurationMS, input.Timeline, anchor)
	return bounds, ok && bounds.end-bounds.start >= minimum
}

// The caller has already constrained each span to its original PCM, occasion
// and uninterrupted capture. Never include the intervening conversation.
func (pcm pcmRecording) confirmationExcerpt(bounds voiceBounds) (io.Reader, int64) {
	count := min(bounds.end-bounds.start, 5*recording.PCMSampleRate)
	start := bounds.start + (bounds.end-bounds.start-count)/2
	return io.NewSectionReader(pcm.source, pcm.offset+start*recording.PCMBytesPerSample,
		count*recording.PCMBytesPerSample), count
}

func (pcm pcmRecording) checkVoiceConfirmation(ctx context.Context, inference *Inference, jobID string,
	anchor, candidate voiceBounds, configuration recording.VoiceMeasurement) (err error) {
	return inference.checkVoicePair(ctx, jobID, voiceExcerpt{pcm, anchor}, voiceExcerpt{pcm, candidate}, configuration, "")
}

type voiceExcerpt struct {
	pcm    pcmRecording
	bounds voiceBounds
}

func (inference *Inference) checkVoicePair(ctx context.Context, jobID string, anchor, candidate voiceExcerpt,
	configuration recording.VoiceMeasurement, clustering string) (err error) {
	first, split := anchor.pcm.confirmationExcerpt(anchor.bounds)
	second, length := candidate.pcm.confirmationExcerpt(candidate.bounds)
	body := io.MultiReader(bytes.NewReader(captureWAVHeader(split+length)), first, second)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	endpoint := strings.TrimSuffix(inference.endpoint, "/v1/transcribe") + "/v1/voice-confirmation"
	request, err := inference.newRequest(ctx, voiceConfirmationOperation, endpoint, jobID, recording.AudioMIME, body)
	if err != nil {
		return err
	}
	request.ContentLength = recording.WAVHeaderBytes + (split+length)*recording.PCMBytesPerSample
	request.Header.Set("X-Voice-Confirmation-Samples", strconv.FormatInt(split, 10))
	started := time.Now()
	defer func() { inferenceCallFinished(request, voiceConfirmationOperation, jobID, started, err) }()
	response, err := inference.sendAudioRequest(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var result struct {
		Version         int    `json:"version"`
		GuardRevision   int    `json:"confirmation_revision"`
		Model           string `json:"model"`
		ModelRevision   string `json:"model_revision"`
		QualityRevision string `json:"quality_version"`
		Conflict        *bool  `json:"conflict"`
	}
	const limit = 4096
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &result) != nil ||
		result.Version != 1 || result.Conflict == nil {
		return inferenceFailure(recording.VoiceExtractionFailed, "标注发言的声纹复核结果无效。")
	}
	if clustering != "" && result.QualityRevision != "" {
		result.QualityRevision = voiceSelectionRevision(result.QualityRevision, clustering)
	}
	if result.GuardRevision != 2 || result.Model != configuration.Model.ID || result.ModelRevision != configuration.Model.Revision ||
		result.QualityRevision != configuration.QualityRevision {
		failure := recording.PublicFailure(recording.CodeVoiceConfigurationChanged)
		return &failure
	}
	if *result.Conflict {
		failure := recording.PublicFailure(recording.VoiceConfirmationConflict)
		return &failure
	}
	return nil
}

// The two recordings may use different devices. A conflict must survive
// reversing the excerpts, including the worker's exclusive-speech check.
func (s *Store) ReviewVoiceReference(ctx context.Context, inference *Inference, tenant, jobID string, input recording.VoiceprintInput,
	ranked recording.VoiceMatchResult, source recording.VoiceReferenceAudio) (bool, error) {
	ref := ranked.Best.Reference
	if !ranked.CheckReference || inference.matchProfile != nil || input.SpeakerClustering == "" ||
		input.AudioOwner == "" || input.AudioOwner != source.AudioOwner || source.RecordingID != ref.RecordingID ||
		source.RecordingID == input.RecordingID || source.StorageKey == input.StorageKey {
		return false, inferenceFailure(recording.VoiceMatchStale, "声纹样本的来源已失效。")
	}
	ctx = withInferenceRecording(ctx, input.RecordingID)
	enrolled, file, err := s.openVoiceSource(tenant, source.AnalysisInput, source.Timeline)
	if err != nil {
		return false, err
	}
	defer file.Close()
	probe, target, err := s.openVoiceSource(tenant, input.AnalysisInput, input.Timeline)
	if err != nil {
		return false, err
	}
	defer target.Close()
	anchor, okA := voiceProbeBounds(enrolled.samples, source.DurationMS, source.Timeline, source.Probe)
	candidate, okB := voiceProbeBounds(probe.samples, input.DurationMS, input.Timeline, ranked.Probe)
	if !okA || !okB {
		return false, inferenceFailure(recording.VoiceMatchStale, "声纹样本的来源区间已失效。")
	}
	configuration := recording.VoiceMeasurement{Model: ref.Model, QualityRevision: ref.QualityRevision}
	return inference.referenceConflict(ctx, jobID, voiceExcerpt{enrolled, anchor}, voiceExcerpt{probe, candidate}, configuration, input.SpeakerClustering)
}

func (i *Inference) referenceConflict(ctx context.Context, jobID string, first, second voiceExcerpt,
	configuration recording.VoiceMeasurement, clustering string) (bool, error) {
	waited := false
	for range 2 {
		for attempt := 1; ; attempt++ {
			err := i.checkVoicePair(ctx, jobID, first, second, configuration, clustering)
			if err == nil {
				return false, nil
			}
			var failure *recording.InferenceFailure
			if errors.As(err, &failure) && failure.Code == recording.VoiceConfirmationConflict {
				break
			}
			if err := i.waitForRetry(ctx, attempt, err, &waited); err != nil {
				return false, err
			}
		}
		first, second = second, first
	}
	return true, nil
}
