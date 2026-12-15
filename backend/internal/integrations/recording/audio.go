// Package recording owns the process-local audio artifact and transcoding boundary.
package recording

import (
	"context"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type Store struct {
	root               string
	maxSourceBytes     int64
	maxDuration        time.Duration
	maxCaptureDuration time.Duration
	conversions        chan struct{}
	captureLocks       [64]captureOwnerLock
	fileUploadLocks    [64]sync.Mutex
	voiceKeyOnce       sync.Once
	voiceCipher        cipher.AEAD
	voiceKeyError      error
}

const firstChunkReceiptName = ".first-chunk-received.json"

// Write under the same owner lock as the validated opening chunk. Replaying
// the chunk or repairing its bytes must preserve the original receipt.
func recordFirstChunkReceipt(draft string) error {
	if received, err := firstChunkReceivedAt(draft); err != nil || received > 0 {
		return err
	}
	instant := time.Now().UTC().UnixMilli()
	return publishAudioChunk(draft, firstChunkReceiptName, strconv.AppendInt(nil, instant, 10))
}

func firstChunkReceivedAt(draft string) (int64, error) {
	data, err := os.ReadFile(filepath.Join(draft, firstChunkReceiptName))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	instant, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || instant <= 0 {
		return 0, errors.New("invalid first audio chunk receipt")
	}
	return instant, nil
}

func FromEnvironment() (*Store, error) {
	root := strings.TrimSpace(os.Getenv("RECORDER_AUDIO_DIR"))
	if root == "" {
		root = "data/audio"
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	megabytes, err := numberFromEnvironment("RECORDER_MAX_UPLOAD_MB", recording.MaxSourceBytes>>20, recording.MaxSourceBytes>>20)
	if err != nil {
		return nil, err
	}
	seconds, err := numberFromEnvironment("RECORDER_MAX_AUDIO_SECONDS", recording.MaxDurationMS/1000, recording.MaxDurationMS/1000)
	if err != nil {
		return nil, err
	}
	captureSeconds, err := numberFromEnvironment("RECORDER_MAX_CAPTURE_SECONDS", recording.MaxCaptureDurationMS/1000, recording.MaxCaptureDurationMS/1000)
	if err != nil {
		return nil, err
	}
	store := &Store{
		root: absolute, maxSourceBytes: megabytes << 20, maxDuration: time.Duration(seconds) * time.Second,
		maxCaptureDuration: time.Duration(captureSeconds) * time.Second, conversions: make(chan struct{}, 2),
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))) {
	case "prod", "production":
		if _, err := store.voiceVectorCipher(); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func numberFromEnvironment(key string, fallback, max int64) (int64, error) {
	text := strings.TrimSpace(os.Getenv(key))
	if text == "" {
		return fallback, nil
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number < 1 || number > max {
		return 0, fmt.Errorf("%s must be between 1 and %d", key, max)
	}
	return number, nil
}

func (s *Store) SourceLimit() int64 { return s.maxSourceBytes }

func (s *Store) DurationLimit() int64 { return int64(s.maxDuration / time.Second) }

func (s *Store) CaptureDurationLimit() int64 { return int64(s.maxCaptureDuration / time.Second) }

func digest(values ...string) string {
	result := sha256.Sum256([]byte(strings.Join(values, "\x00")))
	return hex.EncodeToString(result[:])
}

func (s *Store) ownerDirectory(tenant, owner string) string {
	return filepath.Join(s.root, digest("recorder-owner-v1", tenant, owner))
}

func (s *Store) Open(tenant, owner, key string) (io.ReadSeekCloser, time.Time, error) {
	directory, err := s.readableAudioDirectory(tenant, owner, key)
	if err != nil {
		return nil, time.Time{}, err
	}
	file, err := os.Open(filepath.Join(directory, "normalized.wav"))
	if err != nil {
		return nil, time.Time{}, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, time.Time{}, os.ErrNotExist
	}
	return file, info.ModTime(), nil
}

func writeSource(path string, source io.Reader, max int64) (int64, string, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(source, max+1))
	if err != nil {
		return 0, "", err
	}
	if n > max {
		return 0, "", &recording.AudioFailure{Code: recording.CodeTooLarge, Message: "音频超出上传大小上限。"}
	}
	if n == 0 {
		return 0, "", &recording.AudioFailure{Code: recording.CodeInvalidAudio, Message: "音频文件为空。"}
	}
	if err := file.Sync(); err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(hash.Sum(nil)), nil
}

func fileHash(path string, sync bool) (int64, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	if sync {
		if err = file.Sync(); err != nil {
			return 0, "", err
		}
	}
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	return size, hex.EncodeToString(hash.Sum(nil)), err
}

const audioDemuxers = "wav,mp3,mov,ogg,matroska,webm,flac,aac"

type probeResult struct {
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		Type       string `json:"codec_type"`
		Codec      string `json:"codec_name"`
		SampleRate string `json:"sample_rate"`
		Channels   int    `json:"channels"`
	} `json:"streams"`
}

func probe(ctx context.Context, path string) (probeResult, error) {
	var result probeResult
	output, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", audioDemuxers,
		"-select_streams", "a:0", "-show_entries", "format=format_name,duration:stream=codec_type,codec_name,sample_rate,channels", "-of", "json", path).Output()
	if err != nil {
		return result, err
	}
	return result, json.Unmarshal(output, &result)
}

func normalize(ctx context.Context, source, target string, max time.Duration) (string, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	input, err := probe(ctx, source)
	if err != nil || len(input.Streams) != 1 || input.Streams[0].Type != "audio" {
		return "", 0, audioFailure(ctx, err)
	}
	// The source container can include longer video or alternate audio tracks.
	// Decode a bounded amount of the selected track, then check its PCM duration.
	command := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-threads", "2",
		"-protocol_whitelist", "file,pipe", "-format_whitelist", audioDemuxers, "-i", source,
		"-map", "0:a:0", "-map_metadata", "-1", "-map_chapters", "-1", "-t", strconv.FormatFloat(max.Seconds()+1, 'f', 3, 64),
		"-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", "-fflags", "+bitexact", "-f", "wav", target)
	if err := command.Run(); err != nil {
		return "", 0, audioFailure(ctx, err)
	}
	result, err := probe(ctx, target)
	if err != nil || len(result.Streams) != 1 || result.Streams[0].Codec != "pcm_s16le" || result.Streams[0].SampleRate != "16000" || result.Streams[0].Channels != 1 {
		return "", 0, errors.New("normalized WAV was not a single PCM S16LE 16000 Hz channel")
	}
	seconds, err := strconv.ParseFloat(result.Format.Duration, 64)
	if err != nil || math.IsNaN(seconds) || seconds < 0.001 {
		return "", 0, &recording.AudioFailure{Code: recording.CodeInvalidAudio, Message: "音频没有可播放的内容。"}
	}
	if seconds > max.Seconds() {
		return "", 0, &recording.AudioFailure{Code: recording.CodeAudioTooLong, Message: "音频时长超出上限。"}
	}
	return strings.SplitN(input.Format.Name, ",", 2)[0] + "/" + input.Streams[0].Codec, int64(math.Round(seconds * 1000)), nil
}

func audioFailure(ctx context.Context, err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return &recording.AudioFailure{Code: recording.CodeAudioStorage, Message: "服务端的音频处理工具不可用。"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &recording.AudioFailure{Code: recording.CodeAudioTimeout, Message: "音频转码超时，请尝试更短的音频。"}
	}
	return &recording.AudioFailure{Code: recording.CodeInvalidAudio, Message: "无法读取音轨，请检查文件格式或完整性。"}
}
