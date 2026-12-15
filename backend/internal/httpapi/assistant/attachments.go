package assistant

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
)

const (
	maxAttachmentUploadBytes       = 15 << 20 // 15 MiB
	maxImageUploadBytes            = 6 << 20  // 6 MiB
	maxStoredAttachmentChars       = 40000    // cap returned text payload size
	maxSingleAttachmentPromptChars = 4000     // per-file budget sent to LLM
	maxTotalAttachmentsPromptChars = 8000     // combined budget across all files sent to LLM
	maxAudioChatSeconds            = 120      // chat quick-transcribe cap (2 min)
)

// TranscribeAudioFunc transcribes a 16kHz mono 16-bit PCM WAV clip via the local ASR service.
type TranscribeAudioFunc func(ctx context.Context, wav []byte, durationMS int64) (string, error)

type parsedAttachmentResponse struct {
	DocumentID     string `json:"document_id,omitempty"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // document | image | audio
	MimeType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	StorageBackend string `json:"storage_backend,omitempty"`
	BlobKey        string `json:"blob_key,omitempty"`
	Content        string `json:"content,omitempty"`
	ImageDataURL   string `json:"image_data_url,omitempty"`
	DurationMS     int64  `json:"duration_ms,omitempty"`
	OriginalChars  int    `json:"original_chars,omitempty"`
	ChunkCount     int    `json:"chunk_count,omitempty"`
	Indexed        bool   `json:"indexed,omitempty"`
	Outline        string `json:"outline,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`
	Note           string `json:"note,omitempty"`
}

func encodeBase64(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

func parseAttachmentHTTP(w http.ResponseWriter, r *http.Request, transcribeFn TranscribeAudioFunc) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentUploadBytes+64*1024)
	if err := r.ParseMultipartForm(maxAttachmentUploadBytes); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.attachment_invalid",
			Message: "附件大小超过 15MB 或格式无效",
			Cause:   err,
		})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.attachment_missing",
			Message: "请上传有效的附件文件",
			Cause:   err,
		})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxAttachmentUploadBytes+1))
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.attachment_read_failed",
			Message: "读取附件失败",
			Cause:   err,
		})
		return
	}
	if int64(len(data)) > maxAttachmentUploadBytes {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    "praxis.assistant.attachment_too_large",
			Message: "单个附件不能超过 15MB",
		})
		return
	}

	filename := strings.TrimSpace(header.Filename)
	if filename == "" {
		filename = "attachment"
	}
	ext := strings.ToLower(filepath.Ext(filename))
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}

	resp := parsedAttachmentResponse{
		Name:      filename,
		MimeType:  mimeType,
		SizeBytes: int64(len(data)),
	}

	switch {
	case isImageAttachment(ext, mimeType):
		if int64(len(data)) > maxImageUploadBytes {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusRequestEntityTooLarge,
				Code:    "praxis.assistant.image_too_large",
				Message: "单张图片不能超过 6MB",
			})
			return
		}
		imgMime := normalizeImageMime(ext, mimeType)
		resp.Kind = "image"
		resp.MimeType = imgMime
		resp.ImageDataURL = "data:" + imgMime + ";base64," + base64.StdEncoding.EncodeToString(data)

	case isAudioAttachment(ext, mimeType):
		if transcribeFn == nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusServiceUnavailable,
				Code:    "praxis.assistant.asr_unavailable",
				Message: "本地语音转写服务暂不可用，请检查推理服务状态",
			})
			return
		}
		text, durationMS, clipped, err := transcribeUploadedAudio(r.Context(), filename, data, transcribeFn)
		if err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusUnprocessableEntity,
				Code:    "praxis.assistant.audio_transcribe_failed",
				Message: err.Error(),
				Cause:   err,
			})
			return
		}
		resp.Kind = "audio"
		resp.Content = text
		resp.DurationMS = durationMS
		resp.OriginalChars = len([]rune(text))
		if clipped {
			resp.Truncated = true
			resp.Note = "音频超过 2 分钟，聊天快速转写已自动截取前 2 分钟；完整录音建议在「录音 → 导入音频」中处理"
		}

	case ext == ".docx":
		text, err := extractDocxText(data)
		if err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusUnprocessableEntity,
				Code:    "praxis.assistant.docx_parse_failed",
				Message: "Word 文档解析失败：" + err.Error(),
				Cause:   err,
			})
			return
		}
		resp.Kind = "document"
		resp.Content, resp.OriginalChars, resp.Truncated, resp.Note = trimAttachmentText(text)

	case ext == ".xlsx":
		text, err := extractXlsxText(data)
		if err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusUnprocessableEntity,
				Code:    "praxis.assistant.xlsx_parse_failed",
				Message: "Excel 表格解析失败：" + err.Error(),
				Cause:   err,
			})
			return
		}
		resp.Kind = "document"
		resp.Content, resp.OriginalChars, resp.Truncated, resp.Note = trimAttachmentText(text)

	case ext == ".pdf":
		text, err := extractPDFText(r.Context(), data)
		if err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusUnprocessableEntity,
				Code:    "praxis.assistant.pdf_parse_failed",
				Message: "PDF 解析失败：" + err.Error(),
				Cause:   err,
			})
			return
		}
		resp.Kind = "document"
		resp.Content, resp.OriginalChars, resp.Truncated, resp.Note = trimAttachmentText(text)

	default:
		resp.Kind = "document"
		resp.Content, resp.OriginalChars, resp.Truncated, resp.Note = trimAttachmentText(string(data))
	}

	httpresponse.WriteJSON(w, http.StatusOK, resp)
}

