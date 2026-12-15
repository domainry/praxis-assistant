package recording

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"go.uber.org/zap"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const (
	analysisWindowSamples = 5 * 60 * recording.PCMSampleRate
	cutSearchSamples      = 10 * recording.PCMSampleRate
	windowOverlapSamples  = 2 * recording.PCMSampleRate
	quietProbeSamples     = recording.PCMSampleRate / 5
	quietProbeRMS         = 512
	windowCacheVersion    = "windows-v2"
	maxWindowCacheBytes   = 2 * maxTranscriptResponse
	windowRestartPrefix   = "restart-after-"
)

type pcmRecording struct {
	source  io.ReaderAt
	offset  int64
	samples int64
}

type analysisWindow struct {
	FirstSample int64
	LastSample  int64
	ReadFrom    int64
	ReadTo      int64
}

type analysisSpan struct {
	pcm                    pcmRecording
	start                  int64
	firstWindow, endWindow int
}

type analysisPlan []analysisSpan

type windowResult struct {
	Window     analysisWindow
	Transcript *recording.Transcript
}

type windowCheckpoint struct {
	Result json.RawMessage `json:"result"`
	SHA256 string          `json:"sha256"`
}

type inferenceWindowKey struct{}

type inferenceWindow struct {
	request     recording.AnalysisRequest
	window      analysisWindow
	recordingMS int64
	count       int
	try         int
}

func (item inferenceWindow) fields() []zap.Field {
	return []zap.Field{
		zap.String("analysis_job_id", item.request.JobID), zap.Int64("attempt", item.request.Attempt),
		zap.Int("window", item.request.Window), zap.Int("window_count", item.count),
		zap.Int64("window_start_ms", sampleMillis(item.window.FirstSample)), zap.Int64("window_end_ms", sampleMillis(item.window.LastSample)),
		zap.Int64("input_start_ms", sampleMillis(item.window.ReadFrom)), zap.Int64("input_end_ms", sampleMillis(item.window.ReadTo)),
	}
}

func (s *Store) AnalyzeWindow(ctx context.Context, inference *Inference, tenant string, request recording.AnalysisRequest, input recording.AnalysisInput) (recording.AnalysisStep, error) {
	ctx = withInferenceRecording(ctx, input.RecordingID)
	file, _, err := s.Open(tenant, input.AudioOwner, input.StorageKey)
	if err != nil {
		return recording.AnalysisStep{}, inferenceFailure(recording.CodeAudioStorage, "无法读取分析所需的标准音频。")
	}
	defer file.Close()
	reader, ok := file.(io.ReaderAt)
	if !ok {
		return recording.AnalysisStep{}, inferenceFailure(recording.CodeAudioStorage, "无法定位分析所需的标准音频。")
	}
	pcm, err := openPCMRecording(reader, input.WAVBytes)
	if err != nil || abs64(sampleMillis(pcm.samples)-input.DurationMS) > 1 {
		return recording.AnalysisStep{}, inferenceFailure(recording.CodeInvalidAudio, "标准音频大小与录音信息不一致。")
	}
	var timeline recording.CaptureTimeline
	if input.Source == recording.SourceMicrophone {
		timeline, err = s.CaptureTimeline(tenant, input.AudioOwner, input.StorageKey)
		if err != nil || !timeline.Valid(pcm.samples) {
			return recording.AnalysisStep{}, inferenceFailure(recording.CodeAudioStorage, "无法读取分析所需的采集时间线。")
		}
	}
	plan := pcm.planWindows(timeline.Gaps)
	count := plan.count()
	if request.Window < 0 || request.Window >= count {
		return recording.AnalysisStep{}, inferenceFailure(recording.CodeInvalidAudio, "转录窗口超出了录音范围。")
	}
	cacheRoot := filepath.Join(s.ownerDirectory(tenant, input.AudioOwner), input.StorageKey, "."+windowCacheVersion+"-"+digest(request.JobID)[:24])
	cache, generation, err := selectWindowCache(cacheRoot, request)
	if err != nil {
		return recording.AnalysisStep{}, inferenceFailure(recording.CodeAudioStorage, "无法读取转录窗口缓存。")
	}
	index, window, err := plan.firstMissingWindow(ctx, cache, request)
	if err != nil {
		return recording.AnalysisStep{FailedWindow: &index}, err
	}
	if index < count {
		current := request
		current.Window = index
		if err := pcm.saveWindow(ctx, inference, cache, inferenceWindow{request: current, window: window, count: count}); err != nil {
			return recording.AnalysisStep{FailedWindow: &index}, err
		}
		current.Window++
		next, _, err := plan.firstMissingWindow(ctx, cache, current)
		if err != nil {
			return recording.AnalysisStep{FailedWindow: &next}, err
		}
		if next < count {
			return recording.AnalysisStep{NextWindow: next, CacheGeneration: generation, Repair: request.Repair}, nil
		}
	}
	step, err := plan.mergeWindows(cache, input.DurationMS, !request.Repair)
	step.CacheGeneration = generation
	if err == nil && step.Transcript != nil && strings.HasPrefix(step.Transcript.Configuration.SpeakerClustering, recordingSpeakersPrefix) {
		err = inference.alignRecordingSpeakers(ctx, request.JobID, reader, input.WAVBytes, input.DurationMS, step.Transcript)
		if err != nil {
			step.Transcript = nil
		}
	}
	if step.Repair {
		logging.FromContext(ctx).Info("recording_analysis_cache_repair_queued",
			zap.String("recording_id", input.RecordingID), zap.String("analysis_job_id", request.JobID),
			zap.Int64("attempt", request.Attempt), zap.Int("first_window", step.NextWindow))
	}
	var failure *recording.InferenceFailure
	if errors.As(err, &failure) && failure.Code == recording.CodeAnalysisConfigurationChanged {
		if markErr := markWindowConfigurationChange(cacheRoot, request.Attempt); markErr != nil {
			return step, inferenceFailure(recording.CodeAudioStorage, "无法保存转录窗口的配置变更。")
		}
	}
	step.Timeline = timeline
	return step, err
}

