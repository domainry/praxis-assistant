package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identitysdk "github.com/domainry/domainry-identity-sdk"
)

const (
	maxResumableUploadBytes = 100 << 20 // 100 MiB max resumable upload
	defaultUploadChunkBytes = 512 << 10 // 512 KiB chunks for smooth progress & resume
	maxUploadChunkBytes     = 4 << 20   // 4 MiB max single chunk
	inlineTextThreshold     = 3000      // <= 3000 runes inline directly; > 3000 runes use full-text chunk index
	docChunkTargetRunes     = 900       // ~450-600 tokens per chunk
	docChunkOverlapRunes    = 100
)

// ObjectBlobStore abstracts object persistence (S3 in production, local disk fallback in dev).
type ObjectBlobStore interface {
	PutObject(ctx context.Context, key string, data []byte, contentType string) error
	GetObject(ctx context.Context, key string) ([]byte, error)
	ListObjects(ctx context.Context, prefix string) ([]string, error)
	DeletePrefix(ctx context.Context, prefix string) error
	BackendName() string
}

type unconfiguredBlobStore struct{}

var errS3Required = errors.New("未配置 S3 对象存储（PRAXIS_S3_BUCKET），系统禁止将附件存入本地磁盘")

func (unconfiguredBlobStore) BackendName() string { return "unconfigured" }
func (unconfiguredBlobStore) PutObject(context.Context, string, []byte, string) error {
	return errS3Required
}
func (unconfiguredBlobStore) GetObject(context.Context, string) ([]byte, error) {
	return nil, errS3Required
}
func (unconfiguredBlobStore) ListObjects(context.Context, string) ([]string, error) {
	return nil, errS3Required
}
func (unconfiguredBlobStore) DeletePrefix(context.Context, string) error {
	return errS3Required
}

type uploadMeta struct {
	UploadID    string `json:"upload_id"`
	TenantID    string `json:"tenant_id"`
	UserID      string `json:"user_id"`
	Filename    string `json:"filename"`
	MimeType    string `json:"mime_type"`
	SizeBytes   int64  `json:"size_bytes"`
	ChunkSize   int64  `json:"chunk_size"`
	TotalChunks int    `json:"total_chunks"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   int64  `json:"created_at"`
}

type IndexedDocChunk struct {
	Index   int    `json:"index"`
	Section string `json:"section,omitempty"`
	Text    string `json:"text"`
}

type IndexedDocument struct {
	DocumentID string            `json:"document_id"`
	TenantID   string            `json:"tenant_id"`
	UserID     string            `json:"user_id"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	MimeType   string            `json:"mime_type"`
	SizeBytes  int64             `json:"size_bytes"`
	BlobKey    string            `json:"blob_key,omitempty"`
	TotalChars int               `json:"total_chars"`
	ChunkCount int               `json:"chunk_count"`
	Outline    string            `json:"outline"`
	Chunks     []IndexedDocChunk `json:"chunks"`
	CreatedAt  int64             `json:"created_at"`
}

type assistantDocStore struct {
	mu    sync.RWMutex
	blobs ObjectBlobStore
}

func newAssistantDocStore(blobs ObjectBlobStore) *assistantDocStore {
	if blobs == nil {
		blobs = unconfiguredBlobStore{}
	}
	return &assistantDocStore{blobs: blobs}
}

func sanitizePathToken(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	if b.Len() > 64 {
		return b.String()[:64]
	}
	return b.String()
}

func callerScope(ctx context.Context) (string, string, bool) {
	reqID, ok := identitysdk.RequestIdentityFromContext(ctx)
	if !ok {
		return "", "", false
	}
	tenant := strings.TrimSpace(reqID.Principal.TenantID)
	user := strings.TrimSpace(reqID.Principal.UserID)
	if tenant == "" || user == "" {
		return "", "", false
	}
	return sanitizePathToken(tenant), sanitizePathToken(user), true
}

