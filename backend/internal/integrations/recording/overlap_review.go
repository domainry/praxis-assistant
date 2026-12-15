package recording

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const overlapReviewOperation = inferenceTracer + ".overlap_review"

func (s *Store) ReviewOverlap(ctx context.Context, inference *Inference, tenant string, input recording.AnalysisInput, atMS int64) (recording.OverlapReview, error) {
	var review recording.OverlapReview
	timeline := recording.CaptureTimeline{}
	if input.Source == recording.SourceMicrophone {
		var err error
		timeline, err = s.CaptureTimeline(tenant, input.AudioOwner, input.StorageKey)
		if err != nil {
			return review, inferenceFailure(recording.CodeAudioStorage, "无法读取录音的采集时间线。")
		}
	}
	file, _, err := s.Open(tenant, input.AudioOwner, input.StorageKey)
	if err != nil {
		return review, inferenceFailure(recording.CodeAudioStorage, "无法读取录音。")
	}
	defer file.Close()
	source, ok := file.(io.ReaderAt)
	if !ok {
		return review, inferenceFailure(recording.CodeAudioStorage, "无法定位录音的播放位置。")
	}
	pcm, err := openPCMRecording(source, input.WAVBytes)
	if err != nil || !timeline.Valid(pcm.samples) || abs64(sampleMillis(pcm.samples)-input.DurationMS) > 1 {
		return review, inferenceFailure(recording.CodeInvalidAudio, "无法解析标准音轨。")
	}
	start, end := overlapReviewBounds(atMS, pcm.samples, timeline)
	if end <= start {
		return review, inferenceFailure(recording.CodeOverlapReviewInvalid, "此播放位置缺少可检查的音频。")
	}
	const samplesPerMS = recording.PCMSampleRate / 1000
	review.StartMS, review.EndMS = start/samplesPerMS, sampleMillis(end)
	wav, size := voiceWave(pcm, start, end)
	ctx = withInferenceRecording(ctx, input.RecordingID)
	intervals, err := inference.reviewOverlap(ctx, input.RecordingID, wav, size, review.EndMS-review.StartMS)
	if err != nil {
		return review, err
	}
	for index := range intervals {
		intervals[index].StartMS += review.StartMS
		intervals[index].EndMS += review.StartMS
	}
	review.Intervals = intervals
	return review, nil
}

func overlapReviewBounds(atMS, samples int64, timeline recording.CaptureTimeline) (int64, int64) {
	const samplesPerMS = recording.PCMSampleRate / 1000
	const width = recording.MaxOverlapReviewMS * samplesPerMS
	focus := min(atMS*samplesPerMS, samples-1)
	left, right := timeline.ContinuousSampleBounds(focus/samplesPerMS, samples)
	// Snap the first sample forward to a whole millisecond so detector offsets
	// can be translated back without introducing audio from the previous span.
	left = sampleMillis(left) * samplesPerMS
	start := max(left, min(focus-width/2, right-width))
	start = max(left, start/samplesPerMS*samplesPerMS)
	return start, min(right, start+width)
}

func (i *Inference) reviewOverlap(ctx context.Context, recordingID string, wav io.Reader, size, durationMS int64) (_ []recording.AudioInterval, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	endpoint := strings.TrimSuffix(i.endpoint, "/v1/transcribe") + "/v1/overlap-review"
	request, err := i.newRequest(ctx, overlapReviewOperation, endpoint, recordingID, recording.AudioMIME, wav)
	if err != nil {
		return nil, err
	}
	request.ContentLength = size
	started := time.Now()
	defer func() { inferenceCallFinished(request, overlapReviewOperation, recordingID, started, err) }()
	response, err := i.sendAudioRequest(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var result struct {
		Version   int                       `json:"version"`
		Intervals []recording.AudioInterval `json:"intervals"`
	}
	const maxResponse = 8 << 10
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, &result) != nil ||
		result.Version != 1 || result.Intervals == nil {
		return nil, invalidTranscript()
	}
	var previousEnd int64
	for _, item := range result.Intervals {
		if item.StartMS < previousEnd || item.EndMS > durationMS || item.EndMS-item.StartMS < recording.MinOverlapReviewEventMS {
			return nil, invalidTranscript()
		}
		previousEnd = item.EndMS
	}
	return result.Intervals, nil
}
