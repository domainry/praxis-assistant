package recording

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func voiceSelectionRevision(quality, clustering string) string {
	return "capture-span-v1+selection-v13-" + digest(quality, clustering)[:32]
}

func (s *Store) ExtractVoiceprint(ctx context.Context, inference *Inference, tenant, jobID string, input recording.VoiceprintInput) (recording.VoiceprintSample, error) {
	ctx = withInferenceRecording(ctx, input.RecordingID)
	best, err := s.measureVoiceprint(ctx, inference, tenant, jobID, input)
	if err != nil {
		return best, err
	}
	encoded := encodeVoiceVector(best.Measurement.Coefficients)
	best.Vector, err = s.sealVoiceVector(tenant, jobID, encoded)
	clear(encoded)
	clear(best.Measurement.Coefficients)
	best.Measurement.Coefficients = nil
	if err != nil {
		return recording.VoiceprintSample{}, inferenceFailure(recording.VoiceVaultUnavailable, "暂时无法安全保存声纹。")
	}
	return best, nil
}

const maxPooledVoiceProbes = 16

type measuredVoiceTrack struct {
	Best   recording.VoiceprintSample
	Probes [][]float64
}

func (t *measuredVoiceTrack) Clear() {
	clear(t.Best.Measurement.Coefficients)
	for _, vec := range t.Probes {
		clear(vec)
	}
	t.Probes = nil
}

func (s *Store) measureVoiceprint(ctx context.Context, inference *Inference, tenant, jobID string, input recording.VoiceprintInput) (recording.VoiceprintSample, error) {
	track, err := s.measureVoiceprintTrack(ctx, inference, tenant, jobID, input, false)
	if err != nil {
		return recording.VoiceprintSample{}, err
	}
	for _, vec := range track.Probes {
		clear(vec)
	}
	return track.Best, nil
}

func (s *Store) measureVoiceprintTrack(ctx context.Context, inference *Inference, tenant, jobID string, input recording.VoiceprintInput, collectAll bool) (measuredVoiceTrack, error) {
	if len(input.Probes) == 0 {
		return measuredVoiceTrack{}, inferenceFailure(recording.VoiceNoCandidate, "没有足够长的单人发言。")
	}
	if input.SpeakerClustering == "" {
		return measuredVoiceTrack{}, inferenceFailure(recording.VoiceExtractionFailed, "缺少来源录音的说话人分离配置。")
	}
	pcm, file, err := s.openVoiceSource(tenant, input.AnalysisInput, input.Timeline)
	if err != nil {
		return measuredVoiceTrack{}, err
	}
	defer file.Close()

	track, err := pcm.measureVoiceCandidatesTrack(ctx, inference, jobID, input, collectAll)
	var failure *recording.InferenceFailure
	if errors.As(err, &failure) && failure.Code == recording.CodeVoiceConfigurationChanged && ctx.Err() == nil {
		return pcm.measureVoiceCandidatesTrack(ctx, inference, jobID, input, collectAll)
	}
	return track, err
}

func (pcm pcmRecording) measureVoiceCandidates(ctx context.Context, inference *Inference, jobID string, input recording.VoiceprintInput) (recording.VoiceprintSample, error) {
	track, err := pcm.measureVoiceCandidatesTrack(ctx, inference, jobID, input, false)
	if err != nil {
		return recording.VoiceprintSample{}, err
	}
	for _, vec := range track.Probes {
		clear(vec)
	}
	return track.Best, nil
}