func transcribeVoiceHTTP(w http.ResponseWriter, r *http.Request, transcribeFn TranscribeAudioFunc) {
	if transcribeFn == nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusServiceUnavailable,
			Code:    "praxis.assistant.asr_unavailable",
			Message: "本地语音转写服务暂不可用",
		})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentUploadBytes+64*1024)
	var data []byte
	var filename = "voice.webm"
	var err error
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		if err = r.ParseMultipartForm(maxAttachmentUploadBytes); err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusBadRequest,
				Code:    "praxis.assistant.voice_invalid",
				Message: "语音数据无效",
				Cause:   err,
			})
			return
		}
		f, h, ferr := r.FormFile("audio")
		if ferr != nil {
			f, h, ferr = r.FormFile("file")
		}
		if ferr != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusBadRequest,
				Code:    "praxis.assistant.voice_missing",
				Message: "未收到音频文件",
				Cause:   ferr,
			})
			return
		}
		defer f.Close()
		if h != nil && strings.TrimSpace(h.Filename) != "" {
			filename = h.Filename
		}
		data, err = io.ReadAll(io.LimitReader(f, maxAttachmentUploadBytes))
	} else {
		data, err = io.ReadAll(io.LimitReader(r.Body, maxAttachmentUploadBytes))
	}
	if err != nil || len(data) < 64 {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusBadRequest,
			Code:    "praxis.assistant.voice_empty",
			Message: "录音时间太短，请再试一次",
		})
		return
	}

	text, durationMS, _, err := transcribeUploadedAudio(r.Context(), filename, data, transcribeFn)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusUnprocessableEntity,
			Code:    "praxis.assistant.voice_transcribe_failed",
			Message: err.Error(),
			Cause:   err,
		})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"text":        text,
		"duration_ms": durationMS,
	})
}

func isImageAttachment(ext, mimeType string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return strings.HasPrefix(strings.ToLower(mimeType), "image/")
}

func normalizeImageMime(ext, mimeType string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return strings.Split(mimeType, ";")[0]
	}
	return "image/png"
}

func isAudioAttachment(ext, mimeType string) bool {
	switch ext {
	case ".wav", ".mp3", ".m4a", ".webm", ".ogg", ".flac", ".aac", ".opus":
		return true
	}
	return strings.HasPrefix(strings.ToLower(mimeType), "audio/")
}

func trimAttachmentText(raw string) (string, int, bool, string) {
	cleaned := strings.TrimSpace(raw)
	runes := []rune(cleaned)
	origLen := len(runes)
	if origLen > maxStoredAttachmentChars {
		note := fmt.Sprintf("原文档共 %d 字，已保留前 %d 字，发送给模型时会按问题相关性自动精简", origLen, maxStoredAttachmentChars)
		return string(runes[:maxStoredAttachmentChars]), origLen, true, note
	}
	if origLen > maxSingleAttachmentPromptChars {
		note := fmt.Sprintf("原文档共 %d 字，发送给模型时会按问题相关性智能摘录（约 %d 字），避免上下文过长", origLen, maxSingleAttachmentPromptChars)
		return cleaned, origLen, true, note
	}
	return cleaned, origLen, false, ""
}