func (s *assistantDocStore) uploadPrefix(tenant, user, uploadID string) string {
	return path.Join("uploads", sanitizePathToken(tenant), sanitizePathToken(user), sanitizePathToken(uploadID)) + "/"
}

func (s *assistantDocStore) docKey(tenant, user, docID string) string {
	return path.Join("docs", sanitizePathToken(tenant), sanitizePathToken(user), sanitizePathToken(docID)+".json")
}

func (s *assistantDocStore) blobKey(tenant, user, docID, filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	if len(ext) > 12 {
		ext = ""
	}
	return path.Join("blobs", sanitizePathToken(tenant), sanitizePathToken(user), sanitizePathToken(docID)+ext)
}

func (s *assistantDocStore) findResumableUpload(ctx context.Context, tenant, user, fingerprint string, sizeBytes int64) (*uploadMeta, []int) {
	if strings.TrimSpace(fingerprint) == "" {
		return nil, nil
	}
	prefix := path.Join("uploads", sanitizePathToken(tenant), sanitizePathToken(user)) + "/"
	keys, err := s.blobs.ListObjects(ctx, prefix)
	if err != nil {
		return nil, nil
	}
	for _, k := range keys {
		if !strings.HasSuffix(k, "/meta.json") {
			continue
		}
		metaBytes, err := s.blobs.GetObject(ctx, k)
		if err != nil {
			continue
		}
		var m uploadMeta
		if err := json.Unmarshal(metaBytes, &m); err != nil {
			continue
		}
		if m.Fingerprint == fingerprint && m.SizeBytes == sizeBytes &&
			m.TenantID == sanitizePathToken(tenant) && m.UserID == sanitizePathToken(user) {
			upPrefix := s.uploadPrefix(tenant, user, m.UploadID)
			return &m, parseChunkIndicesFromKeys(keys, upPrefix)
		}
	}
	return nil, nil
}

func parseChunkIndicesFromKeys(keys []string, uploadPrefix string) []int {
	var idxs []int
	for _, k := range keys {
		if !strings.HasPrefix(k, uploadPrefix) {
			continue
		}
		name := strings.TrimPrefix(k, uploadPrefix)
		if strings.HasPrefix(name, "chunk_") && strings.HasSuffix(name, ".part") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(name, "chunk_"), ".part")
			if n, err := strconv.Atoi(numStr); err == nil {
				idxs = append(idxs, n)
			}
		}
	}
	sort.Ints(idxs)
	return idxs
}

func (s *assistantDocStore) saveDocument(ctx context.Context, doc *IndexedDocument) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return s.blobs.PutObject(ctx, s.docKey(doc.TenantID, doc.UserID, doc.DocumentID), raw, "application/json")
}

func (s *assistantDocStore) loadDocument(ctx context.Context, tenant, user, docID string) (*IndexedDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw, err := s.blobs.GetObject(ctx, s.docKey(tenant, user, docID))
	if err != nil {
		return nil, err
	}
	var doc IndexedDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.TenantID != sanitizePathToken(tenant) || doc.UserID != sanitizePathToken(user) {
		return nil, os.ErrNotExist
	}
	return &doc, nil
}

