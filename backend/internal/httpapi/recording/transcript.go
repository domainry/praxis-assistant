package recording

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const (
	transcriptPageSize       = 100
	transcriptSearchPageSize = 20
)

type transcriptSegment struct {
	Preview            []recording.PreviewChange `json:"preview,omitempty"`
	ID                 string                    `json:"id"`
	StartMS            int64                     `json:"start_ms"`
	EndMS              int64                     `json:"end_ms"`
	Text               string                    `json:"text"`
	ModelText          *string                   `json:"model_text,omitempty"`
	TextSHA            string                    `json:"text_sha256,omitempty"`
	Speaker            string                    `json:"speaker_local_id,omitempty"`
	ModelSpeaker       string                    `json:"model_speaker_local_id,omitempty"`
	SpeakerChanged     bool                      `json:"speaker_changed,omitempty"`
	SpeakerSHA         string                    `json:"speaker_sha256,omitempty"`
	LayoutSHA          string                    `json:"layout_sha256,omitempty"`
	Derived            bool                      `json:"derived,omitempty"`
	ContactID          string                    `json:"contact_id,omitempty"`
	ContactName        string                    `json:"contact_name,omitempty"`
	ContactStatus      string                    `json:"contact_status,omitempty"`
	AssignmentRevision int64                     `json:"assignment_revision"`
	VoiceMatch         *voiceMatchView           `json:"voice_match,omitempty"`
	VoiceEnrollment    *voiceEnrollmentView      `json:"voice_enrollment,omitempty"`
}

type voiceEnrollmentView struct {
	Status         string                 `json:"status"`
	FailureMessage string                 `json:"failure_message,omitempty"`
	Source         *voiceEnrollmentSource `json:"source,omitempty"`
}

type voiceEnrollmentSource struct {
	SegmentID        string `json:"segment_id"`
	EnrollmentID     string `json:"enrollment_id,omitempty"`
	StartMS          int64  `json:"start_ms"`
	EndMS            int64  `json:"end_ms,omitempty"`
	SceneName        string `json:"scene_name,omitempty"`
	OccasionTitle    string `json:"occasion_title,omitempty"`
	OccasionStartsAt int64  `json:"occasion_starts_at,omitempty"`
	OccasionLocation string `json:"occasion_location,omitempty"`
}

func projectVoiceEnrollment(row map[string]any) *voiceEnrollmentView {
	field := func(key string) string { value, _ := row[key].(string); return value }
	status := field(recording.FieldVoiceEnrollmentStatus)
	if status == "" {
		return nil
	}
	view := &voiceEnrollmentView{Status: status}
	if code := field(recording.FieldVoiceEnrollmentFailure); code != "" {
		view.FailureMessage = recording.VoiceprintFailureNotice(code).Message
	}
	if source := field(recording.FieldVoiceSourceSegment); source != "" && row[recording.FieldVoiceSourceStartMS] != nil {
		occasionStarts, _ := strconv.ParseInt(field(recording.FieldOccasionStartsAt), 10, 64)
		view.Source = &voiceEnrollmentSource{
			SegmentID: source, EnrollmentID: field(recording.FieldEnrollment),
			StartMS: integer(row[recording.FieldVoiceSourceStartMS]), EndMS: integer(row[recording.FieldVoiceSourceEndMS]),
			SceneName: field(recording.FieldSceneName), OccasionTitle: field(recording.FieldOccasionTitle),
			OccasionStartsAt: occasionStarts, OccasionLocation: field(recording.FieldOccasionLocation),
		}
	}
	return view
}