func (pcm pcmRecording) measureVoiceCandidatesTrack(ctx context.Context, inference *Inference, jobID string, input recording.VoiceprintInput, collectAll bool) (_ measuredVoiceTrack, err error) {
	var best recording.VoiceprintSample
	var pooled [][]float64
	defer func() {
		if err != nil {
			clear(best.Measurement.Coefficients)
			for _, vec := range pooled {
				clear(vec)
			}
		}
	}()
	var configuration recording.VoiceMeasurement
	var speakerRejection string
	var selectedBounds voiceBounds
	hasTail := len(input.Probes) == 2 && input.Probes[1].IsTailOf(input.Probes[0])
	tailAllowed := false
	waitedForStartup := false
	for index := 0; index <= len(input.Probes); index++ {
		// Keep the first batch's winner for single-probe enrollment. For multi-segment
		// track matching (collectAll), continue up to maxPooledVoiceProbes clean turns.
		if !collectAll && index == recording.VoiceProbeBatchSize && best.Probe.SegmentID != "" {
			index = len(input.Probes)
		}
		if collectAll && index < len(input.Probes) && len(pooled) >= maxPooledVoiceProbes {
			index = len(input.Probes)
		}
		refining := index == len(input.Probes)
		var probe recording.VoiceProbe
		if refining {
			probe = input.ConfirmedProbe
			// Narrow an already qualified sample. Confirmation alone cannot
			// admit a disjoint interval or rescue a rejected sample.
			if best.Measurement.IsolatedPriorOverlap {
				break
			}
			if !best.Probe.CanNarrowToConfirmation(probe) {
				probe = input.OnsetProbe
				if best.Measurement.LowLevel || !best.Probe.CanTrimOnset(probe) || !pcm.activeVoiceOnset(best.Probe.StartMS) {
					break
				}
			}
		} else {
			probe = input.Probes[index]
		}
		tail := hasTail && index == 1
		if tail && !tailAllowed {
			continue
		}
		bounds, ok := voiceProbeBounds(pcm.samples, input.DurationMS, input.Timeline, probe)
		if !ok {
			continue
		}
		left, right := voiceContext(bounds.spanEnd-bounds.spanStart, bounds.start-bounds.spanStart, bounds.end-bounds.spanStart)
		left, right = left+bounds.spanStart, right+bounds.spanStart
		var measured recording.VoiceMeasurement
		for attempt := 1; ; attempt++ {
			wav, size := voiceWave(pcm, left, right)
			measured, err = inference.measureVoice(ctx, jobID, wav, size, bounds.start-left, bounds.end-left, hasTail && index == 0)
			if err == nil || refining {
				break
			}
			if err = inference.waitForRetry(ctx, attempt, err, &waitedForStartup); err != nil {
				break
			}
		}
		var rejection *recording.InferenceFailure
		if err != nil {
			if !errors.As(err, &rejection) || !recording.VoiceProbeRejected(rejection.Code) {
				if refining && ctx.Err() == nil {
					break
				}
				return measuredVoiceTrack{}, err
			}
		}
		if !measured.HasConfiguration() || (rejection == nil && !measured.ValidFor(probe)) {
			clear(measured.Coefficients)
			return measuredVoiceTrack{}, inferenceFailure(recording.VoiceExtractionFailed, "CAM++ 返回的声纹数据无效。")
		}
		if !configuration.HasConfiguration() {
			configuration = recording.VoiceMeasurement{Model: measured.Model, QualityRevision: measured.QualityRevision}
		} else if configuration.Model != measured.Model || configuration.QualityRevision != measured.QualityRevision {
			clear(measured.Coefficients)
			failure := recording.PublicFailure(recording.CodeVoiceConfigurationChanged)
			return measuredVoiceTrack{}, &failure
		}
		if rejection != nil {
			tailAllowed = index == 0 && rejection.Code == recording.VoiceSampleOverlap && measured.TailCheckAllowed
			switch rejection.Code {
			case recording.VoiceSampleOverlap, recording.VoiceSampleTurn:
				if speakerRejection != "" && speakerRejection != rejection.Code {
					speakerRejection = recording.VoiceSampleOverlapAndTurn
				} else {
					speakerRejection = rejection.Code
				}
			}
			continue
		}
		// The tail must independently demonstrate that the earlier overlap
		// was separated by a pause. A generic quality pass is insufficient.
		if tail && !(measured.LowLevel && measured.IsolatedPriorOverlap) {
			clear(measured.Coefficients)
			continue
		}
		measured.QualityRevision = voiceSelectionRevision(measured.QualityRevision, input.SpeakerClustering)
		if collectAll && !refining && !measured.LowLevel && len(pooled) < maxPooledVoiceProbes {
			cloned := append([]float64(nil), measured.Coefficients...)
			pooled = append(pooled, cloned)
		}
		if best.Probe.SegmentID == "" || preferVoiceMeasurement(measured, best.Measurement, refining) {
			clear(best.Measurement.Coefficients)
			best = recording.VoiceprintSample{Probe: probe, Measurement: measured}
			selectedBounds = bounds
		} else {
			clear(measured.Coefficients)
		}
	}
	if best.Probe.SegmentID == "" {
		if speakerRejection != "" {
			failure := recording.PublicFailure(speakerRejection)
			return measuredVoiceTrack{}, &failure
		}
		return measuredVoiceTrack{}, inferenceFailure(recording.VoiceSampleQuality, "未找到质量合格的单人发言。")
	}
	if confirmedBounds, check := pcm.confirmationBounds(input, best); check {
		for attempt := 1; ; attempt++ {
			err = pcm.checkVoiceConfirmation(ctx, inference, jobID, confirmedBounds, selectedBounds, configuration)
			if err == nil {
				break
			}
			if err = inference.waitForRetry(ctx, attempt, err, &waitedForStartup); err != nil {
				return measuredVoiceTrack{}, err
			}
		}
	}
	if len(pooled) == 0 && len(best.Measurement.Coefficients) > 0 {
		pooled = append(pooled, append([]float64(nil), best.Measurement.Coefficients...))
	}
	return measuredVoiceTrack{Best: best, Probes: pooled}, nil
}

