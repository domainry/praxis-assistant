package recording

import (
	"net/http"
	"strconv"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type voiceprintRow struct {
	ID               string `json:"id"`
	ContactID        string `json:"contact_id"`
	ContactName      string `json:"contact_name"`
	RecordingID      string `json:"recording_id"`
	RecordingSource  string `json:"recording_source,omitempty"`
	Title            string `json:"title"`
	SceneName        string `json:"scene_name,omitempty"`
	OccasionTitle    string `json:"occasion_title,omitempty"`
	OccasionStartsAt int64  `json:"occasion_starts_at,omitempty"`
	OccasionLocation string `json:"occasion_location,omitempty"`
	RecordedAt       int64  `json:"recorded_at,omitempty"`
	StartMS          int64  `json:"start_ms"`
	EndMS            int64  `json:"end_ms,omitempty"`
	SegmentID        string `json:"segment_id,omitempty"`
	Status           string `json:"status"`
	FailureCode      string `json:"failure_code,omitempty"`
	FailureMessage   string `json:"failure_message,omitempty"`
	ModelRevision    string `json:"model_revision,omitempty"`
}

type contactVoiceprintPage struct {
	directoryPage[voiceprintRow]
	AuthorizedAt int64                            `json:"authorized_at,omitempty"`
	Epoch        int64                            `json:"consent_epoch"`
	CanRevoke    bool                             `json:"can_revoke"`
	CanPurge     bool                             `json:"can_purge"`
	Purge        *recording.PurgeVoiceprintResult `json:"purge,omitempty"`
}

func mountVoiceprints(mux *http.ServeMux, engine runtimeengine.Engine) {
	mux.Handle("GET /api/voiceprints", middleware.RequirePermission(recording.ContactRead, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, args, ok := voiceprintFilters(w, r, "")
		if !ok {
			return
		}
		result, ok := listVoiceprintRows(w, r, engine, page, args)
		if ok {
			w.Header().Set("Cache-Control", "private, no-store")
			httpresponse.WriteJSON(w, http.StatusOK, result)
		}
	})))
	mux.Handle("GET /api/voiceprints/{id}", middleware.RequirePermission(recording.ContactRead, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source, ok := readRegisteredVoiceprint(w, r, engine); ok {
			httpresponse.WriteJSON(w, http.StatusOK, source)
		}
	})))
	mux.Handle("GET /api/contacts/{id}/voiceprints", middleware.RequirePermission(recording.ContactRead, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readVoiceprints(w, r, engine)
	})))
	mux.Handle("PUT /api/contacts/{id}/voice-consent/revoke", middleware.RequirePermission(recording.RevokeVoiceConsent, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ExpectedEpoch int64 `json:"expected_epoch"`
		}
		if decodeCommand(w, r, &body, recording.VoiceConsentInvalid) {
			input := recording.RevokeVoiceInput{ContactID: r.PathValue("id"), ExpectedEpoch: body.ExpectedEpoch}
			invokeIdentifiedAction(w, r, engine, recording.RevokeVoiceConsent, recording.ContactObject, "", input, http.StatusOK, recording.VoiceConsentInvalid)
		}
	})))
	mux.Handle("PUT /api/contacts/{id}/voiceprints/purge", middleware.RequirePermission(recording.PurgeRevokedVoiceprints, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ExpectedEpoch int64 `json:"expected_epoch"`
			Confirmed     bool  `json:"confirmed"`
			RetryOnly     bool  `json:"retry_only"`
		}
		if !decodeCommand(w, r, &body, recording.VoicePurgeConfirm) {
			return
		}
		input := recording.PurgeVoiceprintInput{ContactID: r.PathValue("id"), ExpectedEpoch: body.ExpectedEpoch, Confirmed: body.Confirmed, RetryOnly: body.RetryOnly}
		result, ok := invokeProjectAction(w, r, engine, recording.PurgeRevokedVoiceprints, recording.ContactObject, "", input, recording.VoicePurgeConfirm)
		if !ok {
			return
		}
		count, exists := result.Output[recording.FieldDeletedVectors]
		state, _ := result.Output[recording.FieldStatus].(string)
		if !exists || (state != string(recording.Queued) && state != recording.VoicePurgeSucceeded) {
			writeAudioError(w, r, http.StatusInternalServerError, recording.VoicePurgeConfirm, "暂时无法读取清除结果。")
			return
		}
		status := http.StatusOK
		if state == string(recording.Queued) {
			status = http.StatusAccepted
		}
		httpresponse.WriteJSON(w, status, recording.PurgeVoiceprintResult{Status: state, DeletedVectors: integer(count)})
	})))
	mux.Handle("GET /api/recordings/{id}/confirmed-speakers", middleware.RequirePermission(recording.Read, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enrollment := r.URL.Query().Get("enrollment")
		if !recording.ValidReference(enrollment) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "声纹来源编号无效。")
			return
		}
		readRecordingCollection(w, r, engine, recording.ObjectKey, recording.RecordingSpeakersQuery, map[string]any{
			recording.FieldRecording: r.PathValue("id"), recording.FieldEnrollment: enrollment,
		}, projectNamedReadRow)
	})))
}

func readRegisteredVoiceprint(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) (voiceprintRow, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("id")
	if !recording.ValidReference(id) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "声纹样本编号无效。")
		return voiceprintRow{}, false
	}
	result, ok := listVoiceprintRows(w, r, engine, 1, map[string]any{
		recording.FieldEnrollment: id, recording.ParamEnrollmentStatus: recording.VoiceRegistered,
	})
	if !ok {
		return voiceprintRow{}, false
	}
	if len(result.Items) == 0 {
		writeAudioError(w, r, http.StatusNotFound, recording.VoiceMatchStale, "声纹样本已失效或不可查看。")
		return voiceprintRow{}, false
	}
	return result.Items[0], true
}