type transcriptPage struct {
	RecordingTitle     string              `json:"recording_title,omitempty"`
	PreviewUnavailable bool                `json:"preview_unavailable,omitempty"`
	Status             recording.Status    `json:"status"`
	FailureCode        string              `json:"failure_code,omitempty"`
	FailureMessage     string              `json:"failure_message,omitempty"`
	CanRetry           bool                `json:"can_retry"`
	CanLabel           bool                `json:"can_label"`
	CanEditText        bool                `json:"can_edit_text"`
	CanReassign        bool                `json:"can_reassign_speaker"`
	CanEditLayout      bool                `json:"can_edit_layout"`
	CanSaveMemory      bool                `json:"can_save_memory"`
	CanDraftNote       bool                `json:"can_draft_note"`
	Attempt            int64               `json:"attempt"`
	Items              []transcriptSegment `json:"items"`
	Page               int                 `json:"page"`
	HasNext            bool                `json:"has_next"`
	ResolvedSegment    string              `json:"resolved_segment_id,omitempty"`
}

func transcriptSourcePage(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, id, segment string, at int64) (int, string, bool) {
	params := map[string]any{recording.FieldRecording: id, recording.FieldStartMS: at}
	if segment != "" {
		params[recording.FieldSegment] = segment
	}
	query := runtimeengine.ReadQueryRequest{Parameters: params, Pagination: runtimeengine.OffsetPage(1, 1)}
	source, err := engine.ExecuteReadQuery(r.Context(), recording.TranscriptSourceQuery, query)
	if err != nil {
		writeRuntimeError(w, r, err)
		return 0, "", false
	}
	if len(source.Rows) == 0 {
		return 1, "", true
	}
	resolved, _ := source.Rows[0][recording.FieldID].(string)
	if resolved == "" {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法定位来源发言。")
		return 0, "", false
	}
	if segment != "" && resolved != segment {
		successor, err := currentTranscriptSuccessor(r.Context(), engine, id, segment, at)
		if err != nil {
			writeRuntimeError(w, r, err)
			return 0, "", false
		}
		if successor != "" {
			resolved = successor
		}
	}

	params[recording.FieldSegment] = resolved
	position, err := engine.ExecuteReadQuery(r.Context(), recording.TranscriptPositionQuery, query)
	if err != nil {
		writeRuntimeError(w, r, err)
		return 0, "", false
	}
	if len(position.Rows) != 1 {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法定位来源转录。")
		return 0, "", false
	}
	count := integer(position.Rows[0][recording.FieldVisibleSegmentCount])
	return int(max(count-1, 0))/transcriptPageSize + 1, resolved, true
}

func currentTranscriptSuccessor(ctx context.Context, engine runtimeengine.Engine, recordingID, originalID string, at int64) (string, error) {
	// A split partitions its source interval, and a merge has a single
	// successor. At a fixed playback time each former segment has one path.
	visited := map[string]bool{originalID: true}
	params := map[string]any{recording.FieldRecording: recordingID, recording.FieldStartMS: at, recording.FieldSegment: originalID}
	for {
		page, err := engine.ExecuteReadQuery(ctx, recording.TranscriptSuccessorQuery, runtimeengine.ReadQueryRequest{
			Parameters: params, Pagination: runtimeengine.OffsetPage(1, 1),
		})
		if err != nil || len(page.Rows) == 0 {
			return "", err
		}
		row := page.Rows[0]
		id, _ := row[recording.FieldID].(string)
		if id == "" || visited[id] {
			return "", nil
		}
		if row[recording.FieldSuperseded] == false {
			return id, nil
		}
		visited[id] = true
		params[recording.FieldSegment] = id
	}
}

