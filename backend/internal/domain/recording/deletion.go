package recording

import (
	"errors"
	"time"
)

const (
	DeleteRecording                  = "recording.delete_session"
	AdvanceRecordingDeletion         = "recording_deletion.advance"
	RecordingDeletionObject          = "recording_deletion"
	ReadRecordingDeletion            = "recording_deletion.read"
	DeleteRecordingAudit             = "recorder.recording_deletion_requested"
	AdvanceDeletionAudit             = "recorder.recording_deletion_advanced"
	DeletionRevision                 = "2"
	DeletionAdvanceRevision          = "2"
	RecordingDeletionAdvanceRevision = "4"
	FieldDeletionRecording           = "source_recording_id"
	FieldDeletionAsset               = "audio_asset_id"
	FieldDeletionStep                = "step"
	FieldDeletionSequence            = "sequence"
	DeletionComplete                 = "complete"
	ParamDeletingRecording           = "deleting_recording"
	CodeDeleteConfirm                = "recorder.recording_deletion_confirmation_required"
	CodeRecordingDeleting            = "recorder.recording_deleting"
)

var ErrDeleteConfirm = errors.New("请确认永久删除这条录音。")

// A progress retry can only address an existing sequence. It cannot authorize
// an initial deletion, even when its target has no receipt.
func ValidDeletionRequest(confirmed bool, retrySequence int64) bool {
	if confirmed {
		return retrySequence == 0
	}
	return retrySequence > 0
}

func CanRetryDeletion(status, updatedAt string, now time.Time) bool {
	return status == string(Deleting) && cleanupStalled(updatedAt, now)
}

func cleanupStalled(updatedAt string, now time.Time) bool {
	updated, err := time.Parse(time.RFC3339Nano, updatedAt)
	return err == nil && now.Sub(updated) > 45*time.Second
}

type DeleteRequest struct {
	RecordingID   string `json:"recording_id"`
	Confirm       bool   `json:"confirm"`
	RetrySequence int64  `json:"retry_sequence,omitempty"`
}

type DeletionJob struct {
	Sequence int64 `json:"sequence"`
}

type DeletionReceipt struct {
	RecordingID string `json:"recording_id"`
	Status      string `json:"status"`
}

type DeletionState struct {
	ID, RecordingID, AudioAssetID, Owner, StorageKey string
	Sequence                                         int64
	Step                                             int64
	Complete                                         bool
}

func (s DeletionState) Receipt(done bool) DeletionReceipt {
	status := string(Deleting)
	if done {
		status = DeletionComplete
	}
	return DeletionReceipt{RecordingID: s.RecordingID, Status: status}
}
