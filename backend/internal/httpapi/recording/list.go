package recording

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type recordingRow struct {
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	Source     string           `json:"source"`
	OccasionID string           `json:"occasion_id,omitempty"`
	Status     recording.Status `json:"status"`
	DurationMS int64            `json:"duration_ms"`
	SavedAt    int64            `json:"saved_at"`
	RecordedAt int64            `json:"recorded_at,omitempty"`
}

type listResponse struct {
	Items   []recordingRow `json:"items"`
	Page    int            `json:"page"`
	Total   int            `json:"total"`
	HasNext bool           `json:"has_next"`
}

const pageSize = 20

func Mount(mux *http.ServeMux, engine runtimeengine.Engine, worker string, noteModelConfigured bool, history PreviewHistoryBoundary, onSpeakerLabeled ...func(context.Context, string)) {
	var speakerHook func(context.Context, string)
	if len(onSpeakerLabeled) > 0 {
		speakerHook = onSpeakerLabeled[0]
	}
	mountDeletion(mux, engine)
	mountOccasions(mux, engine)
	mountSpeakers(mux, engine, speakerHook)
	mountVoiceprints(mux, engine)
	mountPersonMemory(mux, engine)
	mountNote(mux, engine)
	mountNoteGeneration(mux, engine, worker, noteModelConfigured)
	mountTranscriptLayout(mux, engine)
	mountHighlights(mux, engine)
	mux.Handle("GET /api/recordings", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list(w, r, engine)
	})))
	mux.Handle("GET /api/recordings/{id}/transcript", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readTranscript(w, r, engine, worker, history)
	})))
	mux.Handle("PUT /api/recordings/{id}/transcript/text", middleware.RequirePermission(recording.EditTranscriptText, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		editTranscriptText(w, r, engine)
	})))
	mux.Handle("GET /api/recordings/{id}", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		item, err := engine.Get(r.Context(), recording.ObjectKey, r.PathValue("id"))
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		row, ok := projectRow(item)
		if !ok {
			writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "录音的分析状态无效。")
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, row)
	})))
	mux.Handle("POST /api/recordings/{id}/transcript/retry", middleware.RequirePermission(recording.RetryAnalysis, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		retryTranscript(w, r, engine)
	})))
}

func list(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1_000_000 {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: recording.InvalidPage, Message: "页码超出允许范围。"})
			return
		}
	}
	if occasion := r.URL.Query().Get("occasion_id"); occasion != "" {
		if !recording.ValidReference(occasion) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidOccasion, "场合编号无效。")
			return
		}
		if _, err := engine.Get(r.Context(), recording.OccasionObject, occasion); err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		listOccasionRecordings(w, r, engine, occasion, page)
		return
	}
	result, err := engine.List(r.Context(), recording.ObjectKey, runtimeengine.Query{
		Pagination:   runtimeengine.OffsetPage(page, pageSize),
		Sorts:        []runtimeengine.Sort{{Field: recording.FieldSavedAt, Direction: "desc"}},
		SelectFields: []string{recording.FieldTitle, recording.FieldSource, recording.FieldStatus, recording.FieldLength, recording.FieldSavedAt, recording.FieldRecordedAt, recording.FieldOccasion},
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	if result.PageInfo.Offset == nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: recording.UnavailablePage, Message: "暂时无法读取录音分页。"})
		return
	}
	info := result.PageInfo.Offset
	response := listResponse{Items: make([]recordingRow, 0, len(result.Items)), Page: info.Page, Total: info.Total, HasNext: info.HasNext}
	for _, item := range result.Items {
		row, ok := projectRow(item)
		if !ok {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: recording.UnavailablePage, Message: "录音的分析状态无效。"})
			return
		}
		response.Items = append(response.Items, row)
	}
	httpresponse.WriteJSON(w, http.StatusOK, response)
}

func listOccasionRecordings(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, occasion string, page int) {
	result, err := engine.ExecuteReadQuery(r.Context(), recording.OccasionRecordingsQuery, runtimeengine.ReadQueryRequest{
		Pagination: runtimeengine.OffsetPage(page, pageSize),
		Parameters: map[string]any{recording.FieldOccasion: occasion},
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	info := result.PageInfo.Offset
	if info == nil {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法读取录音分页。")
		return
	}
	response := listResponse{Items: make([]recordingRow, 0, len(result.Rows)), Page: info.Page, Total: info.Total, HasNext: info.HasNext}
	for _, fields := range result.Rows {
		id, _ := fields[recording.FieldID].(string)
		savedAtText, _ := fields[recording.FieldSavedAt].(string)
		savedAt, err := strconv.ParseInt(savedAtText, 10, 64)
		if err != nil {
			writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "录音的保存时间无效。")
			return
		}
		row, ok := projectRecording(id, fields, savedAt)
		if !ok {
			writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "录音的分析状态无效。")
			return
		}
		response.Items = append(response.Items, row)
	}
	httpresponse.WriteJSON(w, http.StatusOK, response)
}

func projectRow(item runtimeengine.Record) (recordingRow, bool) {
	savedText, _ := item.Fields[recording.FieldSavedAt].(string)
	savedAt, err := time.Parse(time.RFC3339Nano, savedText)
	if err != nil {
		return recordingRow{}, false
	}
	return projectRecording(item.ID, item.Fields, savedAt.UnixMilli())
}

func projectRecording(id string, fields map[string]any, savedAt int64) (recordingRow, bool) {
	title, _ := fields[recording.FieldTitle].(string)
	source, _ := fields[recording.FieldSource].(string)
	occasion, _ := fields[recording.FieldOccasion].(string)
	value, _ := fields[recording.FieldStatus].(string)
	status, ok := recording.ParseStatus(value)
	return recordingRow{ID: id, Title: title, Source: source, OccasionID: occasion, Status: status,
		DurationMS: integer(fields[recording.FieldLength]), SavedAt: savedAt, RecordedAt: recordTime(fields[recording.FieldRecordedAt])}, ok
}

func integer(value any) int64 {
	switch number := value.(type) {
	case int64:
		return number
	case int:
		return int64(number)
	case float64:
		return int64(number)
	case json.Number:
		value, _ := number.Int64()
		return value
	default:
		return 0
	}
}