func readTranscript(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine, worker string, history PreviewHistoryBoundary) {
	query := r.URL.Query()
	keyword := strings.TrimSpace(query.Get("q"))
	if !recording.ValidDirectorySearch(keyword) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "转录搜索内容过长或格式无效。")
		return
	}
	size := transcriptPageSize
	if keyword != "" {
		size = transcriptSearchPageSize
	}
	anchored := query.Has("at_ms")
	segment := query.Get("segment_id")
	var at int64
	if anchored {
		var err error
		at, err = strconv.ParseInt(query.Get("at_ms"), 10, 64)
		if err != nil || at < 0 || at > recording.MaxCaptureDurationMS || query.Has("page") || keyword != "" ||
			(segment != "" && !recording.ValidReference(segment)) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "转录定位信息无效。")
			return
		}
	} else if query.Has("segment_id") {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "转录定位信息无效。")
		return
	}
	page := 1
	if raw := query.Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > recording.MaxTranscriptSegments/size {
			writeAudioError(w, r, http.StatusBadRequest, recording.InvalidPage, "转录页码超出允许范围。")
			return
		}
	}
	item, err := engine.Get(r.Context(), recording.ObjectKey, r.PathValue("id"))
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	value, _ := item.Fields[recording.FieldStatus].(string)
	status, ok := recording.ParseStatus(value)
	if !ok {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "录音的分析状态无效。")
		return
	}
	priorWorker, _ := item.Fields[recording.FieldAnalysisWorker].(string)
	timestamp, _ := item.Fields[recording.FieldAnalysisUpdatedAt].(string)
	updated, _ := time.Parse(time.RFC3339Nano, timestamp)
	state := recording.AnalysisState{Status: status, Attempt: integer(item.Fields[recording.FieldAttempts]), Worker: priorWorker, UpdatedAt: updated}
	principal, known := identity.RequestIdentityFromContext(r.Context())
	canRetry := known && principal.Principal.HasPermission(recording.RetryAnalysis) && state.CanRetry(worker, time.Now())
	canEditTimeline := known && keyword == "" && status == recording.Succeeded
	canLabel := canEditTimeline && principal.Principal.HasPermission(recording.LabelSpeaker)
	canReadVoiceSources := keyword == "" && known && principal.Principal.HasPermission(recording.ContactRead)
	canEditText := canEditTimeline && principal.Principal.HasPermission(recording.EditTranscriptText)
	canReassign := canEditTimeline && principal.Principal.HasPermission(recording.ReassignSegmentSpeaker)
	canEditLayout := canEditTimeline && principal.Principal.HasPermission(recording.EditTranscriptLayout)
	canSaveMemory := canEditTimeline && principal.Principal.HasPermission(recording.CreatePersonMemory)
	canDraftNote := canEditTimeline && principal.Principal.HasPermission(recording.DraftNoteEntry)
	title, _ := item.Fields[recording.FieldTitle].(string)
	result := transcriptPage{RecordingTitle: title, Status: status, CanRetry: canRetry, CanLabel: canLabel, CanEditText: canEditText, CanReassign: canReassign, CanEditLayout: canEditLayout,
		CanSaveMemory: canSaveMemory, CanDraftNote: canDraftNote, Attempt: state.Attempt, Items: []transcriptSegment{}, Page: page}
	if status == recording.Failed {
		code, _ := item.Fields[recording.FieldFailure].(string)
		failure := recording.PublicFailure(code)
		result.FailureCode, result.FailureMessage = failure.Code, failure.Message
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if status != recording.Succeeded {
		httpresponse.WriteJSON(w, http.StatusOK, result)
		return
	}
	if anchored {
		var ok bool
		page, result.ResolvedSegment, ok = transcriptSourcePage(w, r, engine, item.ID, segment, at)
		if !ok {
			return
		}
		result.Page = page
	}
	parameters := map[string]any{recording.FieldRecording: item.ID, recording.ParamShowVoiceEnrollment: canReadVoiceSources}
	if keyword != "" {
		parameters[recording.ParamDirectoryKeyword] = keyword
	}
	segments, err := engine.ExecuteReadQuery(r.Context(), recording.TranscriptReadQuery, runtimeengine.ReadQueryRequest{
		Parameters: parameters,
		Pagination: runtimeengine.OffsetPage(page, size),
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	if segments.PageInfo.Offset == nil {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "暂时无法读取转录分页。")
		return
	}
	result.HasNext = segments.PageInfo.Offset.HasNext
	for _, segment := range segments.Rows {
		content, _ := segment[recording.FieldText].(string)
		speaker, _ := segment[recording.FieldSpeakerLabel].(string)
		modelSpeaker, _ := segment[recording.FieldOriginalSpeakerLabel].(string)
		contactID, _ := segment[recording.FieldContact].(string)
		contactName, _ := segment[recording.FieldContactName].(string)
		contactStatus, _ := segment[recording.FieldContactStatus].(string)
		id, _ := segment[recording.FieldID].(string)
		view := transcriptSegment{
			ID: id, StartMS: integer(segment[recording.FieldStartMS]), EndMS: integer(segment[recording.FieldEndMS]),
			Text: content, Speaker: speaker, ContactID: contactID, ContactName: contactName, ContactStatus: contactStatus,
			AssignmentRevision: integer(segment[recording.FieldAssignmentRevision]),
		}
		if keyword != "" {
			result.Items = append(result.Items, view)
			continue
		}
		view.Derived, _ = segment[recording.FieldDerived].(bool)
		if original, ok := segment[recording.FieldModelText].(string); ok && original != content {
			view.ModelText = &original
		}
		if canEditText || canSaveMemory || canDraftNote {
			view.TextSHA = recording.TranscriptTextSHA(content)
		}
		if modelSpeaker != speaker {
			view.SpeakerChanged, view.ModelSpeaker = true, modelSpeaker
		}
		if canReassign {
			view.SpeakerSHA = recording.SegmentSpeakerSHA(speaker)
		}
		if canEditLayout {
			view.LayoutSHA = recording.TranscriptLayoutSHA(view.StartMS, view.EndMS, view.Text, speaker)
		}
		if canReadVoiceSources {
			view.VoiceEnrollment = projectVoiceEnrollment(segment)
		}
		result.Items = append(result.Items, view)
	}
	if keyword == "" {
		attachPreviewHistory(r, engine, history, item, &result)
	}
	if keyword != "" {
		httpresponse.WriteJSON(w, http.StatusOK, result)
		return
	}
	matches, err := readVoiceMatches(r.Context(), engine, item.ID, result.Items, canReadVoiceSources)
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	for i := range result.Items {
		if match, ok := matches[result.Items[i].Speaker]; ok && result.Items[i].ContactID == "" {
			result.Items[i].VoiceMatch = &match
		}
	}
	httpresponse.WriteJSON(w, http.StatusOK, result)
}

func editTranscriptText(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	key := r.Header.Get("Idempotency-Key")
	var input recording.TranscriptTextEdit
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	decoder.DisallowUnknownFields()
	if !idempotencyKey.MatchString(key) || decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeTranscriptTextInvalid, "转录文案提交信息无效。")
		return
	}
	key, ok := scopedActionKey(w, r, key)
	if !ok {
		return
	}
	result, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey: recording.EditTranscriptText, ObjectKey: recording.ObjectKey, IdempotencyKey: key,
		Input: recording.TranscriptTextRequest{RecordingID: r.PathValue("id"), Edit: input},
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	id, _ := result.Output[recording.FieldID].(string)
	if id == "" || id != input.SegmentID {
		writeAudioError(w, r, http.StatusInternalServerError, recording.UnavailablePage, "无法读取已保存的转录片段。")
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, recording.IdentifiedRecord{ID: id})
}

func retryTranscript(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	var body struct {
		ExpectedAttempt *int64 `json:"expected_attempt"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		body.ExpectedAttempt == nil || *body.ExpectedAttempt < 0 {
		writeAudioError(w, r, http.StatusBadRequest, recording.CodeInvalidInput, "转录执行编号无效。")
		return
	}
	id := r.PathValue("id")
	attempt := *body.ExpectedAttempt
	key, ok := scopedActionKey(w, r, "retry-"+id+"-"+strconv.FormatInt(attempt, 10))
	if !ok {
		return
	}
	_, err := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
		ActionKey: recording.RetryAnalysis, ObjectKey: recording.ObjectKey,
		IdempotencyKey: key,
		Input:          recording.RetryAnalysisRequest{RecordingID: id, ExpectedAttempt: attempt},
	})
	if err != nil {
		writeRuntimeError(w, r, err)
		return
	}
	httpresponse.WriteJSON(w, http.StatusAccepted, recording.AnalysisOutcome{Status: recording.Queued})
}
