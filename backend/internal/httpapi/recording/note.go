package recording

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type noteRow struct {
	ID                string             `json:"id"`
	Kind              recording.NoteKind `json:"kind"`
	Text              string             `json:"text"`
	AssigneeID        string             `json:"assignee_id,omitempty"`
	AssigneeName      string             `json:"assignee_name,omitempty"`
	DueAt             int64              `json:"due_at,omitempty"`
	Status            string             `json:"status"`
	DraftOrigin       string             `json:"draft_origin,omitempty"`
	DraftModel        string             `json:"draft_model,omitempty"`
	GenerationAttempt int64              `json:"generation_attempt,omitempty"`
	Revision          int64              `json:"revision"`
	SegmentID         string             `json:"segment_id"`
	SourceSegmentIDs  []string           `json:"source_segment_ids"`
	StartMS           int64              `json:"start_ms"`
	EndMS             int64              `json:"end_ms"`
	SourceChanged     bool               `json:"source_changed"`
	CanReview         bool               `json:"can_review"`
	CanRemove         bool               `json:"can_remove"`
}

func mountNote(mux *http.ServeMux, engine runtimeengine.Engine) {
	mount := func(path, permission string, handler http.HandlerFunc) {
		mux.Handle(path, middleware.RequirePermission(permission, handler))
	}
	mount("GET /api/recordings/{id}/note-entries", recording.Read, func(w http.ResponseWriter, r *http.Request) {
		query := recording.NoteSummariesQuery
		group := r.URL.Query().Get("group")
		if group == string(recording.NoteTask) {
			query = recording.NoteActionsQuery
		} else if group != "" {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeNoteInvalid, "笔记条目分组无效。")
			return
		}
		request, _ := identity.RequestIdentityFromContext(r.Context())
		review := request.Principal.HasPermission(recording.ReviewNoteEntry)
		remove := request.Principal.HasPermission(recording.RemoveNoteEntry)
		id := r.PathValue("id")
		result, ok := readRecordingPage(w, r, engine, recording.ObjectKey, query, map[string]any{recording.FieldRecording: id})
		if !ok {
			return
		}
		citations, err := readNoteCitations(r.Context(), engine, id, result.Rows)
		if err != nil {
			writeRuntimeError(w, r, err)
			return
		}
		writeRecordingPage(w, r, result, func(row map[string]any) noteRow {
			return projectNote(row, citations, group != "", review, remove)
		})
	})
	mount("GET /api/recordings/{id}/note-assignees", recording.Read, func(w http.ResponseWriter, r *http.Request) {
		term := strings.TrimSpace(r.URL.Query().Get("q"))
		if !recording.ValidDirectorySearch(term) {
			writeAudioError(w, r, http.StatusBadRequest, recording.CodeNoteInvalid, "负责人搜索内容过长或格式无效。")
			return
		}
		parameters := map[string]any{recording.FieldRecording: r.PathValue("id")}
		if term != "" {
			parameters[recording.ParamDirectoryKeyword] = term
		}
		readRecordingCollection(w, r, engine, recording.ObjectKey, recording.NoteAssigneesQuery, parameters, projectNamedReadRow)
	})
	mount("POST /api/recordings/{id}/note-entries", recording.DraftNoteEntry, func(w http.ResponseWriter, r *http.Request) {
		var input recording.NoteDraftInput
		if decodeCommand(w, r, &input, recording.CodeNoteInvalid) {
			request := recording.NoteDraftRequest{RecordingID: r.PathValue("id"), Draft: input}
			invokeIdentifiedAction(w, r, engine, recording.DraftNoteEntry, recording.ObjectKey, "", request, http.StatusCreated, recording.CodeNoteInvalid)
		}
	})
	mount("PUT /api/recordings/{id}/note-entries/{entry}", recording.ReviewNoteEntry, func(w http.ResponseWriter, r *http.Request) {
		var input recording.NoteReviewInput
		if decodeCommand(w, r, &input, recording.CodeNoteInvalid) {
			input.EntryID = r.PathValue("entry")
			request := recording.NoteReviewRequest{RecordingID: r.PathValue("id"), Review: input}
			invokeIdentifiedAction(w, r, engine, recording.ReviewNoteEntry, recording.ObjectKey, "", request, http.StatusOK, recording.CodeNoteInvalid)
		}
	})
	mount("DELETE /api/recordings/{id}/note-entries/{entry}", recording.RemoveNoteEntry, func(w http.ResponseWriter, r *http.Request) {
		var input recording.NoteRemoveInput
		if decodeCommand(w, r, &input, recording.CodeNoteInvalid) {
			input.EntryID = r.PathValue("entry")
			request := recording.NoteRemoveRequest{RecordingID: r.PathValue("id"), Removal: input}
			invokeIdentifiedAction(w, r, engine, recording.RemoveNoteEntry, recording.ObjectKey, "", request, http.StatusOK, recording.CodeNoteInvalid)
		}
	})
}

