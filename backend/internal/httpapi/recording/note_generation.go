package recording

import (
	"net/http"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type noteGenerationResponse struct {
	Template string `json:"template,omitempty"`
	recording.NoteGenerationState
	Configured     bool   `json:"configured"`
	CanGenerate    bool   `json:"can_generate"`
	CanResume      bool   `json:"can_resume"`
	FailureMessage string `json:"failure_message,omitempty"`
}

func mountNoteGeneration(mux *http.ServeMux, engine runtimeengine.Engine, worker string, configured bool) {
	mux.Handle("GET /api/recordings/{id}/note-generation", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		row, err := engine.Get(r.Context(), recording.ObjectKey, r.PathValue("id"))
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		principal, _ := identity.RequestIdentityFromContext(r.Context())
		status := recordText(row, recording.FieldNoteGenerationStatus)
		if status == "" {
			status = recording.NoteGenerationIdle
		}
		state := recording.NoteGenerationState{
			Status: status, Attempt: integer(row.Fields[recording.FieldNoteGenerationAttempt]),
			Count: integer(row.Fields[recording.FieldNoteGenerationCount]), FailureCode: recordText(row, recording.FieldNoteGenerationFailure),
			ModelKey:    recordText(row, recording.FieldNoteGenerationModelKey),
			RequestedAt: recordTime(row.Fields[recording.FieldNoteGenerationRequestedAt]),
			NextBatch:   integer(row.Fields[recording.FieldNoteGenerationNextBatch]),
			Worker:      recordText(row, recording.FieldNoteGenerationWorker),
		}
		now := time.Now().UnixMilli()
		canGenerate := configured && row.Fields[recording.FieldStatus] == string(recording.Succeeded) && principal.Principal.HasPermission(recording.GenerateNoteDrafts)
		canResume := canGenerate && state.CanResume(worker, now)
		if !canResume && state.Expired(now) {
			state.Status = string(recording.Failed)
			state.FailureCode = recording.CodeNoteGenerationExpired
		}
		response := noteGenerationResponse{
			Template:            recording.NormalizeNoteTemplate(recordText(row, recording.FieldNoteGenerationTemplate)),
			NoteGenerationState: state, Configured: configured,
			CanGenerate: canGenerate, CanResume: canResume,
		}
		if state.Status == string(recording.Failed) {
			response.FailureMessage = recording.NoteGenerationMessage(state.FailureCode)
		}
		w.Header().Set("Cache-Control", "private, no-store")
		httpresponse.WriteJSON(w, http.StatusOK, response)
	})))
	mux.Handle("POST /api/recordings/{id}/note-generation", middleware.RequirePermission(recording.GenerateNoteDrafts, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input recording.NoteGenerationRequest
		if !decodeCommand(w, r, &input, recording.CodeNoteInvalid) {
			return
		}
		request := recording.QueueNoteGenerationRequest{RecordingID: r.PathValue("id"), Generation: input}
		result, ok := invokeProjectAction(w, r, engine, recording.GenerateNoteDrafts, recording.ObjectKey, "", request, recording.CodeNoteInvalid)
		if !ok {
			return
		}
		status, _ := result.Output[recording.FieldStatus].(string)
		if status != string(recording.Queued) {
			writeAudioError(w, r, http.StatusInternalServerError, recording.CodeNoteGenerationUnavailable, "暂时无法读取生成请求。")
			return
		}
		httpresponse.WriteJSON(w, http.StatusAccepted, noteGenerationResponse{
			NoteGenerationState: recording.NoteGenerationState{
				Status: status, Attempt: integer(result.Output[recording.FieldNoteRunAttempt]),
				NextBatch: integer(result.Output[recording.FieldNoteCompletedBatches]),
			},
			Configured: configured, CanGenerate: configured,
		})
	})))
}