// condenseAttachmentForPrompt extracts the most relevant sections (head + question-matched paragraphs + tail)
// within a strict rune budget so large files never overload the LLM context window.
func condenseAttachmentForPrompt(question, content string, maxRunes int) (string, bool) {
	cleaned := strings.TrimSpace(content)
	runes := []rune(cleaned)
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return cleaned, false
	}

	headBudget := maxRunes * 38 / 100
	tailBudget := maxRunes * 15 / 100
	midBudget := maxRunes - headBudget - tailBudget

	head := strings.TrimSpace(string(runes[:headBudget]))
	tail := strings.TrimSpace(string(runes[len(runes)-tailBudget:]))

	midSection := string(runes[headBudget : len(runes)-tailBudget])
	paragraphs := strings.Split(midSection, "\n")
	keywords := extractQuestionTokens(question)

	type scoredPara struct {
		idx   int
		text  string
		score int
	}
	scored := make([]scoredPara, 0, len(paragraphs))
	for idx, p := range paragraphs {
		p = strings.TrimSpace(p)
		if len([]rune(p)) < 8 {
			continue
		}
		lower := strings.ToLower(p)
		score := 0
		for _, kw := range keywords {
			if strings.Contains(lower, kw) {
				score += 2
			}
		}
		if score > 0 {
			scored = append(scored, scoredPara{idx: idx, text: p, score: score})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].idx < scored[j].idx
	})

	var picked []scoredPara
	usedRunes := 0
	for _, sp := range scored {
		rlen := len([]rune(sp.text))
		if usedRunes+rlen+2 > midBudget {
			continue
		}
		picked = append(picked, sp)
		usedRunes += rlen + 2
		if usedRunes >= midBudget-80 {
			break
		}
	}
	sort.Slice(picked, func(i, j int) bool { return picked[i].idx < picked[j].idx })

	var out strings.Builder
	out.WriteString(fmt.Sprintf("[文档共 %d 字，已自动按开头+问题相关片段+结尾精简至约 %d 字]\n", len(runes), maxRunes))
	out.WriteString(head)
	if len(picked) > 0 {
		out.WriteString("\n\n...[与当前问题相关的摘录]...\n")
		for _, sp := range picked {
			out.WriteString(sp.text)
			out.WriteByte('\n')
		}
	} else {
		out.WriteString("\n\n...[中间内容因长度限制已省略]...\n")
	}
	out.WriteString("\n...[文档结尾]...\n")
	out.WriteString(tail)
	return out.String(), true
}

func extractQuestionTokens(q string) []string {
	lower := strings.ToLower(strings.TrimSpace(q))
	if lower == "" {
		return nil
	}
	seen := map[string]bool{}
	var tokens []string
	for _, part := range strings.FieldsFunc(lower, func(r rune) bool {
		return r <= ' ' || strings.ContainsRune(",.?!;:，。？！；：()（）[]【】\"'“”/\\", r)
	}) {
		r := []rune(part)
		if len(r) == 0 {
			continue
		}
		if len(r) >= 2 && !seen[part] {
			seen[part] = true
			tokens = append(tokens, part)
		}
		if len(r) >= 4 {
			for i := 0; i < len(r)-1 && len(tokens) < 24; i++ {
				if r[i] >= 0x4e00 && r[i+1] >= 0x4e00 {
					bg := string(r[i : i+2])
					if !seen[bg] {
						seen[bg] = true
						tokens = append(tokens, bg)
					}
				}
			}
		}
	}
	return tokens
}