func preferVoiceMeasurement(next, prior recording.VoiceMeasurement, refining bool) bool {
	if next.LowLevel != prior.LowLevel {
		return !next.LowLevel
	}
	return refining || float64(next.VoicedMS)*next.Quality > float64(prior.VoicedMS)*prior.Quality
}

// Match the 20 ms PCM activity floor used by voiceprint.pcm_quality. A pause
// on either side makes the original onset preferable. This is never a VAD
// substitute: both the original and the shorter probe must pass inference.
func (pcm pcmRecording) activeVoiceOnset(atMS int64) bool {
	const frameSamples = recording.PCMSampleRate * 20 / 1000
	const frameBytes = frameSamples * recording.PCMBytesPerSample
	const minimumEnergy = 180 * 180 * frameSamples
	const margin = recording.VoiceOnsetGuardMS * recording.PCMSampleRate / 1000
	at := atMS * recording.PCMSampleRate / 1000
	if at < margin || at+margin > pcm.samples {
		return false
	}
	window := make([]byte, 2*margin*recording.PCMBytesPerSample)
	if _, err := pcm.source.ReadAt(window, pcm.offset+(at-margin)*recording.PCMBytesPerSample); err != nil {
		return false
	}
	for len(window) >= frameBytes {
		if pcmEnergy(window[:frameBytes]) < minimumEnergy {
			return false
		}
		window = window[frameBytes:]
	}
	return true
}

func (s *Store) VoiceprintSampleAudio(tenant string, input recording.AnalysisInput, probe recording.VoiceProbe) ([]byte, error) {
	var timeline recording.CaptureTimeline
	if input.Source == recording.SourceMicrophone {
		var err error
		timeline, err = s.CaptureTimeline(tenant, input.AudioOwner, input.StorageKey)
		if err != nil {
			return nil, err
		}
	}
	pcm, file, err := s.openVoiceSource(tenant, input, timeline)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bounds, ok := voiceProbeBounds(pcm.samples, input.DurationMS, timeline, probe)
	if !ok {
		return nil, inferenceFailure(recording.VoiceMatchStale, "声纹样本的来源区间已失效。")
	}
	wav, size := voiceWave(pcm, bounds.start, bounds.end)
	clip := make([]byte, size)
	if _, err := io.ReadFull(wav, clip); err != nil {
		return nil, err
	}
	return clip, nil
}