func selectWindowCache(root string, request recording.AnalysisRequest) (string, int64, error) {
	generation := request.CacheGeneration
	if request.Window == 0 && !request.Repair {
		// A retry selects its cache once. Subsequent windows carry that choice
		// in their task payload so interrupted workers cannot redirect them.
		entries, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", 0, err
		}
		for _, entry := range entries {
			value, marked := strings.CutPrefix(entry.Name(), windowRestartPrefix)
			if !marked || !entry.Type().IsRegular() {
				continue
			}
			failedAttempt, err := strconv.ParseInt(value, 10, 64)
			if err == nil && failedAttempt > generation && failedAttempt < request.Attempt {
				generation = failedAttempt
			}
		}
	}
	if generation == 0 {
		return root, generation, nil
	}
	return filepath.Join(root, "after-attempt-"+strconv.FormatInt(generation, 10)), generation, nil
}

func markWindowConfigurationChange(root string, attempt int64) error {
	marker := filepath.Join(root, windowRestartPrefix+strconv.FormatInt(attempt, 10))
	file, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return syncCaptureDirectory(root)
}

func (plan analysisPlan) firstMissingWindow(ctx context.Context, cache string, request recording.AnalysisRequest) (index int, missing analysisWindow, err error) {
	count := plan.count()
	defer func() {
		if index > request.Window {
			id, _ := ctx.Value(inferenceRecordingKey{}).(string)
			logging.FromContext(ctx).Info("recording_analysis_windows_reused",
				zap.String("recording_id", id), zap.String("analysis_job_id", request.JobID), zap.Int64("attempt", request.Attempt),
				zap.Int("first_window", request.Window), zap.Int("last_window", index-1), zap.Int("window_count", count),
			)
		}
	}()
	for index = request.Window; index < count; index++ {
		window, err := plan.window(index)
		if err != nil {
			return index, analysisWindow{}, inferenceFailure(recording.CodeInvalidAudio, "无法读取转录窗口。")
		}
		if _, err := readWindowResult(cache, index, window); err != nil {
			if repairableWindowCache(err) {
				return index, window, nil
			}
			return index, analysisWindow{}, inferenceFailure(recording.CodeAudioStorage, "无法读取已保存的转录窗口。")
		}
	}
	return count, analysisWindow{}, nil
}