func (s *assistantDocStore) searchDocument(ctx context.Context, tenant, user, docID, query string, limit int) ([]IndexedDocChunk, *IndexedDocument, error) {
	doc, err := s.loadDocument(ctx, tenant, user, docID)
	if err != nil {
		return nil, nil, err
	}
	if limit <= 0 || limit > 8 {
		limit = 4
	}
	tokens := extractQuestionTokens(query)
	type scoredChunk struct {
		chunk IndexedDocChunk
		score int
	}
	scored := make([]scoredChunk, 0, len(doc.Chunks))
	lowerQuery := strings.ToLower(strings.TrimSpace(query))
	for _, ch := range doc.Chunks {
		lowerText := strings.ToLower(ch.Text)
		lowerSec := strings.ToLower(ch.Section)
		score := 0
		if lowerQuery != "" && strings.Contains(lowerText, lowerQuery) {
			score += 10
		}
		for _, tok := range tokens {
			if strings.Contains(lowerText, tok) {
				score += 3
			}
			if strings.Contains(lowerSec, tok) {
				score += 2
			}
		}
		if score > 0 {
			scored = append(scored, scoredChunk{chunk: ch, score: score})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].chunk.Index < scored[j].chunk.Index
	})
	if len(scored) == 0 {
		end := limit
		if end > len(doc.Chunks) {
			end = len(doc.Chunks)
		}
		return doc.Chunks[:end], doc, nil
	}
	if len(scored) > limit {
		scored = scored[:limit]
	}
	sort.Slice(scored, func(i, j int) bool { return scored[i].chunk.Index < scored[j].chunk.Index })
	res := make([]IndexedDocChunk, len(scored))
	for i, sc := range scored {
		res[i] = sc.chunk
	}
	return res, doc, nil
}

// buildIndexedChunks splits the FULL document text into overlapping chunks with section markers.
func buildIndexedChunks(fullText string) ([]IndexedDocChunk, string) {
	lines := strings.Split(strings.ReplaceAll(fullText, "\r\n", "\n"), "\n")
	var chunks []IndexedDocChunk
	var sections []string
	seenSec := map[string]bool{}

	currentSection := "正文"
	var buf strings.Builder
	bufRunes := 0

	flush := func() {
		text := strings.TrimSpace(buf.String())
		if text == "" {
			buf.Reset()
			bufRunes = 0
			return
		}
		chunks = append(chunks, IndexedDocChunk{
			Index:   len(chunks),
			Section: currentSection,
			Text:    text,
		})
		runes := []rune(text)
		buf.Reset()
		if len(runes) > docChunkOverlapRunes {
			tail := string(runes[len(runes)-docChunkOverlapRunes:])
			buf.WriteString(tail)
			buf.WriteByte('\n')
			bufRunes = len([]rune(tail)) + 1
		} else {
			bufRunes = 0
		}
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			if bufRunes > docChunkTargetRunes*70/100 {
				flush()
			}
			continue
		}
		if (strings.HasPrefix(line, "[Page ") && strings.HasSuffix(line, "]")) ||
			strings.HasPrefix(line, "## ") ||
			strings.HasPrefix(line, "# ") {
			if bufRunes > 200 {
				flush()
			}
			currentSection = strings.TrimLeft(line, "# ")
			if !seenSec[currentSection] && len(sections) < 12 {
				seenSec[currentSection] = true
				sections = append(sections, currentSection)
			}
		}

		lineRunes := []rune(line)
		for len(lineRunes) > docChunkTargetRunes {
			part := string(lineRunes[:docChunkTargetRunes])
			buf.WriteString(part)
			buf.WriteByte('\n')
			flush()
			lineRunes = lineRunes[docChunkTargetRunes-docChunkOverlapRunes:]
		}
		if bufRunes+len(lineRunes)+1 > docChunkTargetRunes && bufRunes > 0 {
			flush()
		}
		buf.WriteString(string(lineRunes))
		buf.WriteByte('\n')
		bufRunes += len(lineRunes) + 1
	}
	if bufRunes > 0 {
		text := strings.TrimSpace(buf.String())
		if text != "" {
			chunks = append(chunks, IndexedDocChunk{
				Index:   len(chunks),
				Section: currentSection,
				Text:    text,
			})
		}
	}

	var outlineParts []string
	if len(sections) > 0 {
		outlineParts = append(outlineParts, "章节/分节："+strings.Join(sections, " | "))
	}
	if len(chunks) > 0 {
		preview := []rune(chunks[0].Text)
		if len(preview) > 220 {
			preview = preview[:220]
		}
		outlineParts = append(outlineParts, "开头预览："+strings.ReplaceAll(string(preview), "\n", " "))
	}
	return chunks, strings.Join(outlineParts, "\n")
}