func (s *Store) openVoiceSource(tenant string, input recording.AnalysisInput, timeline recording.CaptureTimeline) (pcmRecording, io.Closer, error) {
	file, _, err := s.Open(tenant, input.AudioOwner, input.StorageKey)
	if err != nil {
		return pcmRecording{}, nil, inferenceFailure(recording.CodeAudioStorage, "无法读取声纹来源录音。")
	}
	reader, ok := file.(io.ReaderAt)
	if !ok {
		file.Close()
		return pcmRecording{}, nil, inferenceFailure(recording.CodeAudioStorage, "无法定位声纹来源录音。")
	}
	pcm, err := openPCMRecording(reader, input.WAVBytes)
	if err != nil || abs64(sampleMillis(pcm.samples)-input.DurationMS) > 1 || !timeline.Valid(pcm.samples) {
		file.Close()
		return pcmRecording{}, nil, inferenceFailure(recording.CodeInvalidAudio, "声纹来源录音无效。")
	}
	return pcm, file, nil
}

type voiceBounds struct {
	spanStart, spanEnd, start, end int64
}

func voiceProbeBounds(samples, durationMS int64, timeline recording.CaptureTimeline, probe recording.VoiceProbe) (voiceBounds, bool) {
	if probe.Duration() < recording.MinVoiceSampleMS || probe.Duration() > recording.MaxVoiceSampleMS {
		return voiceBounds{}, false
	}
	return voiceRangeBounds(samples, durationMS, timeline, probe)
}

func voiceRangeBounds(samples, durationMS int64, timeline recording.CaptureTimeline, probe recording.VoiceProbe) (voiceBounds, bool) {
	if probe.StartMS < 0 || probe.EndMS > durationMS || probe.StartMS >= probe.EndMS || timeline.CrossesGap(probe.StartMS, probe.EndMS) {
		return voiceBounds{}, false
	}
	spanStart, spanEnd := timeline.ContinuousSampleBounds(probe.StartMS, samples)
	start := probe.StartMS * recording.PCMSampleRate / 1000
	end := min(spanEnd, probe.EndMS*recording.PCMSampleRate/1000)
	return voiceBounds{spanStart: spanStart, spanEnd: spanEnd, start: start, end: end}, start >= spanStart && end > start
}

func voiceWave(pcm pcmRecording, start, end int64) (io.Reader, int64) {
	samples := end - start
	size := samples * recording.PCMBytesPerSample
	pcmBytes := io.NewSectionReader(pcm.source, pcm.offset+start*recording.PCMBytesPerSample, size)
	return io.MultiReader(bytes.NewReader(captureWAVHeader(samples)), pcmBytes), size + recording.WAVHeaderBytes
}

func voiceContext(recordingSamples, start, end int64) (int64, int64) {
	const contextSamples = 10 * recording.PCMSampleRate // Pyannote's fixed inference window.
	if end-start >= contextSamples {
		return start, end
	}
	left := max(0, min((start+end-contextSamples)/2, recordingSamples-contextSamples))
	return left, min(left+contextSamples, recordingSamples)
}

func encodeVoiceVector(coefficients []float64) []byte {
	values := make([]byte, len(coefficients)*4)
	for index, coefficient := range coefficients {
		binary.LittleEndian.PutUint32(values[index*4:], math.Float32bits(float32(coefficient)))
	}
	return values
}