func transcribeUploadedAudio(ctx context.Context, filename string, raw []byte, transcribeFn TranscribeAudioFunc) (string, int64, bool, error) {
	wavBytes, durationMS, clipped, err := normalizeAudioTo16kWAV(ctx, filename, raw)
	if err != nil {
		return "", 0, false, err
	}
	text, err := transcribeFn(ctx, wavBytes, durationMS)
	if err != nil {
		return "", durationMS, clipped, fmt.Errorf("语音转写失败：%w", err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", durationMS, clipped, errors.New("未识别到清晰人声，请靠近麦克风重试")
	}
	return text, durationMS, clipped, nil
}

func normalizeAudioTo16kWAV(ctx context.Context, filename string, raw []byte) ([]byte, int64, bool, error) {
	if isStandard16kMonoWAV(raw) {
		pcmBytes := int64(len(raw) - 44)
		durMS := pcmBytes * 1000 / (16000 * 2)
		if durMS <= maxAudioChatSeconds*1000 {
			if durMS < 100 {
				durMS = 100
			}
			return raw, durMS, false, nil
		}
	}

	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, 0, false, errors.New("未找到 ffmpeg，请先安装或上传 16kHz WAV 音频")
	}
	tmpDir, err := os.MkdirTemp("", "praxis-asr-*")
	if err != nil {
		return nil, 0, false, err
	}
	defer os.RemoveAll(tmpDir)

	ext := filepath.Ext(filename)
	if ext == "" || len(ext) > 10 {
		ext = ".bin"
	}
	inPath := filepath.Join(tmpDir, "input"+ext)
	outPath := filepath.Join(tmpDir, "output.wav")
	if err := os.WriteFile(inPath, raw, 0600); err != nil {
		return nil, 0, false, err
	}

	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(callCtx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", inPath,
		"-t", strconv.Itoa(maxAudioChatSeconds),
		"-ar", "16000",
		"-ac", "1",
		"-c:a", "pcm_s16le",
		"-fflags", "+bitexact",
		"-flags:a", "+bitexact",
		"-f", "wav",
		outPath,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, 0, false, fmt.Errorf("音频转码失败：%s", strings.TrimSpace(stderr.String()))
	}
	wavBytes, err := os.ReadFile(outPath)
	if err != nil || len(wavBytes) <= 44 {
		return nil, 0, false, errors.New("音频内容为空或无法解码")
	}
	pcmBytes := int64(len(wavBytes) - 44)
	durMS := pcmBytes * 1000 / (16000 * 2)
	if durMS < 100 {
		durMS = 100
	}
	clipped := durMS >= (maxAudioChatSeconds*1000 - 500)
	return wavBytes, durMS, clipped, nil
}

func isStandard16kMonoWAV(raw []byte) bool {
	if len(raw) <= 44 {
		return false
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" || string(raw[12:16]) != "fmt " {
		return false
	}
	audioFormat := binary.LittleEndian.Uint16(raw[20:22])
	channels := binary.LittleEndian.Uint16(raw[22:24])
	sampleRate := binary.LittleEndian.Uint32(raw[24:28])
	bitsPerSample := binary.LittleEndian.Uint16(raw[34:36])
	return audioFormat == 1 && channels == 1 && sampleRate == 16000 && bitsPerSample == 16 && string(raw[36:40]) == "data"
}

func extractDocxText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("不是有效的 .docx 文件")
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", errors.New("缺少 word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var out strings.Builder
	var inText bool
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				out.WriteByte('\t')
			case "br":
				out.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				out.Write(t)
			}
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", errors.New("文档中未提取到文字内容")
	}
	return text, nil
}

func extractXlsxText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("不是有效的 .xlsx 文件")
	}
	var sharedStrings []string
	var sheets []*zip.File
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" {
			sharedStrings = parseXlsxSharedStrings(f)
		} else if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			sheets = append(sheets, f)
		}
	}
	if len(sheets) == 0 {
		return "", errors.New("未找到工作表")
	}
	sort.Slice(sheets, func(i, j int) bool { return sheets[i].Name < sheets[j].Name })

	const maxSheets = 5
	const maxRowsPerSheet = 80
	var out strings.Builder
	for idx, sf := range sheets {
		if idx >= maxSheets {
			out.WriteString(fmt.Sprintf("\n...(共 %d 个工作表，仅提取前 %d 个)\n", len(sheets), maxSheets))
			break
		}
		rows := parseXlsxSheet(sf, sharedStrings)
		if len(rows) == 0 {
			continue
		}
		if idx > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(fmt.Sprintf("## Sheet %d (共 %d 行)\n", idx+1, len(rows)))
		for rIdx, row := range rows {
			if rIdx >= maxRowsPerSheet {
				out.WriteString(fmt.Sprintf("...(该表共 %d 行，仅展示前 %d 行)\n", len(rows), maxRowsPerSheet))
				break
			}
			out.WriteString(strings.Join(row, "\t"))
			out.WriteByte('\n')
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", errors.New("表格中未提取到单元格内容")
	}
	return text, nil
}

func parseXlsxSharedStrings(f *zip.File) []string {
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var items []string
	var current strings.Builder
	var inSI, inT bool
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "si" {
				inSI = true
				current.Reset()
			} else if t.Name.Local == "t" && inSI {
				inT = true
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inT = false
			} else if t.Name.Local == "si" {
				inSI = false
				items = append(items, current.String())
			}
		case xml.CharData:
			if inT {
				current.Write(t)
			}
		}
	}
	return items
}

