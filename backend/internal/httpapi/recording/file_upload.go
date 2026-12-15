package recording

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type FileUploadBoundary interface {
	SourceLimit() int64
	FileUploadProgress(context.Context, string, string, string) (recording.FileUploadProgress, error)
	ReviewFileUploadDiscard(context.Context, string, string, string) (recording.FileUploadDiscardVersion, error)
	DiscardFileUpload(context.Context, string, string, string, string) error
	PutFileUploadChunk(context.Context, string, string, string, recording.FileUploadChunk, io.Reader) error
	PrepareFileUpload(context.Context, string, string, string, recording.CompleteFileUpload) (recording.PreparedFileUpload, error)
	ClearFileUpload(string, string, string) error
}

type fileUploadScope struct {
	tenant, owner, id string
}

func MountFileUpload(mux *http.ServeMux, engine runtimeengine.Engine, media FileUploadBoundary) {
	mount := func(pattern string, endpoint func(http.ResponseWriter, *http.Request, fileUploadScope)) {
		mux.Handle(pattern, middleware.RequirePermission(recording.SaveAudio, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := identity.RequestIdentityFromContext(r.Context())
			if !ok || principal.Principal.TenantID == "" || principal.Principal.UserID == "" {
				writeAudioError(w, r, http.StatusUnauthorized, recording.CodeSession, "请重新登录。")
				return
			}
			id := r.PathValue("upload")
			if !idempotencyKey.MatchString(id) {
				writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "文件上传编号无效。")
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			endpoint(w, r, fileUploadScope{tenant: principal.Principal.TenantID, owner: principal.Principal.UserID, id: id})
		})))
	}
	mount("GET /api/recording-uploads/{upload}", func(w http.ResponseWriter, r *http.Request, scope fileUploadScope) {
		started := time.Now()
		progress, err := media.FileUploadProgress(r.Context(), scope.tenant, scope.owner, scope.id)
		if err != nil {
			writeAudioDraftFailure(w, r, recording.SourceFile, "read_progress", started, fileUploadFailure(err))
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, struct {
			recording.FileUploadProgress
			UploadID string `json:"upload_id"`
		}{progress, scope.id})
	})
	mount("PUT /api/recording-uploads/{upload}/chunks/{sequence}", func(w http.ResponseWriter, r *http.Request, scope fileUploadScope) {
		putFileUploadChunk(w, r, media, scope)
	})
	mount("POST /api/recording-uploads/{upload}/complete", func(w http.ResponseWriter, r *http.Request, scope fileUploadScope) {
		completeFileUpload(w, r, engine, media, scope)
	})
	mount("GET /api/recording-uploads/{upload}/discard", func(w http.ResponseWriter, r *http.Request, scope fileUploadScope) {
		started := time.Now()
		version, err := media.ReviewFileUploadDiscard(r.Context(), scope.tenant, scope.owner, scope.id)
		if err != nil {
			writeAudioDraftFailure(w, r, recording.SourceFile, "review_discard", started, fileUploadFailure(err))
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, struct {
			recording.FileUploadDiscardVersion
			UploadID string `json:"upload_id"`
		}{version, scope.id})
	})
	mount("POST /api/recording-uploads/{upload}/discard", func(w http.ResponseWriter, r *http.Request, scope fileUploadScope) {
		expected, ok := readAudioDraftDecision(w, r)
		if !ok {
			return
		}
		if !expected.Confirm {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "请确认丢弃这次文件上传。")
			return
		}
		started := time.Now()
		if err := media.DiscardFileUpload(r.Context(), scope.tenant, scope.owner, scope.id, expected.Revision); err != nil {
			writeAudioDraftFailure(w, r, recording.SourceFile, "discard", started, fileUploadFailure(err))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func putFileUploadChunk(w http.ResponseWriter, r *http.Request, media FileUploadBoundary, scope fileUploadScope) {
	started := time.Now()
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/octet-stream" {
		writeAudioError(w, r, http.StatusUnsupportedMediaType, recording.CodeInvalidAudio, "文件分段需要二进制数据。")
		return
	}
	sequence, sequenceErr := strconv.ParseInt(r.PathValue("sequence"), 10, 64)
	fileBytes, sizeErr := strconv.ParseInt(r.Header.Get("X-Audio-File-Bytes"), 10, 64)
	if fileBytes > media.SourceLimit() || r.ContentLength > recording.FileUploadChunkBytes {
		writeAudioError(w, r, http.StatusRequestEntityTooLarge, recording.CodeTooLarge, "音频超出上传大小上限。")
		return
	}
	chunk := recording.FileUploadChunk{Sequence: sequence, FileBytes: fileBytes, SHA256: r.Header.Get("X-Audio-SHA256")}
	if sequenceErr != nil || sizeErr != nil || !chunk.Valid(media.SourceLimit()) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "文件分段的序号、大小或校验和无效。")
		return
	}
	if r.ContentLength >= 0 && r.ContentLength != chunk.Size() {
		writeAudioError(w, r, http.StatusUnprocessableEntity, recording.CodeInvalidAudio, "文件分段大小不符。")
		return
	}
	if err := media.PutFileUploadChunk(r.Context(), scope.tenant, scope.owner, scope.id, chunk, http.MaxBytesReader(w, r.Body, chunk.Size()+1)); err != nil {
		writeAudioDraftFailure(w, r, recording.SourceFile, "upload_chunk", started, fileUploadFailure(err))
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, struct {
		recording.FileUploadChunk
		UploadID string `json:"upload_id"`
	}{chunk, scope.id})
}

