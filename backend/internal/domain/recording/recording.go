// Package recording defines the recording lifecycle and the fields projected to the workspace.
package recording

import (
	"encoding/hex"
	"errors"
	"strings"
)

const (
	ObjectKey            = "recording"
	Read                 = "recording.read"
	FieldTitle           = "title"
	FieldSource          = "source"
	FieldRecordingSource = "recording_source"
	FieldStatus          = "status"
	FieldLength          = "duration_ms"
	FieldSavedAt         = "saved_at"
	FieldRecordedAt      = "recorded_at"
	InvalidPage          = "recorder.recording_page_invalid"
	UnavailablePage      = "recorder.recording_page_unavailable"
	SaveAudio            = "recording.save_audio"
	SaveAudioAudit       = "recorder.recording_saved"
	SaveAudioRevision    = "1"
	AudioObject          = "audio_asset"
	JobObject            = "analysis_job"
	HighlightObject      = "recording_highlight"
	HighlightRead        = "recording_highlight.read"
	HighlightCreate      = "recording_highlight.create"
	HighlightDelete      = "recording_highlight.delete"
	FieldHighlightAtMS   = "at_ms"
	FieldHighlightNote   = "note"
	RecordingID          = "recording_id"
	FieldAudio           = "audio"
	FieldRecording       = "recording"
	FieldStorage         = "storage_key"
	FieldFormat          = "original_format"
	FieldSourceSHA       = "source_sha256"
	FieldSourceBytes     = "source_bytes"
	FieldWAVFormat       = "wav_format"
	FieldWAVSHA          = "wav_sha256"
	FieldWAVBytes        = "wav_bytes"
	FieldCreatedOn       = "created_on"
	FieldAttempts        = "attempts"
	FieldFailure         = "failure_code"
	SourceMicrophone     = "microphone"
	SourceFile           = "file"
	AudioMIME            = "audio/wav"
	PCMFormat            = "pcm_s16le_16k_mono"
	MaxSourceBytes       = 128 << 20
	MaxDurationMS        = 3_600_000
	MaxCaptureDurationMS = 8 * MaxDurationMS
	PCMBytesPerSecond    = PCMSampleRate * PCMBytesPerSample
	CodeInvalidInput     = "recorder.recording_input_invalid"
	CodeTooLarge         = "recorder.audio_too_large"
	CodeInvalidAudio     = "recorder.audio_invalid"
	CodeAudioTimeout     = "recorder.audio_conversion_timeout"
	CodeAudioTooLong     = "recorder.audio_too_long"
	CodeAudioStorage     = "recorder.audio_storage_unavailable"
	CodeSession          = "auth.session_expired"
)

var ErrInvalidRecording = errors.New("录音名称、来源或音频信息无效。")

type AudioFailure struct{ Code, Message string }

func (f *AudioFailure) Error() string { return f.Message }

type Audio struct {
	StorageKey     string `json:"storage_key"`
	OriginalFormat string `json:"original_format"`
	SourceSHA      string `json:"source_sha256"`
	SourceBytes    int64  `json:"source_bytes"`
	WAVSHA         string `json:"wav_sha256"`
	WAVBytes       int64  `json:"wav_bytes"`
	DurationMS     int64  `json:"duration_ms"`
}

type NewRecording struct {
	Title      string `json:"title"`
	Source     string `json:"source"`
	OccasionID string `json:"occasion_id,omitempty"`
	Audio      Audio  `json:"audio"`
	RecordedAt int64  `json:"recorded_at,omitempty"`
	prepared   bool
	clipImport bool
}

// PrepareRecording binds metadata returned by the server's audio intake. The
// attestation stays in memory and cannot be supplied in JSON to the Action.
func PrepareRecording(title, source, occasion string, audio Audio, recordedAt int64) NewRecording {
	return NewRecording{Title: title, Source: source, OccasionID: occasion, Audio: audio, RecordedAt: recordedAt, prepared: true}
}

func PrepareFileRecording(input CompleteFileUpload, audio Audio) NewRecording {
	recording := PrepareRecording(input.Title, SourceFile, input.OccasionID, audio, input.RecordedAt)
	recording.clipImport = input.ClipArchiveSHA256 != ""
	return recording
}

func (r NewRecording) IsClipImport() bool { return r.clipImport }

type recordingInstant int64

func (t recordingInstant) valid() bool {
	const endOfSupportedDateRange = 253402300799999 // 9999-12-31T23:59:59.999Z
	return t >= 0 && t <= endOfSupportedDateRange
}

func ValidateIdentity(title, source string) bool {
	return ValidateName(title, 160) && (source == SourceFile || source == SourceMicrophone)
}

func (r NewRecording) hasValidMetadata() bool {
	return ValidateIdentity(r.Title, r.Source) && recordingInstant(r.RecordedAt).valid() && referenceID(r.OccasionID).optional()
}

func (a Audio) hasValidSourceFormat() bool {
	return a.OriginalFormat != "" && len(a.OriginalFormat) <= 100
}

func (a Audio) hasValidDigests() bool {
	return SHA256(a.StorageKey) && SHA256(a.SourceSHA) && SHA256(a.WAVSHA)
}

func (a Audio) fitsSourceLimit(maxBytes int64) bool {
	return a.SourceBytes > 0 && a.SourceBytes <= maxBytes
}

func (a Audio) fitsWAVLimit(maxDuration int64) bool {
	return a.WAVBytes > WAVHeaderBytes && a.WAVBytes <= maxDuration*PCMBytesPerSecond/1000+4096
}

func (a Audio) fitsDuration(maxDuration int64) bool {
	return a.DurationMS > 0 && a.DurationMS <= maxDuration
}

func (r NewRecording) Validate() error {
	a := r.Audio
	maxDuration, maxBytes := int64(MaxDurationMS), int64(MaxSourceBytes)
	if r.Source == SourceMicrophone {
		maxDuration = MaxCaptureDurationMS
		maxBytes = maxDuration*PCMBytesPerSecond/1000 + WAVHeaderBytes
	}
	if !r.prepared || !r.hasValidMetadata() || !a.hasValidSourceFormat() || !a.hasValidDigests() ||
		!a.fitsSourceLimit(maxBytes) || !a.fitsWAVLimit(maxDuration) || !a.fitsDuration(maxDuration) {
		return ErrInvalidRecording
	}
	return nil
}

func SHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Deleting  Status = "deleting"
)

func ParseStatus(s string) (Status, bool) {
	status := Status(s)
	switch status {
	case Queued, Running, Succeeded, Failed, Deleting:
		return status, true
	default:
		return "", false
	}
}