func (i *Inference) measureVoice(ctx context.Context, jobID string, audio io.Reader, size, start, end int64, checkParent bool) (_ recording.VoiceMeasurement, err error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	address := strings.TrimSuffix(i.endpoint, "/v1/transcribe") + "/v1/voiceprint"
	request, err := i.newRequest(ctx, voiceprintOperation, address, jobID, recording.AudioMIME, io.NopCloser(audio))
	if err != nil {
		return recording.VoiceMeasurement{}, err
	}
	request.ContentLength = size
	request.Header.Set("X-Voice-Probe", strconv.FormatInt(start, 10)+":"+strconv.FormatInt(end, 10))
	if checkParent {
		request.Header.Set("X-Voice-Check-Parent", "1")
	}
	started := time.Now()
	defer func() { inferenceCallFinished(request, voiceprintOperation, jobID, started, err) }()
	response, err := i.client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			failure := recording.PublicFailure(recording.CodeInferenceTimeout)
			return recording.VoiceMeasurement{}, &failure
		}
		if ctx.Err() != nil {
			return recording.VoiceMeasurement{}, ctx.Err()
		}
		return recording.VoiceMeasurement{}, inferenceFailure(recording.CodeInferenceUnavailable, "暂时无法连接语音推理服务。")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusUnprocessableEntity {
		return recording.VoiceMeasurement{}, decodeInferenceFailure(response.StatusCode, response.Body)
	}
	const maxMeasurementSize = 16 << 10
	data, err := io.ReadAll(io.LimitReader(response.Body, maxMeasurementSize+1))
	var result struct {
		Version              int       `json:"version"`
		Code                 string    `json:"code"`
		Model                string    `json:"model"`
		ModelRevision        string    `json:"model_revision"`
		QualityRevision      string    `json:"quality_version"`
		Quality              float64   `json:"quality"`
		VoicedMS             int64     `json:"voiced_ms"`
		LowLevel             bool      `json:"low_level"`
		IsolatedPriorOverlap bool      `json:"isolated_prior_overlap"`
		TailCheckAllowed     bool      `json:"tail_check_allowed"`
		ConfirmationGuard    bool      `json:"confirmation_guard"`
		Embedding            []float64 `json:"embedding"`
	}
	if err != nil || len(data) > maxMeasurementSize || json.Unmarshal(data, &result) != nil {
		return recording.VoiceMeasurement{}, inferenceFailure(recording.VoiceExtractionFailed, "CAM++ 返回的声纹数据无效。")
	}
	measurement := recording.VoiceMeasurement{
		Model: recording.ModelSnapshot{ID: result.Model, Revision: result.ModelRevision}, VoicedMS: result.VoicedMS,
		QualityRevision: result.QualityRevision, Quality: result.Quality, LowLevel: result.LowLevel, Coefficients: result.Embedding,
		IsolatedPriorOverlap: result.IsolatedPriorOverlap,
		TailCheckAllowed:     result.TailCheckAllowed,
		ConfirmationGuard:    result.ConfirmationGuard,
	}
	if response.StatusCode == http.StatusUnprocessableEntity {
		var code string
		switch result.Code {
		case "voice_sample_overlap":
			code = recording.VoiceSampleOverlap
		case "voice_sample_speaker_turn":
			code = recording.VoiceSampleTurn
		case "voice_sample_duration", "voice_sample_quiet", "voice_sample_clipped":
			code = recording.VoiceSampleQuality
		default:
			return recording.VoiceMeasurement{}, decodeInferenceFailure(response.StatusCode, bytes.NewReader(data))
		}
		if result.Version != 1 || !measurement.HasConfiguration() {
			return recording.VoiceMeasurement{}, inferenceFailure(recording.VoiceExtractionFailed, "声纹质检结果缺少有效的模型或质量规则版本。")
		}
		failure := recording.PublicFailure(code)
		return measurement, &failure
	}
	if result.Version != 1 {
		return recording.VoiceMeasurement{}, inferenceFailure(recording.VoiceExtractionFailed, "CAM++ 返回的声纹数据无效。")
	}
	return measurement, nil
}