func completeFileUpload(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, media FileUploadBoundary, scope fileUploadScope) {
	var complete recording.CompleteFileUpload
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&complete); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "文件提交信息无效。")
		return
	}
	complete.Title = strings.TrimSpace(complete.Title)
	if complete.FileBytes > media.SourceLimit() {
		writeAudioError(w, r, http.StatusRequestEntityTooLarge, recording.CodeTooLarge, "音频超出上传大小上限。")
		return
	}
	if recording.IsClipUpload(scope.id) != (complete.ClipArchiveSHA256 != "") {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "Clip 上传编号与会话校验信息不一致。")
		return
	}
	if !complete.Valid(media.SourceLimit()) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "文件大小、录音标题、场合或录制时间无效。")
		return
	}
	started := time.Now()
	prepared, err := media.PrepareFileUpload(r.Context(), scope.tenant, scope.owner, scope.id, complete)
	if err != nil {
		failure := fileUploadFailure(err)
		logAudioSaveFailure(r.Context(), recording.SourceFile, "prepare", "", started, failure)
		httpresponse.WriteError(w, r, failure)
		return
	}
	input := recording.PrepareFileRecording(complete, prepared.Audio)
	saved, ok := completePreparedAudio(w, r, engine, "file-"+scope.id, input, func() error {
		return media.ClearFileUpload(scope.tenant, scope.owner, scope.id)
	})
	if ok {
		httpresponse.WriteJSON(w, http.StatusCreated, struct {
			recordingRow
			UploadID    string `json:"upload_id"`
			FileBytes   int64  `json:"file_bytes"`
			Fingerprint string `json:"fingerprint"`
		}{saved, scope.id, prepared.Audio.SourceBytes, prepared.Fingerprint})
	}
}

func fileUploadFailure(err error) httpresponse.Failure {
	var failure *recording.AudioFailure
	var repair *recording.FileUploadRepair
	var limit *http.MaxBytesError
	switch {
	case errors.As(err, &limit):
		return httpresponse.Failure{Status: http.StatusRequestEntityTooLarge, Code: recording.CodeTooLarge, Message: "音频超出上传大小上限。"}
	case errors.As(err, &repair):
		sequences := make([]string, len(repair.Sequences))
		for i, sequence := range repair.Sequences {
			sequences[i] = strconv.FormatInt(sequence, 10)
		}
		return httpresponse.Failure{Status: http.StatusUnprocessableEntity, Code: recording.CodeUploadChecksum, Message: repair.Error(),
			Params: map[string]string{"sequences": strings.Join(sequences, ",")}}
	case errors.As(err, &failure):
		status := http.StatusUnprocessableEntity
		switch failure.Code {
		case recording.CodeUploadSequence, recording.CodeRecordingDeleting:
			status = http.StatusConflict
		case recording.CodeUploadQuota:
			status = http.StatusTooManyRequests
		case recording.CodeInvalidInput:
			status = http.StatusBadRequest
		case recording.CodeAudioStorage:
			status = http.StatusServiceUnavailable
		}
		return httpresponse.Failure{Status: status, Code: failure.Code, Message: failure.Message}
	default:
		return httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: recording.CodeAudioStorage, Message: "暂时无法处理音频文件，请重试。"}
	}
}
