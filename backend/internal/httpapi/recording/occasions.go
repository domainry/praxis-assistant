package recording

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type directoryPage[T any] struct {
	Items   []T  `json:"items"`
	Page    int  `json:"page"`
	HasNext bool `json:"has_next"`
}

type namedRow struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Notes      string `json:"notes,omitempty"`
	Status     string `json:"status,omitempty"`
	CanArchive bool   `json:"can_archive,omitempty"`
	CanDelete  bool   `json:"can_delete,omitempty"`
}

type occasionRow struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	SceneID  string `json:"scene_id"`
	StartsAt int64  `json:"starts_at"`
	EndsAt   int64  `json:"ends_at,omitempty"`
	Location string `json:"location,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

type participantRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

type occasionRangeRow struct {
	ID         string `json:"id"`
	OccasionID string `json:"occasion_id"`
	Title      string `json:"title"`
	SceneName  string `json:"scene_name"`
	StartMS    int64  `json:"start_ms"`
	EndMS      int64  `json:"end_ms"`
}

func mountOccasions(mux *http.ServeMux, engine runtimeengine.Engine) {
	mount := func(pattern, permission string, handler http.HandlerFunc) {
		mux.Handle(pattern, middleware.RequirePermission(permission, handler))
	}
	mountDirectory(mux, engine, "scenes", recording.SceneObject, recording.SceneRead, recording.SceneCreate, recording.SceneUpdate, false)
	mountDirectory(mux, engine, "contacts", recording.ContactObject, recording.ContactRead, recording.ContactCreate, recording.ContactUpdate, true)
	mountContactDeletion(mux, engine)
	mount("PUT /api/contacts/{id}/archive", recording.ArchiveContact, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Confirmed bool `json:"confirmed"`
		}
		if decodeCommand(w, r, &body, recording.CodeContactArchiveConfirm) {
			input := recording.ArchiveContactInput{ContactID: r.PathValue("id"), Confirmed: body.Confirmed}
			invokeIdentifiedAction(w, r, engine, recording.ArchiveContact, recording.ContactObject, "", input, http.StatusOK, recording.CodeContactArchiveConfirm)
		}
	})
	mount("GET /api/occasions", recording.OccasionRead, func(w http.ResponseWriter, r *http.Request) {
		page, ok := listDirectory(w, r, engine, recording.OccasionObject, recording.FieldTitle,
			[]runtimeengine.Sort{{Field: recording.FieldStartsAt, Direction: "desc"}}, nil)
		if ok {
			writeDirectory(w, page, projectOccasion)
		}
	})
	mount("GET /api/occasions/{id}", recording.OccasionRead, func(w http.ResponseWriter, r *http.Request) {
		item, err := engine.Get(r.Context(), recording.OccasionObject, r.PathValue("id"))
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, projectOccasion(item))
	})
	mount("POST /api/occasions", recording.CreateOccasion, func(w http.ResponseWriter, r *http.Request) {
		saveOccasionContext(w, r, engine, recording.CreateOccasion, http.StatusCreated)
	})
	mount("PUT /api/occasions/{id}", recording.EditOccasion, func(w http.ResponseWriter, r *http.Request) {
		saveOccasionContext(w, r, engine, recording.EditOccasion, http.StatusOK)
	})
	mount("GET /api/occasions/{id}/participants", recording.OccasionRead, func(w http.ResponseWriter, r *http.Request) {
		readRecordingCollection(w, r, engine, recording.OccasionObject, recording.OccasionParticipantsQuery,
			map[string]any{recording.FieldOccasion: r.PathValue("id")}, func(row map[string]any) participantRow {
				person := projectNamedReadRow(row)
				source, _ := row[recording.FieldSource].(string)
				return participantRow{ID: person.ID, Name: person.Name, Source: source}
			})
	})
	mount("GET /api/contacts/{id}/occasions", recording.ContactRead, func(w http.ResponseWriter, r *http.Request) {
		readRecordingCollection(w, r, engine, recording.ContactObject, recording.ContactOccasionsQuery,
			map[string]any{recording.FieldContact: r.PathValue("id")}, func(row map[string]any) occasionRow {
				id, _ := row[recording.FieldID].(string)
				return projectOccasion(runtimeengine.Record{ID: id, Fields: row})
			})
	})
	mount("PUT /api/occasions/{id}/participants/{contact}", recording.SetParticipant, func(w http.ResponseWriter, r *http.Request) {
		input := recording.ParticipantInput{OccasionID: r.PathValue("id"), ContactID: r.PathValue("contact"), Operation: recording.ParticipantAdd}
		invokeOccasion(w, r, engine, recording.SetParticipant, recording.OccasionObject, "", input, http.StatusOK)
	})
	mount("DELETE /api/occasions/{id}/participants/{contact}", recording.SetParticipant, func(w http.ResponseWriter, r *http.Request) {
		input := recording.ParticipantInput{OccasionID: r.PathValue("id"), ContactID: r.PathValue("contact"), Operation: recording.ParticipantRemove}
		invokeOccasion(w, r, engine, recording.SetParticipant, recording.OccasionObject, "", input, http.StatusOK)
	})
	mount("PUT /api/recordings/{id}/occasion", recording.AssignOccasion, func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			OccasionID string `json:"occasion_id,omitempty"`
		}
		if decodeDirectoryInput(w, r, &input) {
			assignment := recording.OccasionAssignment{RecordingID: r.PathValue("id"), OccasionID: input.OccasionID}
			invokeOccasion(w, r, engine, recording.AssignOccasion, recording.ObjectKey, "", assignment, http.StatusOK)
		}
	})
	mount("GET /api/recordings/{id}/occasion-ranges", recording.Read, func(w http.ResponseWriter, r *http.Request) {
		readRecordingCollection(w, r, engine, recording.ObjectKey, recording.OccasionRangesQuery,
			map[string]any{recording.FieldRecording: r.PathValue("id")}, func(row map[string]any) occasionRangeRow {
				id, _ := row[recording.FieldID].(string)
				occasion, _ := row["occasion_id"].(string)
				title, _ := row[recording.FieldTitle].(string)
				scene, _ := row[recording.FieldSceneName].(string)
				return occasionRangeRow{ID: id, OccasionID: occasion, Title: title, SceneName: scene,
					StartMS: integer(row[recording.FieldStartMS]), EndMS: integer(row[recording.FieldEndMS])}
			})
	})
	mount("PUT /api/recordings/{id}/occasion-ranges", recording.EditOccasionRange, func(w http.ResponseWriter, r *http.Request) {
		var input recording.OccasionRangeEdit
		if decodeDirectoryInput(w, r, &input) {
			request := recording.OccasionRangeRequest{RecordingID: r.PathValue("id"), Edit: input}
			invokeOccasion(w, r, engine, recording.EditOccasionRange, recording.ObjectKey, "", request, http.StatusOK)
		}
	})
}

func saveOccasionContext(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, action string, status int) {
	var input recording.OccasionInput
	if !decodeDirectoryInput(w, r, &input) {
		return
	}
	if input.OccasionID != "" {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidOccasion, "请通过当前场合地址提交更改。")
		return
	}
	input.OccasionID = r.PathValue("id")
	invokeOccasion(w, r, engine, action, recording.OccasionObject, "", input, status)
}

func mountDirectory(mux *http.ServeMux, engine runtimeengine.Engine, route, object, read, create, update string, contact bool) {
	path := "/api/" + route
	mux.Handle("GET "+path, middleware.RequirePermission(read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var filters map[string]any
		if contact && r.URL.Query().Get("active_only") == "true" {
			filters = map[string]any{recording.FieldStatus: recording.ContactActive}
		}
		page, ok := listDirectory(w, r, engine, object, recording.FieldName, []runtimeengine.Sort{{Field: recording.FieldName, Direction: "asc"}}, filters)
		if ok {
			writeDirectory(w, page, func(entry runtimeengine.Record) namedRow { return projectName(r, entry, contact) })
		}
	})))
	mux.Handle("GET "+path+"/{id}", middleware.RequirePermission(read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entry, err := engine.Get(r.Context(), object, r.PathValue("id"))
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, projectName(r, entry, contact))
	})))
	mux.Handle("POST "+path, middleware.RequirePermission(create, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contact {
			saveContactProfile(w, r, engine, create, http.StatusCreated)
			return
		}
		saveScene(w, r, engine, create, http.StatusCreated)
	})))
	mux.Handle("PUT "+path+"/{id}", middleware.RequirePermission(update, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contact {
			saveContactProfile(w, r, engine, update, http.StatusOK)
			return
		}
		saveScene(w, r, engine, update, http.StatusOK)
	})))
}

func saveContactProfile(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, action string, status int) {
	var body struct {
		Name  string `json:"name"`
		Notes string `json:"notes,omitempty"`
	}
	if !decodeDirectoryInput(w, r, &body) {
		return
	}
	input := recording.ContactProfileInput{ContactID: r.PathValue("id"), Name: body.Name, Notes: body.Notes}
	result, ok := invokeProjectAction(w, r, engine, action, recording.ContactObject, "", input, recording.CodeInvalidOccasion)
	if !ok {
		return
	}
	id, _ := result.Output[recording.FieldID].(string)
	if id == "" {
		writeAudioError(w, r, http.StatusInternalServerError, recording.CodeInvalidOccasion, "暂时无法读取已保存的联系人。")
		return
	}
	entry, err := engine.Get(r.Context(), recording.ContactObject, id)
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, status, projectName(r, entry, true))
}

func saveScene(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, action string, status int) {
	var body struct {
		Name  string `json:"name"`
		Notes string `json:"notes,omitempty"`
	}
	if !decodeDirectoryInput(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Notes) != "" {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidOccasion, "请填写有效名称。")
		return
	}
	input := recording.SceneInput{SceneID: r.PathValue("id"), Name: body.Name}
	result, ok := invokeProjectAction(w, r, engine, action, recording.SceneObject, "", input, recording.CodeInvalidOccasion)
	if !ok {
		return
	}
	id, _ := result.Output[recording.FieldID].(string)
	if id == "" {
		writeAudioError(w, r, http.StatusInternalServerError, recording.CodeInvalidOccasion, "暂时无法读取已保存的场景。")
		return
	}
	entry, err := engine.Get(r.Context(), recording.SceneObject, id)
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, status, projectName(r, entry, false))
}

func listDirectory(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, object, searchField string, sorts []runtimeengine.Sort, filters map[string]any, selectFields ...string) (runtimeengine.Page, bool) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1_000_000 {
			writeAudioError(w, r, http.StatusBadRequest, recording.InvalidPage, "页码超出允许范围。")
			return runtimeengine.Page{}, false
		}
	}
	query := runtimeengine.Query{Pagination: runtimeengine.OffsetPage(page, pageSize), Sorts: sorts, Filters: filters, SelectFields: selectFields}
	if searchField != "" {
		query.Search = strings.TrimSpace(r.URL.Query().Get("q"))
		query.SearchFields = []string{searchField}
	}
	result, err := engine.List(r.Context(), object, query)
	if err != nil {
		writeRuntimeError(w, r, err)
		return runtimeengine.Page{}, false
	}
	if result.PageInfo.Offset == nil {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法读取分页。")
		return runtimeengine.Page{}, false
	}
	return result, true
}

func writeDirectory[T any](w http.ResponseWriter, page runtimeengine.Page, project func(runtimeengine.Record) T) {
	items := make([]T, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, project(item))
	}
	info := page.PageInfo.Offset
	httpresponse.WriteJSON(w, http.StatusOK, directoryPage[T]{Items: items, Page: info.Page, HasNext: info.HasNext})
}

func invokeOccasion(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, action, object, id string, input any, status int) {
	invokeIdentifiedAction(w, r, engine, action, object, id, input, status, recording.CodeInvalidOccasion)
}

func invokeIdentifiedAction(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, action, object, id string, input any, status int, invalidCode string) {
	result, ok := invokeProjectAction(w, r, engine, action, object, id, input, invalidCode)
	if !ok {
		return
	}
	created, _ := result.Output[recording.FieldID].(string)
	if created == "" {
		writeAudioError(w, r, http.StatusInternalServerError, invalidCode, "暂时无法读取已保存的记录。")
		return
	}
	httpresponse.WriteJSON(w, status, recording.IdentifiedRecord{ID: created})
}

func invokeProjectAction(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, action, object, id string, input any, invalidCode string) (runtimeengine.ActionResult, bool) {
	key, ok := projectActionKey(w, r, invalidCode)
	if !ok {
		return runtimeengine.ActionResult{}, false
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey: action, ObjectKey: object, RecordID: id, Input: input, IdempotencyKey: key,
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return runtimeengine.ActionResult{}, false
	}
	return result, true
}

func projectActionKey(w http.ResponseWriter, r *http.Request, invalidCode string) (string, bool) {
	key := r.Header.Get("Idempotency-Key")
	if !idempotencyKey.MatchString(key) {
		writeAudioError(w, r, http.StatusBadRequest, invalidCode, "请求编号无效。")
		return "", false
	}
	return scopedActionKey(w, r, key)
}

func scopedActionKey(w http.ResponseWriter, r *http.Request, key string) (string, bool) {
	requestIdentity, ok := identity.RequestIdentityFromContext(r.Context())
	if !ok || requestIdentity.Principal.TenantID == "" || requestIdentity.Principal.UserID == "" {
		writeAudioError(w, r, http.StatusUnauthorized, recording.CodeSession, "请重新登录。")
		return "", false
	}
	// Runtime reserves receipts before the Handler checks the target's scope.
	// Bind replay to the requesting account so one account's denial cannot block another.
	scope := requestIdentity.Principal.TenantID + "\x00" + requestIdentity.Principal.UserID + "\x00" + key
	return fmt.Sprintf("recorder-%x", sha256.Sum256([]byte(scope))), true
}

func decodeDirectoryInput(w http.ResponseWriter, r *http.Request, input any) bool {
	return decodeCommand(w, r, input, recording.CodeInvalidOccasion)
}

func decodeCommand(w http.ResponseWriter, r *http.Request, input any, invalidCode string) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		writeAudioError(w, r, http.StatusBadRequest, invalidCode, "提交的内容格式无效。")
		return false
	}
	return true
}

func projectName(r *http.Request, item runtimeengine.Record, contact bool) namedRow {
	row := namedRow{ID: item.ID, Name: recordText(item, recording.FieldName), Notes: recordText(item, recording.FieldNotes)}
	if contact {
		row.Status = recordText(item, recording.FieldStatus)
		if row.Status == string(recording.Deleting) {
			row.Notes = ""
		}
		requestIdentity, known := identity.RequestIdentityFromContext(r.Context())
		row.CanArchive = row.Status == recording.ContactActive && known && requestIdentity.Principal.HasPermission(recording.ArchiveContact)
		row.CanDelete = known && requestIdentity.Principal.HasPermission(recording.DeleteContact)
	}
	return row
}

func projectOccasion(item runtimeengine.Record) occasionRow {
	return occasionRow{ID: item.ID, Title: recordText(item, recording.FieldTitle), SceneID: recordText(item, recording.FieldScene),
		StartsAt: recordTime(item.Fields[recording.FieldStartsAt]), EndsAt: recordTime(item.Fields[recording.FieldEndsAt]),
		Location: recordText(item, recording.FieldLocation), Notes: recordText(item, recording.FieldNotes)}
}

func recordText(item runtimeengine.Record, field string) string {
	value, _ := item.Fields[field].(string)
	return value
}

func recordTime(value any) int64 {
	if text, ok := value.(string); ok {
		if instant, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return instant.UnixMilli()
		}
		millis, _ := strconv.ParseInt(text, 10, 64)
		return millis
	}
	return integer(value)
}
