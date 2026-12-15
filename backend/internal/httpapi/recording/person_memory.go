package recording

import (
	"net/http"
	"strconv"
	"strings"

	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type personMemoryRow struct {
	ID                   string `json:"id"`
	Content              string `json:"content"`
	Status               string `json:"status"`
	Revision             int64  `json:"revision"`
	ConfirmedAt          int64  `json:"confirmed_at"`
	RecordingID          string `json:"recording_id"`
	RecordingTitle       string `json:"recording_title"`
	RecordedAt           int64  `json:"recorded_at,omitempty"`
	OccasionTitle        string `json:"occasion_title,omitempty"`
	OccasionStartsAt     int64  `json:"occasion_starts_at,omitempty"`
	OccasionLocation     string `json:"occasion_location,omitempty"`
	SceneName            string `json:"scene_name,omitempty"`
	CrossesOccasionRange bool   `json:"crosses_occasion_range,omitempty"`
	SegmentID            string `json:"segment_id"`
	StartMS              int64  `json:"start_ms"`
	EndMS                int64  `json:"end_ms"`
	SourceChanged        bool   `json:"source_changed"`
	CanEdit              bool   `json:"can_edit"`
	CanRemove            bool   `json:"can_remove"`
}

func mountPersonMemory(mux *http.ServeMux, engine runtimeengine.Engine) {
	mount := func(methodPath string, permission string, handler http.HandlerFunc) {
		mux.Handle(methodPath, middleware.RequirePermission(permission, handler))
	}
	mount("GET /api/contacts/{id}/person-memories", recording.ReadPersonMemory, func(w http.ResponseWriter, r *http.Request) {
		keyword := strings.TrimSpace(r.URL.Query().Get("q"))
		if !recording.ValidDirectorySearch(keyword) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeMemoryInvalid, "记忆搜索内容过长或格式无效。")
			return
		}
		params := map[string]any{recording.FieldContact: r.PathValue("id")}
		if keyword != "" {
			params[recording.ParamDirectoryKeyword] = keyword
		}
		requestIdentity, _ := identity.RequestIdentityFromContext(r.Context())
		edit := requestIdentity.Principal.HasPermission(recording.EditPersonMemory)
		remove := requestIdentity.Principal.HasPermission(recording.RemovePersonMemory)
		readRecordingCollection(w, r, engine, recording.ContactObject, recording.PersonMemoryQuery, params, func(row map[string]any) personMemoryRow {
			return projectPersonMemory(row, edit, remove)
		})
	})
	mount("POST /api/person-memories", recording.CreatePersonMemory, func(w http.ResponseWriter, r *http.Request) {
		var input recording.PersonMemoryCreate
		if decodeCommand(w, r, &input, recording.CodeMemoryInvalid) {
			invokeIdentifiedAction(w, r, engine, recording.CreatePersonMemory, recording.PersonMemoryObject, "", input, http.StatusCreated, recording.CodeMemoryInvalid)
		}
	})
	mount("PUT /api/person-memories/{id}", recording.EditPersonMemory, func(w http.ResponseWriter, r *http.Request) {
		var input recording.PersonMemoryEdit
		if decodeCommand(w, r, &input, recording.CodeMemoryInvalid) {
			input.MemoryID = r.PathValue("id")
			invokeIdentifiedAction(w, r, engine, recording.EditPersonMemory, recording.PersonMemoryObject, "", input, http.StatusOK, recording.CodeMemoryInvalid)
		}
	})
	mount("DELETE /api/person-memories/{id}", recording.RemovePersonMemory, func(w http.ResponseWriter, r *http.Request) {
		var input recording.PersonMemoryRemove
		if decodeCommand(w, r, &input, recording.CodeMemoryInvalid) {
			input.MemoryID = r.PathValue("id")
			invokeIdentifiedAction(w, r, engine, recording.RemovePersonMemory, recording.PersonMemoryObject, "", input, http.StatusOK, recording.CodeMemoryInvalid)
		}
	})
}

func projectPersonMemory(row map[string]any, canEdit, canRemove bool) personMemoryRow {
	field := func(key string) string { value, _ := row[key].(string); return value }
	confirmedAt, _ := strconv.ParseInt(field(recording.FieldConfirmedAt), 10, 64)
	recordedAt, _ := strconv.ParseInt(field(recording.FieldRecordedAt), 10, 64)
	occasionStarts, _ := strconv.ParseInt(field(recording.FieldOccasionStartsAt), 10, 64)
	evidence, verified := row[recording.FieldEvidenceText].(string)
	valid := verified && evidence != "" && recording.TranscriptTextSHA(evidence) == field(recording.FieldSourceTextSHA)
	return personMemoryRow{
		ID: field(recording.FieldID), Content: field(recording.FieldMemoryContent), Status: field(recording.FieldStatus),
		Revision: integer(row[recording.FieldRevision]), ConfirmedAt: confirmedAt,
		RecordingID: field(recording.RecordingID), RecordingTitle: field(recording.FieldRecordingTitle), SegmentID: field(recording.FieldSegment),
		RecordedAt: recordedAt, OccasionTitle: field(recording.FieldOccasionTitle), SceneName: field(recording.FieldSceneName),
		OccasionStartsAt: occasionStarts, OccasionLocation: field(recording.FieldOccasionLocation),
		CrossesOccasionRange: integer(row[recording.FieldCrossesOccasionRange]) > 0,
		StartMS:              integer(row[recording.FieldStartMS]), EndMS: integer(row[recording.FieldEndMS]),
		SourceChanged: !valid, CanEdit: canEdit && valid && field(recording.FieldContactStatus) == recording.ContactActive, CanRemove: canRemove,
	}
}
