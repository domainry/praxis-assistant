package recording

import (
	"net/http"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

func mountContactDeletion(mux *http.ServeMux, engine runtimeengine.Engine) {
	mux.Handle("DELETE /api/contacts/{id}", middleware.RequirePermission(recording.DeleteContact, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Confirm       bool  `json:"confirm"`
			RetrySequence int64 `json:"retry_sequence"`
		}
		if !decodeCommand(w, r, &input, recording.CodeContactDeletionConfirm) {
			return
		}
		key, ok := projectActionKey(w, r, recording.CodeContactDeletionConfirm)
		if !ok {
			return
		}
		result, err := invokeDeletionAction(r.Context(), engine, runtimeengine.ActionRequest{
			ActionKey: recording.DeleteContact, ObjectKey: recording.ContactObject, IdempotencyKey: key,
			Input: recording.ContactDeletionRequest{ContactID: r.PathValue("id"), Confirm: input.Confirm, RetrySequence: input.RetrySequence},
		})
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		id, _ := result.Output[recording.FieldContactID].(string)
		writeContactDeletion(w, id, result.Output[recording.FieldStatus])
	})))
	mux.Handle("GET /api/contacts/{id}/deletion", middleware.RequirePermission(recording.ReadContactDeletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result, err := engine.List(r.Context(), recording.ContactDeletionObject, runtimeengine.Query{
			Pagination: runtimeengine.OffsetPage(1, 1), Filters: map[string]any{recording.FieldDeletionContact: r.PathValue("id")},
			SelectFields: []string{recording.FieldDeletionContact, recording.FieldStatus, recording.FieldDeletionSequence},
		})
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		if len(result.Items) == 0 {
			writeAudioError(w, r, http.StatusNotFound, recording.CodeInvalidInput, "未找到联系人的删除回执。")
			return
		}
		row := result.Items[0]
		receipt := recording.ContactDeletionReceipt{
			ContactID: recordText(row, recording.FieldDeletionContact),
			Status:    recordText(row, recording.FieldStatus),
		}
		w.Header().Set("Cache-Control", "private, no-store")
		progress := deletionProgress(row, receipt.Status, time.Now())
		httpresponse.WriteJSON(w, http.StatusOK, struct {
			recording.ContactDeletionReceipt
			deletionProgressResponse
		}{receipt, progress})
	})))
}

func writeContactDeletion(w http.ResponseWriter, id string, rawStatus any) {
	status, _ := rawStatus.(string)
	w.Header().Set("Cache-Control", "private, no-store")
	httpresponse.WriteJSON(w, http.StatusOK, recording.ContactDeletionReceipt{ContactID: id, Status: status})
}
