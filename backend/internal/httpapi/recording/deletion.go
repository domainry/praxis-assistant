package recording

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/mutation"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type deletionProgressResponse struct {
	CanRetry      bool  `json:"can_retry"`
	RetrySequence int64 `json:"retry_sequence,omitempty"`
}

func deletionProgress(row runtimeengine.Record, status string, now time.Time) deletionProgressResponse {
	if !recording.CanRetryDeletion(status, row.UpdatedAt, now) {
		return deletionProgressResponse{}
	}
	return deletionProgressResponse{CanRetry: true, RetrySequence: integer(row.Fields[recording.FieldDeletionSequence])}
}

func mountDeletion(mux *http.ServeMux, engine runtimeengine.Engine) {
	mux.Handle("DELETE /api/recordings/{id}", middleware.RequirePermission(recording.DeleteRecording, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Confirm       bool  `json:"confirm"`
			RetrySequence int64 `json:"retry_sequence"`
		}
		key := r.Header.Get("Idempotency-Key")
		if !idempotencyKey.MatchString(key) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "删除录音需要有效的请求编号。")
			return
		}
		if !decodeCommand(w, r, &input, recording.CodeInvalidInput) {
			return
		}
		key, ok := scopedActionKey(w, r, key)
		if !ok {
			return
		}
		result, err := invokeDeletionAction(r.Context(), engine, runtimeengine.ActionRequest{
			ActionKey: recording.DeleteRecording, ObjectKey: recording.ObjectKey, IdempotencyKey: key,
			Input: recording.DeleteRequest{RecordingID: r.PathValue("id"), Confirm: input.Confirm, RetrySequence: input.RetrySequence},
		})
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		writeDeletionReceipt(w, result.Output)
	})))
	mux.Handle("GET /api/recordings/{id}/deletion", middleware.RequirePermission(recording.ReadRecordingDeletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result, err := engine.List(r.Context(), recording.RecordingDeletionObject, runtimeengine.Query{
			Pagination:   runtimeengine.OffsetPage(1, 1),
			Filters:      map[string]any{recording.FieldDeletionRecording: r.PathValue("id")},
			SelectFields: []string{recording.FieldDeletionRecording, recording.FieldStatus, recording.FieldDeletionSequence},
		})
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		if len(result.Items) == 0 {
			writeAudioError(w, r, http.StatusNotFound, recording.CodeInvalidInput, "未找到这条录音的删除回执。")
			return
		}
		row := result.Items[0]
		receipt := recording.DeletionReceipt{
			RecordingID: recordText(row, recording.FieldDeletionRecording),
			Status:      recordText(row, recording.FieldStatus),
		}
		w.Header().Set("Cache-Control", "private, no-store")
		progress := deletionProgress(row, receipt.Status, time.Now())
		httpresponse.WriteJSON(w, http.StatusOK, struct {
			recording.DeletionReceipt
			deletionProgressResponse
		}{receipt, progress})
	})))
	mux.Handle("GET /api/recording-deletions", middleware.RequirePermission(recording.ReadRecordingDeletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, ok := listDirectory(w, r, engine, recording.RecordingDeletionObject, "",
			[]runtimeengine.Sort{{Field: recording.FieldDeletionRecording, Direction: "asc"}},
			map[string]any{recording.FieldStatus: string(recording.Deleting)}, recording.FieldDeletionRecording)
		if !ok {
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		writeDirectory(w, page, func(item runtimeengine.Record) string {
			return recordText(item, recording.FieldDeletionRecording)
		})
	})))
}

func invokeDeletionAction(ctx context.Context, engine runtimeengine.Engine, request runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	const attempts = 3
	for attempt := 1; ; attempt++ {
		result, err := engine.InvokeAction(ctx, request)
		if attempt == attempts || ctx.Err() != nil || !isDeletionSerializationRollback(err) {
			return result, err
		}
		// Give the other transaction time to publish its receipt. Each retry
		// reclaims the same request key and reads the latest persisted state.
		timer := time.NewTimer(time.Duration(attempt) * 25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return result, err
		case <-timer.C:
		}
	}
}

func isDeletionSerializationRollback(err error) bool {
	if mutation.IsTransactionCommitUnknown(err) {
		return false
	}
	// A Runtime internal error can carry SQLSTATE 40001 from a locking read.
	var databaseError interface{ SQLState() string }
	return mutation.IsTransactionTransient(err, mutation.TransactionTransientSerializationFailure) ||
		(errors.As(err, &databaseError) && databaseError.SQLState() == "40001")
}

func writeDeletionReceipt(w http.ResponseWriter, fields map[string]any) {
	id, _ := fields[recording.RecordingID].(string)
	status, _ := fields[recording.FieldStatus].(string)
	w.Header().Set("Cache-Control", "private, no-store")
	httpresponse.WriteJSON(w, http.StatusOK, recording.DeletionReceipt{RecordingID: id, Status: status})
}
