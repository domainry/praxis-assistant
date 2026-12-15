package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const (
	recordingSpeakersPrefix    = "funasr-nemotron-v3-recording-"
	recordingSpeakersOperation = inferenceTracer + ".recording_speakers"
	maxAlignmentMetadata       = 8 << 20
)

type speakerAlignmentSegment struct {
	StartMS int64   `json:"start_ms"`
	EndMS   int64   `json:"end_ms"`
	Speaker *string `json:"speaker_local_id"`
}

func (i *Inference) alignRecordingSpeakers(ctx context.Context, jobID string, audio io.ReaderAt, wavBytes, durationMS int64, transcript *recording.Transcript) error {
	if durationMS < 1 || durationMS > recording.MaxDurationMS ||
		wavBytes <= recording.WAVHeaderBytes || wavBytes > recording.MaxDurationMS*recording.PCMBytesPerSecond/1000+4096 {
		return inferenceFailure(recording.CodeInvalidAudio, "整场说话人分离需要有效的标准音频。")
	}
	segments := make([]speakerAlignmentSegment, len(transcript.Segments))
	for index, segment := range transcript.Segments {
		segments[index] = speakerAlignmentSegment{StartMS: segment.StartMS, EndMS: segment.EndMS, Speaker: segment.Speaker}
	}
	metadata, err := json.Marshal(segments)
	if err != nil || len(metadata) > maxAlignmentMetadata {
		return invalidTranscript()
	}
	ctx, cancel := context.WithTimeout(ctx, 19*time.Minute)
	defer cancel()
	waitedForStartup := false
	for attempt := 1; ; attempt++ {
		body := io.MultiReader(bytes.NewReader(metadata), io.NewSectionReader(audio, 0, wavBytes))
		err := i.requestRecordingSpeakers(ctx, jobID, body, len(metadata), wavBytes, durationMS, transcript)
		if err == nil {
			return nil
		}
		if err := i.waitForRetry(ctx, attempt, err, &waitedForStartup); err != nil {
			return err
		}
	}
}

func (i *Inference) requestRecordingSpeakers(ctx context.Context, jobID string, body io.Reader, metadataBytes int, wavBytes, durationMS int64, transcript *recording.Transcript) (err error) {
	endpoint := strings.TrimSuffix(i.endpoint, "/transcribe") + "/recording-speakers"
	request, err := i.newRequest(ctx, recordingSpeakersOperation, endpoint, jobID, "application/octet-stream", body)
	if err != nil {
		return err
	}
	expected := transcript.Configuration.SpeakerClustering
	request.Header.Set("X-Speaker-Clustering", expected)
	request.Header.Set("X-Segment-Metadata-Bytes", strconv.Itoa(metadataBytes))
	request.ContentLength = int64(metadataBytes) + wavBytes

	started := time.Now()
	defer func() { inferenceCallFinished(request, recordingSpeakersOperation, jobID, started, err) }()
	response, err := i.sendAudioRequest(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var result struct {
		Version      int       `json:"version"`
		Clustering   string    `json:"speaker_clustering"`
		ProcessingMS *int64    `json:"processing_ms"`
		Labels       []*string `json:"labels"`
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxAlignmentMetadata+1))
	if err != nil || len(raw) > maxAlignmentMetadata || json.Unmarshal(raw, &result) != nil ||
		result.Version != 1 || result.ProcessingMS == nil || *result.ProcessingMS < 0 ||
		*result.ProcessingMS > (19*time.Minute).Milliseconds() || len(result.Labels) != len(transcript.Segments) {
		return invalidTranscript()
	}
	if result.Clustering != expected {
		failure := recording.PublicFailure(recording.CodeAnalysisConfigurationChanged)
		return &failure
	}
	for index, label := range result.Labels {
		transcript.Segments[index].Speaker = label
	}
	if err := transcript.Prepare(durationMS); err != nil {
		return invalidTranscript()
	}
	transcript.ProcessingMS += *result.ProcessingMS
	return nil
}
