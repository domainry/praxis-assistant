package recording

import (
	"context"
	"net/http"
	"strconv"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type speechEvidence struct {
	ID                   string `json:"id"`
	RecordingID          string `json:"recording_id"`
	Title                string `json:"title"`
	OccasionTitle        string `json:"occasion_title,omitempty"`
	CrossesOccasionRange bool   `json:"crosses_occasion_range,omitempty"`
	StartMS              int64  `json:"start_ms"`
	Text                 string `json:"text"`
}

type transcriptSpeakerRow struct {
	ID          string `json:"id"`
	ContactName string `json:"contact_name,omitempty"`
	StartMS     int64  `json:"start_ms"`
}

func mountSpeakers(mux *http.ServeMux, engine runtimeengine.Engine, onSpeakerLabeled ...func(context.Context, string)) {
	var speakerHook func(context.Context, string)
	if len(onSpeakerLabeled) > 0 {
		speakerHook = onSpeakerLabeled[0]
	}
	mux.Handle("PUT /api/recordings/{id}/transcript/speaker", middleware.RequirePermission(recording.ReassignSegmentSpeaker, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input recording.SegmentSpeakerEdit
		if decodeCommand(w, r, &input, recording.CodeSegmentSpeakerInvalid) {
			request := recording.SegmentSpeakerRequest{RecordingID: r.PathValue("id"), Edit: input}
			invokeIdentifiedAction(w, r, engine, recording.ReassignSegmentSpeaker, recording.ObjectKey, "", request, http.StatusOK, recording.CodeSegmentSpeakerInvalid)
		}
	})))
	mux.Handle("GET /api/recordings/{id}/transcript/speakers", middleware.RequirePermission(recording.ReassignSegmentSpeaker, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readRecordingCollection(w, r, engine, recording.ObjectKey, recording.TranscriptSpeakersQuery, map[string]any{recording.FieldRecording: r.PathValue("id")},
			func(row map[string]any) transcriptSpeakerRow {
				id, _ := row[recording.FieldID].(string)
				contact, _ := row[recording.FieldContactName].(string)
				return transcriptSpeakerRow{ID: id, ContactName: contact, StartMS: integer(row[recording.FieldStartMS])}
			})
	})))
	mux.Handle("PUT /api/recordings/{id}/speaker-label", middleware.RequirePermission(recording.LabelSpeaker, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input recording.SpeakerInput
		if decodeCommand(w, r, &input, recording.CodeInvalidSpeaker) {
			recID := r.PathValue("id")
			request := recording.LabelSpeakerRequest{RecordingID: recID, Label: input}
			invokeIdentifiedAction(w, r, engine, recording.LabelSpeaker, recording.ObjectKey, "", request, http.StatusOK, recording.CodeInvalidSpeaker)
			if speakerHook != nil {
				speakerHook(r.Context(), recID)
			}
		}
	})))
	mux.Handle("GET /api/occasions/{id}/confirmed-speakers", middleware.RequirePermission(recording.OccasionRead, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readRecordingCollection(w, r, engine, recording.OccasionObject, recording.OccasionSpeakersQuery, map[string]any{recording.FieldOccasion: r.PathValue("id")},
			projectNamedReadRow)
	})))
	mux.Handle("GET /api/contacts/{id}/speech", middleware.RequirePermission(recording.ContactRead, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readRecordingCollection(w, r, engine, recording.ContactObject, recording.ContactSpeechQuery, map[string]any{recording.FieldContact: r.PathValue("id")},
			func(row map[string]any) speechEvidence {
				id, _ := row[recording.FieldID].(string)
				recordingID, _ := row[recording.RecordingID].(string)
				title, _ := row[recording.FieldTitle].(string)
				occasionTitle, _ := row[recording.FieldOccasionTitle].(string)
				text, _ := row[recording.FieldText].(string)
				return speechEvidence{
					ID: id, RecordingID: recordingID, Title: title, OccasionTitle: occasionTitle,
					CrossesOccasionRange: integer(row[recording.FieldCrossesOccasionRange]) > 0,
					StartMS:              integer(row[recording.FieldStartMS]), Text: text,
				}
			})
	})))
}

func projectNamedReadRow(row map[string]any) namedRow {
	id, _ := row[recording.FieldID].(string)
	name, _ := row[recording.FieldName].(string)
	return namedRow{ID: id, Name: name}
}

func readRecordingCollection[T any](w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, object, query string, parameters map[string]any, project func(map[string]any) T) {
	result, ok := readRecordingPage(w, r, engine, object, query, parameters)
	if ok {
		writeRecordingPage(w, r, result, project)
	}
}

func readRecordingPage(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, object, query string, parameters map[string]any) (runtimeengine.ReadQueryResult, bool) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1_000_000 {
			writeAudioError(w, r, http.StatusBadRequest, recording.InvalidPage, "页码超出允许范围。")
			return runtimeengine.ReadQueryResult{}, false
		}
	}
	id := r.PathValue("id")
	item, err := engine.Get(r.Context(), object, id)
	if err != nil {
		writeRuntimeError(w, r, err)
		return runtimeengine.ReadQueryResult{}, false
	}
	if object == recording.ObjectKey && item.Fields[recording.FieldStatus] == string(recording.Deleting) {
		writeAudioError(w, r, http.StatusConflict, recording.CodeRecordingDeleting, "录音正在删除。")
		return runtimeengine.ReadQueryResult{}, false
	}
	result, err := engine.ExecuteReadQuery(r.Context(), query, runtimeengine.ReadQueryRequest{
		Pagination: runtimeengine.OffsetPage(page, pageSize),
		Parameters: parameters,
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return runtimeengine.ReadQueryResult{}, false
	}
	return result, true
}

func writeRecordingPage[T any](w http.ResponseWriter, r *http.Request, result runtimeengine.ReadQueryResult, project func(map[string]any) T) {
	info := result.PageInfo.Offset
	if info == nil {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法读取分页。")
		return
	}
	items := make([]T, 0, len(result.Rows))
	for _, row := range result.Rows {
		items = append(items, project(row))
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpresponse.WriteJSON(w, http.StatusOK, directoryPage[T]{Items: items, Page: info.Page, HasNext: info.HasNext})
}