// HTTP handlers for resumable chunked upload (backed by S3 or local disk)

func initUploadHTTP(w http.ResponseWriter, r *http.Request, store *assistantDocStore) {
	var req struct {
		Filename    string `json:"filename"`
		MimeType    string `json:"mime_type"`
		SizeBytes   int64  `json:"size_bytes"`
		ChunkSize   int64  `json:"chunk_size"`
		Fingerprint string `json:"fingerprint"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.upload_init_invalid",
			Message: "上传初始化参数无效",
			Cause:   err,
		})
		return
	}
	req.Filename = strings.TrimSpace(req.Filename)
	if req.Filename == "" || req.SizeBytes <= 0 {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.upload_empty",
			Message: "文件为空或文件名无效",
		})
		return
	}
	if req.SizeBytes > maxResumableUploadBytes {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    "praxis.assistant.upload_too_large",
			Message: "单个文件最大支持 100MB",
		})
		return
	}

	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusUnauthorized,
			Code:    "auth.token_required",
			Message: "未认证的上传请求",
		})
		return
	}
	if store.blobs.BackendName() != "s3" && store.blobs.BackendName() != "memory" {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusServiceUnavailable,
			Code:    "praxis.assistant.s3_not_configured",
			Message: errS3Required.Error(),
		})
		return
	}
	if existing, received := store.findResumableUpload(r.Context(), tenant, user, req.Fingerprint, req.SizeBytes); existing != nil {
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
			"upload_id":       existing.UploadID,
			"chunk_size":      existing.ChunkSize,
			"total_chunks":    existing.TotalChunks,
			"received_chunks": received,
			"resumed":         true,
			"storage_backend": store.blobs.BackendName(),
		})
		return
	}

	chunkSize := req.ChunkSize
	if chunkSize <= 0 || chunkSize > maxUploadChunkBytes {
		chunkSize = defaultUploadChunkBytes
	}
	totalChunks := int((req.SizeBytes + chunkSize - 1) / chunkSize)
	uploadID := randomJobID("upl")
	meta := uploadMeta{
		UploadID:    uploadID,
		TenantID:    tenant,
		UserID:      user,
		Filename:    req.Filename,
		MimeType:    req.MimeType,
		SizeBytes:   req.SizeBytes,
		ChunkSize:   chunkSize,
		TotalChunks: totalChunks,
		Fingerprint: req.Fingerprint,
		CreatedAt:   time.Now().UnixMilli(),
	}
	rawMeta, _ := json.Marshal(meta)
	metaKey := store.uploadPrefix(tenant, user, uploadID) + "meta.json"
	if err := store.blobs.PutObject(r.Context(), metaKey, rawMeta, "application/json"); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusInternalServerError,
			Code:    "praxis.assistant.upload_meta_failed",
			Message: "保存上传元数据失败",
			Cause:   err,
		})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"upload_id":       uploadID,
		"chunk_size":      chunkSize,
		"total_chunks":    totalChunks,
		"received_chunks": []int{},
		"resumed":         false,
		"storage_backend": store.blobs.BackendName(),
	})
}

func putUploadChunkHTTP(w http.ResponseWriter, r *http.Request, store *assistantDocStore) {
	uploadID := r.PathValue("upload_id")
	indexStr := r.PathValue("index")
	chunkIndex, err := strconv.Atoi(indexStr)
	if uploadID == "" || err != nil || chunkIndex < 0 {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.chunk_index_invalid",
			Message: "分片编号无效",
		})
		return
	}
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusUnauthorized,
			Code:    "auth.token_required",
			Message: "未认证的上传请求",
		})
		return
	}
	prefix := store.uploadPrefix(tenant, user, uploadID)
	metaBytes, err := store.blobs.GetObject(r.Context(), prefix+"meta.json")
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusNotFound,
			Code:    "praxis.assistant.upload_not_found",
			Message: "上传会话不存在或已过期",
		})
		return
	}
	var meta uploadMeta
	if err := json.Unmarshal(metaBytes, &meta); err != nil || chunkIndex >= meta.TotalChunks ||
		meta.TenantID != tenant || meta.UserID != user {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.chunk_out_of_range",
			Message: "分片编号超出范围",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, meta.ChunkSize+1024)
	chunkData, err := io.ReadAll(r.Body)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.chunk_read_failed",
			Message: "读取分片数据失败",
			Cause:   err,
		})
		return
	}
	partKey := prefix + fmt.Sprintf("chunk_%06d.part", chunkIndex)
	if err := store.blobs.PutObject(r.Context(), partKey, chunkData, "application/octet-stream"); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusInternalServerError,
			Code:    "praxis.assistant.chunk_write_failed",
			Message: "保存分片失败",
			Cause:   err,
		})
		return
	}
	keys, _ := store.blobs.ListObjects(r.Context(), prefix)
	received := parseChunkIndicesFromKeys(keys, prefix)
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"upload_id":       uploadID,
		"chunk_index":     chunkIndex,
		"received_count":  len(received),
		"total_chunks":    meta.TotalChunks,
		"received_chunks": received,
	})
}

func completeUploadHTTP(w http.ResponseWriter, r *http.Request, store *assistantDocStore, transcribeFn TranscribeAudioFunc) {
	uploadID := r.PathValue("upload_id")
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusUnauthorized,
			Code:    "auth.token_required",
			Message: "未认证的上传请求",
		})
		return
	}
	prefix := store.uploadPrefix(tenant, user, uploadID)
	metaBytes, err := store.blobs.GetObject(r.Context(), prefix+"meta.json")
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusNotFound,
			Code:    "praxis.assistant.upload_not_found",
			Message: "上传会话不存在",
		})
		return
	}
	var meta uploadMeta
	if err := json.Unmarshal(metaBytes, &meta); err != nil || meta.TenantID != tenant || meta.UserID != user {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusInternalServerError,
			Code:    "praxis.assistant.upload_meta_corrupt",
			Message: "上传元数据损坏",
		})
		return
	}

	var assembled bytes.Buffer
	assembled.Grow(int(meta.SizeBytes))
	for i := 0; i < meta.TotalChunks; i++ {
		partKey := prefix + fmt.Sprintf("chunk_%06d.part", i)
		chunkBytes, rerr := store.blobs.GetObject(r.Context(), partKey)
		if rerr != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusConflict,
				Code:    "praxis.assistant.upload_incomplete",
				Message: fmt.Sprintf("缺少第 %d 个分片，请断点续传", i+1),
			})
			return
		}
		assembled.Write(chunkBytes)
	}
	data := assembled.Bytes()
	defer func() { _ = store.blobs.DeletePrefix(context.WithoutCancel(r.Context()), prefix) }()

	resp, err := parseAndIndexBytes(r.Context(), store, tenant, user, meta.Filename, meta.MimeType, data, transcribeFn)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusUnprocessableEntity,
			Code:    "praxis.assistant.attachment_parse_failed",
			Message: err.Error(),
			Cause:   err,
		})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, resp)
}

func parseAndIndexBytes(
	ctx context.Context,
	store *assistantDocStore,
	tenant, user, filename, mimeType string,
	data []byte,
	transcribeFn TranscribeAudioFunc,
) (parsedAttachmentResponse, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	docID := randomJobID("doc")
	blobKey := ""
	storageBackend := "local"
	if store != nil {
		storageBackend = store.blobs.BackendName()
		blobKey = store.blobKey(tenant, user, docID, filename)
		if err := store.blobs.PutObject(ctx, blobKey, data, mimeType); err != nil {
			return parsedAttachmentResponse{}, fmt.Errorf("保存原始附件到对象存储失败：%w", err)
		}
	}

	resp := parsedAttachmentResponse{
		DocumentID:     docID,
		Name:           filename,
		MimeType:       mimeType,
		SizeBytes:      int64(len(data)),
		StorageBackend: storageBackend,
		BlobKey:        blobKey,
	}

	switch {
	case isImageAttachment(ext, mimeType):
		if int64(len(data)) > maxImageUploadBytes {
			return resp, errors.New("单张图片不能超过 6MB")
		}
		imgMime := normalizeImageMime(ext, mimeType)
		resp.Kind = "image"
		resp.MimeType = imgMime
		resp.ImageDataURL = "data:" + imgMime + ";base64," + encodeBase64(data)
		return resp, nil

	case isAudioAttachment(ext, mimeType):
		if transcribeFn == nil {
			return resp, errors.New("本地语音转写服务暂不可用，请检查推理服务状态")
		}
		text, durationMS, clipped, err := transcribeUploadedAudio(ctx, filename, data, transcribeFn)
		if err != nil {
			return resp, err
		}
		resp.Kind = "audio"
		resp.DurationMS = durationMS
		if clipped {
			resp.Note = "音频超过 2 分钟，聊天快速转写已自动截取前 2 分钟；完整录音建议在「录音 → 导入音频」中处理"
		}
		return finalizeTextAttachment(ctx, store, tenant, user, resp, text)

	case ext == ".docx":
		text, err := extractDocxText(data)
		if err != nil {
			return resp, fmt.Errorf("Word 文档解析失败：%w", err)
		}
		resp.Kind = "document"
		return finalizeTextAttachment(ctx, store, tenant, user, resp, text)

	case ext == ".xlsx":
		text, err := extractXlsxFullText(data)
		if err != nil {
			return resp, fmt.Errorf("Excel 表格解析失败：%w", err)
		}
		resp.Kind = "document"
		return finalizeTextAttachment(ctx, store, tenant, user, resp, text)

	case ext == ".pdf":
		text, err := extractPDFFullText(ctx, data)
		if err != nil {
			return resp, fmt.Errorf("PDF 解析失败：%w", err)
		}
		resp.Kind = "document"
		return finalizeTextAttachment(ctx, store, tenant, user, resp, text)

	default:
		resp.Kind = "document"
		return finalizeTextAttachment(ctx, store, tenant, user, resp, string(data))
	}
}

func finalizeTextAttachment(
	ctx context.Context,
	store *assistantDocStore,
	tenant, user string,
	resp parsedAttachmentResponse,
	rawText string,
) (parsedAttachmentResponse, error) {
	cleaned := strings.TrimSpace(rawText)
	totalChars := len([]rune(cleaned))
	resp.OriginalChars = totalChars

	if totalChars <= inlineTextThreshold || store == nil {
		resp.Content = cleaned
		resp.Indexed = false
		return resp, nil
	}

	chunks, outline := buildIndexedChunks(cleaned)
	docID := resp.DocumentID
	if docID == "" {
		docID = randomJobID("doc")
	}
	doc := &IndexedDocument{
		DocumentID: docID,
		TenantID:   sanitizePathToken(tenant),
		UserID:     sanitizePathToken(user),
		Name:       resp.Name,
		Kind:       resp.Kind,
		MimeType:   resp.MimeType,
		SizeBytes:  resp.SizeBytes,
		BlobKey:    resp.BlobKey,
		TotalChars: totalChars,
		ChunkCount: len(chunks),
		Outline:    outline,
		Chunks:     chunks,
		CreatedAt:  time.Now().UnixMilli(),
	}
	if err := store.saveDocument(ctx, doc); err != nil {
		return resp, fmt.Errorf("建立文档全文索引失败：%w", err)
	}
	resp.DocumentID = docID
	resp.Indexed = true
	resp.ChunkCount = len(chunks)
	resp.Outline = outline
	resp.Note = fmt.Sprintf("已完整建立全文索引（共 %d 字 / %d 个语义分块，零截断，存储：%s），Agent 将按问题精准检索相关段落", totalChars, len(chunks), store.blobs.BackendName())
	return resp, nil
}