func parseXlsxSheet(f *zip.File, shared []string) [][]string {
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var rows [][]string
	var currentRow []string
	var cellType string
	var cellVal strings.Builder
	var inCell, inVal, inInlineT bool
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				currentRow = currentRow[:0]
			case "c":
				inCell = true
				cellType = ""
				cellVal.Reset()
				for _, attr := range t.Attr {
					if attr.Name.Local == "t" {
						cellType = attr.Value
					}
				}
			case "v":
				if inCell {
					inVal = true
				}
			case "t":
				if inCell && cellType == "inlineStr" {
					inInlineT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inVal = false
			case "t":
				inInlineT = false
			case "c":
				if inCell {
					val := strings.TrimSpace(cellVal.String())
					if cellType == "s" {
						if idx, convErr := strconv.Atoi(val); convErr == nil && idx >= 0 && idx < len(shared) {
							val = shared[idx]
						}
					}
					currentRow = append(currentRow, val)
					inCell = false
				}
			case "row":
				hasNonEmpty := false
				for _, c := range currentRow {
					if c != "" {
						hasNonEmpty = true
						break
					}
				}
				if hasNonEmpty {
					rowCopy := make([]string, len(currentRow))
					copy(rowCopy, currentRow)
					rows = append(rows, rowCopy)
				}
			}
		case xml.CharData:
			if inVal || inInlineT {
				cellVal.Write(t)
			}
		}
	}
	return rows
}

func extractPDFText(ctx context.Context, data []byte) (string, error) {
	pyPath, err := exec.LookPath("python3")
	if err != nil {
		return "", errors.New("当前环境未安装 python3/pypdf，无法解析 PDF")
	}
	tmpDir, err := os.MkdirTemp("", "praxis-pdf-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	pdfPath := filepath.Join(tmpDir, "doc.pdf")
	if err := os.WriteFile(pdfPath, data, 0600); err != nil {
		return "", err
	}
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	const script = `import sys
from pypdf import PdfReader
reader = PdfReader(sys.argv[1])
parts = []
for i, page in enumerate(reader.pages[:40]):
    txt = (page.extract_text() or "").strip()
    if txt:
        parts.append(f"[Page {i+1}]\n{txt}")
print("\n\n".join(parts))
`
	cmd := exec.CommandContext(callCtx, pyPath, "-c", script, pdfPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("PDF 文本提取失败：%s", msg)
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", errors.New("该 PDF 未检测到可提取文字（可能是纯扫描图片型 PDF）")
	}
	return text, nil
}

func extractXlsxFullText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("不是有效的 .xlsx 文件")
	}
	var sharedStrings []string
	var sheets []*zip.File
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" {
			sharedStrings = parseXlsxSharedStrings(f)
		} else if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			sheets = append(sheets, f)
		}
	}
	if len(sheets) == 0 {
		return "", errors.New("未找到工作表")
	}
	sort.Slice(sheets, func(i, j int) bool { return sheets[i].Name < sheets[j].Name })

	var out strings.Builder
	for idx, sf := range sheets {
		rows := parseXlsxSheet(sf, sharedStrings)
		if len(rows) == 0 {
			continue
		}
		if idx > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(fmt.Sprintf("## Sheet %d (共 %d 行)\n", idx+1, len(rows)))
		for _, row := range rows {
			out.WriteString(strings.Join(row, "\t"))
			out.WriteByte('\n')
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", errors.New("表格中未提取到单元格内容")
	}
	return text, nil
}

func extractPDFFullText(ctx context.Context, data []byte) (string, error) {
	pyPath, err := exec.LookPath("python3")
	if err != nil {
		return "", errors.New("当前环境未安装 python3/pypdf，无法解析 PDF")
	}
	tmpDir, err := os.MkdirTemp("", "praxis-pdf-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	pdfPath := filepath.Join(tmpDir, "doc.pdf")
	if err := os.WriteFile(pdfPath, data, 0600); err != nil {
		return "", err
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	const script = `import sys
from pypdf import PdfReader
reader = PdfReader(sys.argv[1])
parts = []
for i, page in enumerate(reader.pages):
    txt = (page.extract_text() or "").strip()
    if txt:
        parts.append(f"[Page {i+1}]\n{txt}")
print("\n\n".join(parts))
`
	cmd := exec.CommandContext(callCtx, pyPath, "-c", script, pdfPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("PDF 文本提取失败：%s", msg)
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", errors.New("该 PDF 未检测到可提取文字（可能是纯扫描图片型 PDF）")
	}
	return text, nil
}

func randomJobID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