func (pcm pcmRecording) saveWindow(ctx context.Context, inference *Inference, cache string, item inferenceWindow) (err error) {
	started := time.Now()
	phase, outcome := "transcribe", "saved"
	defer func() {
		id, _ := ctx.Value(inferenceRecordingKey{}).(string)
		fields := append(item.fields(), zap.String("recording_id", id), zap.String("phase", phase), zap.Int64("duration_ms", time.Since(started).Milliseconds()))
		if err != nil {
			outcome = "failed"
			failure := recording.InferenceFailureNotice(err)
			fields = append(fields, zap.String("error_code", failure.Code), zap.String("error_message", failure.Message))
		}
		logging.FromContext(ctx).Info("recording_analysis_window_finished", append(fields, zap.String("outcome", outcome))...)
	}()
	result, err := pcm.transcribeWindow(ctx, inference, item)
	if err != nil {
		return err
	}
	phase = "write_result"
	if err := writeWindowResult(cache, item.request.Window, result); err != nil {
		return inferenceFailure(recording.CodeAudioStorage, "无法保存转录窗口结果。")
	}
	if len(result.Transcript.Segments) == 0 {
		outcome = "silent"
	}
	return nil
}

func (plan analysisPlan) mergeWindows(cache string, durationMS int64, allowRepair bool) (recording.AnalysisStep, error) {
	var merge recording.TranscriptMerger
	// Each window contributes its owned interval and actual inference input in playback time.
	bounds := make([]int64, 0, plan.count()*4)
	for index := 0; index < plan.count(); index++ {
		window, err := plan.window(index)
		if err != nil {
			return recording.AnalysisStep{FailedWindow: &index}, err
		}
		result, err := readWindowResult(cache, index, window)
		if err != nil {
			if allowRepair && repairableWindowCache(err) {
				return recording.AnalysisStep{NextWindow: index, Repair: true}, nil
			}
			return recording.AnalysisStep{FailedWindow: &index}, inferenceFailure(recording.CodeAudioStorage, "无法读取已保存的转录窗口。")
		}
		merged := recording.TranscriptWindow{
			StartMS: sampleMillis(window.FirstSample), EndMS: min(sampleMillis(window.LastSample), durationMS),
			ReadMS: sampleMillis(window.ReadFrom), ReadUntilMS: sampleMillis(window.ReadTo), Speech: result.Transcript,
		}
		if err := merge.Add(merged); err != nil {
			return recording.AnalysisStep{FailedWindow: &index}, err
		}
		bounds = append(bounds, merged.StartMS, merged.EndMS, merged.ReadMS, merged.ReadUntilMS)
	}
	if len(merge.Transcript.Segments) == 0 {
		return recording.AnalysisStep{}, inferenceFailure(recording.CodeNoSpeech, "录音中没有检测到可转录的语音。")
	}
	if err := merge.Transcript.Prepare(durationMS); err != nil {
		return recording.AnalysisStep{}, invalidTranscript()
	}
	return recording.AnalysisStep{Transcript: &merge.Transcript, WindowBoundsMS: bounds}, nil
}

func repairableWindowCache(err error) bool {
	var failure *recording.InferenceFailure
	return errors.Is(err, os.ErrNotExist) || (errors.As(err, &failure) && failure.Code == recording.CodeInvalidTranscript)
}

func (pcm pcmRecording) planWindows(gaps []recording.CaptureGap) analysisPlan {
	plan := make(analysisPlan, 0, len(gaps)+1)
	var start int64
	firstWindow := 0
	appendSpan := func(end int64) {
		samples := end - start
		count := int((samples + analysisWindowSamples - 1) / analysisWindowSamples)
		plan = append(plan, analysisSpan{
			pcm:   pcmRecording{source: pcm.source, offset: pcm.offset + start*recording.PCMBytesPerSample, samples: samples},
			start: start, firstWindow: firstWindow, endWindow: firstWindow + count,
		})
		start, firstWindow = end, firstWindow+count
	}
	// Capture gaps use the compressed playback timeline. Audio on either side
	// must reach inference separately, including the usual overlap context.
	for _, gap := range gaps {
		if start < gap.AfterSamples && gap.AfterSamples < pcm.samples {
			appendSpan(gap.AfterSamples)
		}
	}
	appendSpan(pcm.samples)
	return plan
}