func readVoiceprints(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := r.PathValue("id")
	page, args, ok := voiceprintFilters(w, r, id)
	if !ok {
		return
	}
	contact, err := engine.Get(r.Context(), recording.ContactObject, id)
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	authorizedAt := recordTime(contact.Fields[recording.FieldVoiceAuthorizedAt])
	epoch := integer(contact.Fields[recording.FieldVoiceConsentEpoch])
	principal, known := identity.RequestIdentityFromContext(r.Context())
	purge, canPurge := projectVoicePurge(contact, epoch, known && principal.Principal.HasPermission(recording.PurgeRevokedVoiceprints), time.Now())
	result := contactVoiceprintPage{
		directoryPage: directoryPage[voiceprintRow]{Items: []voiceprintRow{}, Page: page},
		AuthorizedAt:  authorizedAt, Epoch: epoch,
		CanRevoke: known && authorizedAt > 0 && principal.Principal.HasPermission(recording.RevokeVoiceConsent),
		CanPurge:  canPurge, Purge: purge,
	}
	if authorizedAt > 0 && r.URL.Query().Get("consent_only") != "true" {
		list, ok := listVoiceprintRows(w, r, engine, page, args)
		if !ok {
			return
		}
		result.directoryPage = list
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpresponse.WriteJSON(w, http.StatusOK, result)
}

func projectVoicePurge(contact runtimeengine.Record, epoch int64, permitted bool, now time.Time) (*recording.PurgeVoiceprintResult, bool) {
	if !permitted || recordText(contact, recording.FieldStatus) == string(recording.Deleting) {
		return nil, false
	}
	requestedEpoch := integer(contact.Fields[recording.FieldVoicePurgeEpoch])
	state := recordText(contact, recording.FieldVoicePurgeStatus)
	result := &recording.PurgeVoiceprintResult{Status: state, DeletedVectors: integer(contact.Fields[recording.FieldVoicePurgeCount])}
	switch state {
	case string(recording.Queued):
		return result, epoch > 1 && recording.CanRetryVoicePurge(state, contact.UpdatedAt, now)
	case recording.VoicePurgeSucceeded:
		return result, epoch > requestedEpoch
	default:
		return nil, epoch > 1
	}
}

func voiceprintFilters(w http.ResponseWriter, r *http.Request, scopedContact string) (int, map[string]any, bool) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1_000_000 {
			writeAudioError(w, r, http.StatusBadRequest, recording.InvalidPage, "页码超出允许范围。")
			return 0, nil, false
		}
	}
	args := make(map[string]any)
	fields := []string{recording.FieldScene, recording.FieldOccasion}
	if scopedContact != "" {
		args[recording.FieldContact] = scopedContact
	} else {
		fields = append(fields, recording.FieldContact)
	}
	for _, field := range fields {
		if value := r.URL.Query().Get(field); value != "" {
			if !recording.ValidReference(value) {
				writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "联系人、场景或场合编号无效。")
				return 0, nil, false
			}
			args[field] = value
		}
	}
	return page, args, true
}

func listVoiceprintRows(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, page int, args map[string]any) (directoryPage[voiceprintRow], bool) {
	rows, err := engine.ExecuteReadQuery(r.Context(), recording.VoiceprintsQuery, runtimeengine.ReadQueryRequest{
		Parameters: args, Pagination: runtimeengine.OffsetPage(page, pageSize),
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return directoryPage[voiceprintRow]{}, false
	}
	info := rows.PageInfo.Offset
	if info == nil {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法读取声纹分页。")
		return directoryPage[voiceprintRow]{}, false
	}
	result := directoryPage[voiceprintRow]{Items: make([]voiceprintRow, 0, len(rows.Rows)), Page: info.Page, HasNext: info.HasNext}
	for _, row := range rows.Rows {
		result.Items = append(result.Items, projectVoiceprint(row))
	}
	return result, true
}

func projectVoiceprint(row map[string]any) voiceprintRow {
	field := func(key string) string { v, _ := row[key].(string); return v }
	// ReadQuery renders datetime projections as decimal text containing Unix milliseconds.
	recordedAt, _ := strconv.ParseInt(field(recording.FieldRecordedAt), 10, 64)
	occasionStarts, _ := strconv.ParseInt(field(recording.FieldOccasionStartsAt), 10, 64)
	result := voiceprintRow{
		ID: field(recording.FieldID), RecordingID: field(recording.RecordingID), Title: field(recording.FieldRecordingTitle),
		RecordingSource: field(recording.FieldRecordingSource),
		ContactID:       field(recording.FieldContact), ContactName: field(recording.FieldContactName),
		SceneName: field(recording.FieldSceneName), OccasionTitle: field(recording.FieldOccasionTitle),
		OccasionLocation: field(recording.FieldOccasionLocation),
		RecordedAt:       recordedAt, OccasionStartsAt: occasionStarts,
		StartMS: integer(row[recording.FieldStartMS]), EndMS: integer(row[recording.FieldEndMS]),
		SegmentID: field(recording.FieldSourceSegment),
		Status:    field(recording.FieldStatus), ModelRevision: field(recording.FieldSpeakerRevision),
	}
	if code := field(recording.FieldFailure); code != "" {
		failure := recording.VoiceprintFailureNotice(code)
		result.FailureCode, result.FailureMessage = failure.Code, failure.Message
	}
	return result
}