func readNoteCitations(ctx context.Context, engine runtimeengine.Engine, recordingID string, rows []map[string]any) (map[string]recording.NoteEvidence, error) {
	ids := make([]string, 0)
	seen := make(map[string]bool)
	for _, row := range rows {
		raw, _ := row[recording.FieldSourceFragments].(string)
		parts, _ := recording.ParseNoteSourceFragments(raw)
		for _, part := range parts {
			if !seen[part.SegmentID] {
				ids = append(ids, part.SegmentID)
				seen[part.SegmentID] = true
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	result, err := engine.ExecuteReadQuery(ctx, recording.NoteCitationQuery, runtimeengine.ReadQueryRequest{
		Pagination: runtimeengine.OffsetPage(1, len(ids)),
		Parameters: map[string]any{recording.FieldRecording: recordingID, "segments": ids},
	})
	if err != nil {
		return nil, err
	}
	evidence := make(map[string]recording.NoteEvidence, len(result.Rows))
	for _, row := range result.Rows {
		id, _ := row[recording.FieldID].(string)
		text, _ := row[recording.FieldEvidenceText].(string)
		speaker, _ := row[recording.FieldCurrentSpeaker].(string)
		contact, _ := row[recording.FieldCurrentContact].(string)
		evidence[id] = recording.NoteEvidence{
			SegmentID: id, TextSHA: recording.TranscriptTextSHA(text), Speaker: speaker, ContactID: contact,
			StartMS: integer(row[recording.FieldStartMS]), EndMS: integer(row[recording.FieldEndMS]),
		}
	}
	return evidence, nil
}

func projectNote(row map[string]any, citations map[string]recording.NoteEvidence, task, canReview, canRemove bool) noteRow {
	field := func(key string) string { value, _ := row[key].(string); return value }
	kind := recording.NoteKind(field(recording.FieldNoteKind))
	if task {
		kind = recording.NoteTask
	}
	dueAt, _ := strconv.ParseInt(field(recording.FieldDueAt), 10, 64)
	text := field(recording.FieldEvidenceText)
	valid := text != "" && recording.TranscriptTextSHA(text) == field(recording.FieldSourceTextSHA) &&
		field(recording.FieldCurrentSpeaker) == field(recording.FieldSourceSpeaker) &&
		field(recording.FieldCurrentContact) == field(recording.FieldSourceContact)
	parts, err := recording.ParseNoteSourceFragments(field(recording.FieldSourceFragments))
	valid = valid && err == nil
	source := recording.NoteEvidence{Speaker: field(recording.FieldSourceSpeaker), ContactID: field(recording.FieldSourceContact)}
	segmentID := field(recording.FieldSegment)
	segmentIDs := make([]string, 0, 1+len(parts))
	segmentIDs = append(segmentIDs, segmentID)
	for _, part := range parts {
		valid = valid && part.Matches(source, citations[part.SegmentID])
		segmentIDs = append(segmentIDs, part.SegmentID)
	}
	return noteRow{
		ID: field(recording.FieldID), Kind: kind, Text: field(recording.FieldText), Status: field(recording.FieldStatus),
		DraftOrigin: field(recording.FieldDraftOrigin), DraftModel: field(recording.FieldDraftModel),
		GenerationAttempt: integer(row[recording.FieldDraftGenerationAttempt]),
		AssigneeID:        field(recording.FieldAssignee), AssigneeName: field(recording.FieldAssigneeName), DueAt: dueAt,
		Revision: integer(row[recording.FieldRevision]), SegmentID: segmentID, SourceSegmentIDs: segmentIDs,
		StartMS: integer(row[recording.FieldStartMS]), EndMS: integer(row[recording.FieldEndMS]),
		SourceChanged: !valid, CanReview: canReview && valid, CanRemove: canRemove,
	}
}