func (plan analysisPlan) count() int {
	return plan[len(plan)-1].endWindow
}

func (plan analysisPlan) window(index int) (analysisWindow, error) {
	position := sort.Search(len(plan), func(i int) bool { return index < plan[i].endWindow })
	span := plan[position]
	window, err := span.pcm.window(index-span.firstWindow, span.endWindow-span.firstWindow)
	if err != nil {
		return analysisWindow{}, err
	}
	window.FirstSample += span.start
	window.LastSample += span.start
	window.ReadFrom += span.start
	window.ReadTo += span.start
	return window, nil
}

func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func sampleMillis(samples int64) int64 {
	return (samples*1000 + recording.PCMSampleRate - 1) / recording.PCMSampleRate
}

func openPCMRecording(source io.ReaderAt, fileBytes int64) (pcmRecording, error) {
	var head [12]byte
	if _, err := source.ReadAt(head[:], 0); err != nil {
		return pcmRecording{}, err
	}
	if string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" || int64(binary.LittleEndian.Uint32(head[4:]))+8 != fileBytes {
		return pcmRecording{}, fmt.Errorf("invalid WAV header")
	}
	var ready bool
	for position := int64(len(head)); position+8 <= fileBytes; {
		var header [8]byte
		if _, err := source.ReadAt(header[:], position); err != nil {
			return pcmRecording{}, err
		}
		size := int64(binary.LittleEndian.Uint32(header[4:]))
		start := position + int64(len(header))
		if start+size > fileBytes {
			return pcmRecording{}, fmt.Errorf("truncated WAV chunk")
		}
		switch string(header[:4]) {
		case "fmt ":
			var format [16]byte
			if size < int64(len(format)) {
				return pcmRecording{}, fmt.Errorf("invalid PCM format header")
			}
			if _, err := source.ReadAt(format[:], start); err != nil {
				return pcmRecording{}, err
			}
			ready = binary.LittleEndian.Uint16(format[0:]) == 1 && binary.LittleEndian.Uint16(format[2:]) == 1 &&
				binary.LittleEndian.Uint32(format[4:]) == recording.PCMSampleRate && binary.LittleEndian.Uint16(format[14:]) == 16 &&
				binary.LittleEndian.Uint16(format[12:]) == recording.PCMBytesPerSample
		case "data":
			if ready && size > 0 && size%recording.PCMBytesPerSample == 0 {
				var last [1]byte
				if _, err := source.ReadAt(last[:], start+size-1); err != nil {
					return pcmRecording{}, err
				}
				return pcmRecording{source: source, offset: start, samples: size / recording.PCMBytesPerSample}, nil
			}
			return pcmRecording{}, fmt.Errorf("unsupported or empty PCM data")
		}
		position = start + size + size%2
	}
	return pcmRecording{}, fmt.Errorf("missing WAV data")
}

func (pcm pcmRecording) window(index, count int) (analysisWindow, error) {
	start, end := int64(0), pcm.samples
	var err error
	if index > 0 {
		start, err = pcm.quietCut(int64(index) * analysisWindowSamples)
		if err != nil {
			return analysisWindow{}, err
		}
	}
	if index+1 < count {
		end, err = pcm.quietCut(int64(index+1) * analysisWindowSamples)
		if err != nil {
			return analysisWindow{}, err
		}
	}
	return analysisWindow{
		FirstSample: start, LastSample: end,
		ReadFrom: max(0, start-windowOverlapSamples), ReadTo: min(pcm.samples, end+windowOverlapSamples),
	}, nil
}

func pcmEnergy(data []byte) int64 {
	var energy int64
	for i := 0; i < len(data); i += recording.PCMBytesPerSample {
		value := int64(int16(binary.LittleEndian.Uint16(data[i:])))
		energy += value * value
	}
	return energy
}

