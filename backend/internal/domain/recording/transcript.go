package recording

import (
	"errors"
	"sort"
	"strconv"
	"strings"
)

const (
	MaxTranscriptSegments            = 64_000
	MaxWindowSegments                = 20_000
	CodeInferenceUnavailable         = "recorder.inference_unavailable"
	CodeInferenceBusy                = "recorder.inference_busy"
	CodeInferenceTimeout             = "recorder.inference_timeout"
	CodeInferenceFailed              = "recorder.inference_failed"
	CodeNoSpeech                     = "recorder.no_speech"
	CodeInvalidTranscript            = "recorder.transcript_invalid"
	CodeAnalysisConfigurationChanged = "recorder.analysis_configuration_changed"
)

var ErrInvalidTranscript = errors.New("模型返回的转录或时间戳无效。")

const (
	Analyze                   = "recording.analyze"
	AnalyzeAudit              = "recorder.recording_analysis_finished"
	AnalyzeRevision           = "11"
	FieldWindowBoundsMS       = "window_bounds_ms"
	TranscriptObject          = "transcript"
	TranscriptSegmentObject   = "transcript_segment"
	FieldAudioOwner           = "audio_owner"
	FieldTranscript           = "transcript"
	FieldModelID              = "model_id"
	FieldModelRevision        = "model_revision"
	FieldInferenceMS          = "inference_ms"
	FieldVADID                = "vad_model_id"
	FieldVADRevision          = "vad_model_revision"
	FieldPunctuationID        = "punctuation_model_id"
	FieldPunctuationRevision  = "punctuation_model_revision"
	FieldSpeakerID            = "speaker_model_id"
	FieldSpeakerRevision      = "speaker_model_revision"
	FieldSpeakerClustering    = "speaker_clustering"
	FieldBatchSeconds         = "batch_seconds"
	FieldStartMS              = "start_ms"
	FieldEndMS                = "end_ms"
	TranscriptPositionQuery   = "recording.transcript_position"
	TranscriptSourceQuery     = "recording.transcript_source"
	TranscriptSuccessorQuery  = "recording.transcript_successor"
	FieldVisibleSegmentCount  = "visible_count"
	FieldText                 = "text"
	FieldSpeakerLabel         = "speaker_label"
	FieldModelText            = "model_text"
	FieldOriginalSpeakerLabel = "model_speaker_label"
	FieldConfidence           = "confidence"
)

type InferenceFailure struct {
	Code    string
	Message string
}

func (f *InferenceFailure) Error() string { return f.Message }

type AnalysisRequest struct {
	JobID           string `json:"job_id"`
	Window          int    `json:"window,omitempty"`
	Attempt         int64  `json:"attempt"`
	Begin           bool   `json:"begin,omitempty"`
	CacheGeneration int64  `json:"cache_generation,omitempty"`
	Repair          bool   `json:"repair,omitempty"`
}

type AnalysisStep struct {
	NextWindow      int
	CacheGeneration int64
	Repair          bool
	Transcript      *Transcript
	FailedWindow    *int
	Timeline        CaptureTimeline
	WindowBoundsMS  []int64
}

type RetryAnalysisRequest struct {
	RecordingID     string `json:"recording_id"`
	ExpectedAttempt int64  `json:"expected_attempt"`
}

type AnalysisInput struct {
	RecordingID string
	Source      string
	AudioOwner  string
	StorageKey  string
	WAVBytes    int64
	DurationMS  int64
	Status      Status
	Attempts    int64
}

type AnalysisOutcome struct {
	Status         Status  `json:"status"`
	FailureCode    string  `json:"failure_code,omitempty"`
	WindowBoundsMS []int64 `json:"window_bounds_ms,omitempty"`
}

func (input AnalysisInput) CanProcess() bool {
	return input.Status == Queued || input.Status == Running
}

func (input AnalysisInput) Matches(request AnalysisRequest) bool {
	return input.CanProcess() && input.Attempts == request.Attempt && (!request.Begin || input.Status == Queued)
}

func FailedAnalysis(cause error) AnalysisOutcome {
	return AnalysisOutcome{Status: Failed, FailureCode: InferenceFailureNotice(cause).Code}
}

type ModelSnapshot struct {
	ID       string
	Revision string
}

type TranscriptConfiguration struct {
	VAD               ModelSnapshot
	Punctuation       ModelSnapshot
	Speaker           ModelSnapshot
	SpeakerClustering string
	BatchSeconds      int64
	SentenceTimestamp bool
	ReturnSpeaker     bool
}

type Transcript struct {
	Model         ModelSnapshot
	Configuration TranscriptConfiguration
	ProcessingMS  int64
	Segments      []SpeechSegment
}

type SpeechSegment struct {
	StartMS    int64
	EndMS      int64
	Text       string
	Speaker    *string
	Confidence *float64
}

func (s SpeechSegment) fitsWindow(durationMS int64) bool {
	return (AudioInterval{s.StartMS, s.EndMS}).within(0, durationMS)
}

func (c TranscriptConfiguration) hasValidModels() bool {
	puncOK := c.Punctuation.valid() || (c.Punctuation.ID == "" && c.Punctuation.Revision == "")
	return c.VAD.valid() && puncOK && c.Speaker.valid() && fieldText(c.SpeakerClustering).nonBlank(100)
}

func (c TranscriptConfiguration) supportsDiarization() bool {
	return c.BatchSeconds > 0 && c.SentenceTimestamp && c.ReturnSpeaker
}

func (t Transcript) validTiming(durationMS int64) bool {
	return durationMS > 0 && durationMS <= MaxCaptureDurationMS && t.ProcessingMS >= 0
}

func (t *Transcript) Prepare(durationMS int64) error {
	if len(t.Segments) == 0 {
		return ErrInvalidTranscript
	}
	return t.PrepareWindow(durationMS)
}

// PrepareWindow validates a completed analysis window, including a silent window with model evidence.
func (t *Transcript) PrepareWindow(durationMS int64) error {
	config := t.Configuration
	if !t.validTiming(durationMS) || !t.Model.valid() || !config.hasValidModels() ||
		!config.supportsDiarization() || len(t.Segments) > MaxTranscriptSegments {
		return ErrInvalidTranscript
	}
	for i := range t.Segments {
		segment := &t.Segments[i]
		segment.Text = strings.TrimSpace(segment.Text)
		if !segment.fitsWindow(durationMS) ||
			!fieldText(segment.Text).nonBlank(MaxTranscriptTextLength) || !validSpeaker(segment.Speaker) || !segment.validConfidence() {
			return ErrInvalidTranscript
		}
	}
	sort.SliceStable(t.Segments, func(i, j int) bool {
		left, right := t.Segments[i], t.Segments[j]
		if left.StartMS == right.StartMS {
			return left.EndMS < right.EndMS
		}
		return left.StartMS < right.StartMS
	})
	return nil
}

func (snapshot ModelSnapshot) valid() bool {
	return fieldText(snapshot.ID).nonBlank(240) && fieldText(snapshot.Revision).nonBlank(100)
}

func validSpeaker(value *string) bool {
	if value == nil {
		return true
	}
	id, err := strconv.ParseUint(*value, 10, 32)
	return err == nil && strconv.FormatUint(id, 10) == *value
}

func (s SpeechSegment) validConfidence() bool {
	value := s.Confidence
	return value == nil || (*value >= 0 && *value <= 1)
}
