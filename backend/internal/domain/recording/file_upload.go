package recording

import "strings"

const (
	FileUploadChunkBytes = 1 << 20
	clipUploadPrefix     = "clip-v1-"
	CodeUploadSequence   = "recorder.file_upload_sequence_conflict"
	CodeUploadChecksum   = "recorder.file_upload_checksum_invalid"
	CodeUploadQuota      = "recorder.file_upload_draft_limit"
)

func IsClipUpload(id string) bool {
	digest, ok := strings.CutPrefix(id, clipUploadPrefix)
	return ok && SHA256(digest)
}

type FileUploadChunk struct {
	Sequence  int64  `json:"sequence"`
	FileBytes int64  `json:"file_bytes"`
	SHA256    string `json:"sha256"`
}

func (c FileUploadChunk) Size() int64 {
	return min(FileUploadChunkBytes, c.FileBytes-c.Sequence*FileUploadChunkBytes)
}

type uploadSize int64

func (size uploadSize) allowed(limit int64) bool {
	return size > 0 && int64(size) <= limit
}

func (c FileUploadChunk) Valid(limit int64) bool {
	return uploadSize(c.FileBytes).allowed(limit) && c.Sequence >= 0 &&
		c.Sequence <= (c.FileBytes-1)/FileUploadChunkBytes && SHA256(c.SHA256)
}

type CompleteFileUpload struct {
	Title             string `json:"title"`
	OccasionID        string `json:"occasion_id,omitempty"`
	RecordedAt        int64  `json:"recorded_at,omitempty"`
	FileBytes         int64  `json:"file_bytes"`
	ClipArchiveSHA256 string `json:"clip_archive_sha256,omitempty"`
}

type PreparedFileUpload struct {
	Audio       Audio
	Fingerprint string
}

func (c CompleteFileUpload) Valid(limit int64) bool {
	return uploadSize(c.FileBytes).allowed(limit) && c.hasValidMetadata() &&
		(c.ClipArchiveSHA256 == "" || SHA256(c.ClipArchiveSHA256))
}

func (c CompleteFileUpload) hasValidMetadata() bool {
	return ValidateIdentity(c.Title, SourceFile) && referenceID(c.OccasionID).optional() && recordingInstant(c.RecordedAt).valid()
}

type FileUploadProgress struct {
	FileBytes     int64             `json:"file_bytes"`
	ReceivedBytes int64             `json:"received_bytes"`
	Chunks        []FileUploadChunk `json:"chunks,omitempty"`
}

type FileUploadRepair struct {
	Sequences []int64
}

func (*FileUploadRepair) Error() string {
	return "服务端文件分段校验失败，请重试上传原文件。"
}

type FileUploadDiscardVersion struct {
	ReceivedBytes int64  `json:"received_bytes"`
	Revision      string `json:"revision"`
	Prepared      bool   `json:"prepared"`
}