func (pcm pcmRecording) quietCut(target int64) (int64, error) {
	lower, upper := target-cutSearchSamples, min(target+cutSearchSamples, pcm.samples-quietProbeSamples)
	if upper < lower {
		return target, nil
	}
	data := make([]byte, (upper-lower+quietProbeSamples)*recording.PCMBytesPerSample)
	if _, err := pcm.source.ReadAt(data, pcm.offset+lower*recording.PCMBytesPerSample); err != nil {
		return 0, err
	}
	best := target
	bestEnergy := int64(quietProbeRMS * quietProbeRMS * quietProbeSamples)
	for start := lower; start <= upper; start += quietProbeSamples {
		at := (start - lower) * recording.PCMBytesPerSample
		probe := data[at : at+quietProbeSamples*recording.PCMBytesPerSample]
		energy := pcmEnergy(probe)
		cut := start + quietProbeSamples/2
		if energy < bestEnergy || (energy == bestEnergy && abs64(cut-target) < abs64(best-target)) {
			bestEnergy, best = energy, cut
		}
	}
	return best, nil
}

func (pcm pcmRecording) transcribeWindow(ctx context.Context, inference *Inference, item inferenceWindow) (windowResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 23*time.Minute)
	defer cancel()
	request, window := item.request, item.window
	item.recordingMS = sampleMillis(pcm.samples)
	samples := window.ReadTo - window.ReadFrom
	offset, size := pcm.offset+window.ReadFrom*recording.PCMBytesPerSample, samples*recording.PCMBytesPerSample
	waitedForStartup := false
	for attempt := 1; ; attempt++ {
		audio := io.MultiReader(bytes.NewReader(captureWAVHeader(samples)), io.NewSectionReader(pcm.source, offset, size))
		item.try = attempt
		callCtx := context.WithValue(ctx, inferenceWindowKey{}, item)
		result, err := inference.Transcribe(callCtx, fmt.Sprintf("%s.%d", request.JobID, request.Window), audio, size+recording.WAVHeaderBytes, sampleMillis(samples))
		if err == nil {
			return windowResult{Window: window, Transcript: &result}, nil
		}
		var failure *recording.InferenceFailure
		if errors.As(err, &failure) && failure.Code == recording.CodeNoSpeech {
			return windowResult{Window: window, Transcript: &result}, nil
		}
		if err := inference.waitForRetry(ctx, attempt, err, &waitedForStartup); err != nil {
			return windowResult{}, err
		}
	}
}

func readWindowResult(directory string, index int, expected analysisWindow) (windowResult, error) {
	file, err := os.Open(filepath.Join(directory, fmt.Sprintf("%04d.json", index)))
	if err != nil {
		return windowResult{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxWindowCacheBytes+1))
	if err != nil {
		return windowResult{}, invalidTranscript()
	}
	var checkpoint windowCheckpoint
	if len(data) > maxWindowCacheBytes || json.Unmarshal(data, &checkpoint) != nil || checkpoint.SHA256 != digest(string(checkpoint.Result)) {
		return windowResult{}, invalidTranscript()
	}
	var result windowResult
	if json.Unmarshal(checkpoint.Result, &result) != nil || result.Window != expected || result.Transcript == nil {
		return windowResult{}, invalidTranscript()
	}
	if err := result.Transcript.PrepareWindow(sampleMillis(expected.ReadTo - expected.ReadFrom)); err != nil {
		return windowResult{}, invalidTranscript()
	}
	return result, nil
}

func writeWindowResult(directory string, index int, result windowResult) error {
	payload, err := json.Marshal(result)
	if err != nil {
		return err
	}
	checkpoint := windowCheckpoint{Result: payload, SHA256: digest(string(payload))}
	if err := os.Mkdir(directory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := syncCaptureDirectory(filepath.Dir(directory)); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".window-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(checkpoint); err != nil {
		file.Close()
		return err
	}
	err = file.Sync()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(directory, fmt.Sprintf("%04d.json", index))); err != nil {
		return err
	}
	return syncCaptureDirectory(directory)
}
