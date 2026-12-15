package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainrec "verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type memoryCandidateDTO struct {
	ID              string  `json:"id"`
	ContactID       string  `json:"contact_id,omitempty"`
	ContactName     string  `json:"contact_name,omitempty"`
	RecordingID     string  `json:"recording_id"`
	RecordingTitle  string  `json:"recording_title,omitempty"`
	SegmentID       string  `json:"segment_id"`
	SpeakerLabel    string  `json:"speaker_label,omitempty"`
	Category        string  `json:"category"`
	Content         string  `json:"content"`
	Quote           string  `json:"quote,omitempty"`
	StartMS         int64   `json:"start_ms"`
	EndMS           int64   `json:"end_ms"`
	Confidence      float64 `json:"confidence"`
	Status          string  `json:"status"`
	ConfirmedMemory string  `json:"confirmed_memory,omitempty"`
	CreatedAt       string  `json:"created_at,omitempty"`
}

type commitmentDTO struct {
	ID             string `json:"id"`
	ContactID      string `json:"contact_id,omitempty"`
	ContactName    string `json:"contact_name,omitempty"`
	RecordingID    string `json:"recording_id,omitempty"`
	RecordingTitle string `json:"recording_title,omitempty"`
	SegmentID      string `json:"segment_id,omitempty"`
	LinkedTodoID   string `json:"linked_todo_id,omitempty"`
	Direction      string `json:"direction"`
	Title          string `json:"title"`
	Quote          string `json:"quote,omitempty"`
	SpeakerLabel   string `json:"speaker_label,omitempty"`
	StartMS        int64  `json:"start_ms,omitempty"`
	EndMS          int64  `json:"end_ms,omitempty"`
	DueAt          int64  `json:"due_at,omitempty"`
	Status         string `json:"status"`
	IsOverdue      bool   `json:"is_overdue"`
	FulfilledAt    int64  `json:"fulfilled_at,omitempty"`
	EvidenceNote   string `json:"evidence_note,omitempty"`
	CreatedAt      string `json:"created_at,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// AutoExtractRecordingMemories triggers fast, idempotent rule-based extraction of
// candidate person memories and structured commitments after speaker labeling.
func AutoExtractRecordingMemories(ctx context.Context, engine runtimeengine.Engine, recordingID string) {
	if engine == nil || strings.TrimSpace(recordingID) == "" {
		return
	}
	_, _, _ = extractAndPersistRecordingMemories(ctx, engine, nil, recordingID)
}

func candidateFingerprint(recordingID, segmentID, category, content string) string {
	sum := sha256.Sum256([]byte(recordingID + "|" + segmentID + "|" + category + "|" + strings.TrimSpace(content)))
	return hex.EncodeToString(sum[:])[:32]
}

func inferCommitmentDirection(text string) string {
	lower := strings.ToLower(text)
	if strings.Contains(text, "我来") || strings.Contains(text, "我这边") || strings.Contains(text, "我发给你") || strings.Contains(text, "我周五前") || strings.Contains(text, "我下周") || strings.Contains(lower, "i will") || strings.Contains(lower, "i'll") {
		return "i_promised"
	}
	if strings.Contains(text, "你这边") || strings.Contains(text, "你们") || strings.Contains(text, "客户") || strings.Contains(text, "对方") || strings.Contains(text, "法务") || strings.Contains(lower, "they will") || strings.Contains(lower, "you will") {
		return "they_promised"
	}
	return "mutual"
}

func extractAndPersistRecordingMemories(
	ctx context.Context,
	engine runtimeengine.Engine,
	chatFn ChatTurnFunc,
	recordingID string,
) ([]memoryCandidateDTO, []commitmentDTO, error) {
	rec, err := engine.Get(ctx, domainrec.ObjectKey, recordingID)
	if err != nil {
		return nil, nil, err
	}
	if st := asString(rec.Fields["status"]); st == "deleting" || st == "deleted" {
		return nil, nil, fmt.Errorf("recording deleted")
	}
	recTitle := asString(rec.Fields["title"])

	segPage, err := engine.List(ctx, domainrec.TranscriptSegmentObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 100),
		Filters:    map[string]any{domainrec.FieldRecording: recordingID},
		Sorts:      []runtimeengine.Sort{{Field: "start_ms", Direction: "asc"}},
	})
	if err != nil {
		return nil, nil, err
	}
	activeSegs := make([]runtimeengine.Record, 0, len(segPage.Items))
	for _, seg := range segPage.Items {
		if isSuperseded(seg.Fields) {
			continue
		}
		activeSegs = append(activeSegs, seg)
	}

	// Resolve speaker_label -> contact_id from speaker_assignment
	speakerContact := map[string]string{}
	if assignPage, aErr := engine.List(ctx, "speaker_assignment", runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 50),
		Filters:    map[string]any{domainrec.FieldRecording: recordingID},
	}); aErr == nil {
		for _, a := range assignPage.Items {
			lbl := strings.TrimSpace(asString(a.Fields["speaker_label"]))
			cid := strings.TrimSpace(asString(a.Fields["contact"]))
			if lbl != "" && cid != "" {
				speakerContact[lbl] = cid
			}
		}
	}

	extracted := extractMemoryCandidatesRuleBased(activeSegs)
	if chatFn != nil && len(activeSegs) > 0 {
		if llmCandidates := extractMemoryCandidatesLLM(ctx, chatFn, activeSegs); len(llmCandidates) > 0 {
			extracted = llmCandidates
		}
	}

	// Load existing fingerprints for deduplication
	existingCand := map[string]runtimeengine.Record{}
	if page, err := engine.List(ctx, domainrec.MemoryCandidateObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 100),
		Filters:    map[string]any{domainrec.FieldRecording: recordingID},
	}); err == nil {
		for _, item := range page.Items {
			if fp := asString(item.Fields["fingerprint"]); fp != "" {
				existingCand[fp] = item
			}
		}
	}

	existingCommit := map[string]runtimeengine.Record{}
	if page, err := engine.List(ctx, domainrec.CommitmentItemObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 100),
		Filters:    map[string]any{domainrec.FieldRecording: recordingID},
	}); err == nil {
		for _, item := range page.Items {
			if fp := asString(item.Fields["fingerprint"]); fp != "" {
				existingCommit[fp] = item
			}
		}
	}

	persistedCands := make([]memoryCandidateDTO, 0, len(extracted))
	persistedCommits := make([]commitmentDTO, 0)

	for _, c := range extracted {
		cat := c.Category
		switch cat {
		case "preference", "commitment", "decision", "key_fact":
		default:
			cat = "key_fact"
		}
		fp := candidateFingerprint(recordingID, c.SegmentID, cat, c.Content)
		cid := speakerContact[strings.TrimSpace(c.SpeakerLabel)]

		var candRec runtimeengine.Record
		if prev, ok := existingCand[fp]; ok {
			candRec = prev
		} else {
			fields := map[string]any{
				domainrec.FieldRecording: recordingID,
				"segment":                c.SegmentID,
				"speaker_label":          c.SpeakerLabel,
				"category":               cat,
				"content":                c.Content,
				"quote":                  c.Quote,
				"start_ms":               c.StartMS,
				"end_ms":                 c.EndMS,
				"confidence":             0.8,
				"status":                 "pending",
				"fingerprint":            fp,
			}
			if cid != "" {
				fields[domainrec.FieldContact] = cid
			}
			created, cErr := engine.Create(ctx, domainrec.MemoryCandidateObject, fields)
			if cErr != nil {
				continue
			}
			candRec = created
			existingCand[fp] = created
		}
		dto := recordToMemoryCandidateDTO(candRec, recTitle, "")
		persistedCands = append(persistedCands, dto)

		// Automatically materialize structured commitment ledger entries for commitment candidates
		if cat == "commitment" {
			cfp := "cm_" + fp
			var comRec runtimeengine.Record
			if prev, ok := existingCommit[cfp]; ok {
				comRec = prev
			} else {
				title := c.Content
				if len([]rune(title)) > 120 {
					title = string([]rune(title)[:118]) + "…"
				}
				cfields := map[string]any{
					domainrec.FieldRecording: recordingID,
					"segment":                c.SegmentID,
					"direction":              inferCommitmentDirection(c.Quote + " " + c.Content),
					"title":                  title,
					"quote":                  c.Quote,
					"speaker_label":          c.SpeakerLabel,
					"start_ms":               c.StartMS,
					"end_ms":                 c.EndMS,
					"status":                 "open",
					"fingerprint":            cfp,
				}
				if cid != "" {
					cfields[domainrec.FieldContact] = cid
				}
				if created, err := engine.Create(ctx, domainrec.CommitmentItemObject, cfields); err == nil {
					comRec = created
					existingCommit[cfp] = created
				}
			}
			if comRec.ID != "" {
				persistedCommits = append(persistedCommits, recordToCommitmentDTO(comRec, recTitle, "", time.Now().UTC().UnixMilli()))
			}
		}
	}

	return persistedCands, persistedCommits, nil
}

func recordToMemoryCandidateDTO(rec runtimeengine.Record, recTitle, contactName string) memoryCandidateDTO {
	conf := 0.8
	if v, ok := rec.Fields["confidence"].(float64); ok {
		conf = v
	}
	return memoryCandidateDTO{
		ID:              rec.ID,
		ContactID:       asString(rec.Fields[domainrec.FieldContact]),
		ContactName:     contactName,
		RecordingID:     asString(rec.Fields[domainrec.FieldRecording]),
		RecordingTitle:  recTitle,
		SegmentID:       asString(rec.Fields["segment"]),
		SpeakerLabel:    asString(rec.Fields["speaker_label"]),
		Category:        asString(rec.Fields["category"]),
		Content:         asString(rec.Fields["content"]),
		Quote:           asString(rec.Fields["quote"]),
		StartMS:         asInt64(rec.Fields["start_ms"]),
		EndMS:           asInt64(rec.Fields["end_ms"]),
		Confidence:      conf,
		Status:          asString(rec.Fields["status"]),
		ConfirmedMemory: asString(rec.Fields["confirmed_memory"]),
		CreatedAt:       rec.CreatedAt,
	}
}

func recordToCommitmentDTO(rec runtimeengine.Record, recTitle, contactName string, nowMs int64) commitmentDTO {
	st := asString(rec.Fields["status"])
	dueAt := asInt64(rec.Fields["due_at"])
	isOverdue := st == "open" && dueAt > 0 && dueAt < nowMs
	return commitmentDTO{
		ID:             rec.ID,
		ContactID:      asString(rec.Fields[domainrec.FieldContact]),
		ContactName:    contactName,
		RecordingID:    asString(rec.Fields[domainrec.FieldRecording]),
		RecordingTitle: recTitle,
		SegmentID:      asString(rec.Fields["segment"]),
		LinkedTodoID:   asString(rec.Fields["linked_todo"]),
		Direction:      asString(rec.Fields["direction"]),
		Title:          asString(rec.Fields["title"]),
		Quote:          asString(rec.Fields["quote"]),
		SpeakerLabel:   asString(rec.Fields["speaker_label"]),
		StartMS:        asInt64(rec.Fields["start_ms"]),
		EndMS:          asInt64(rec.Fields["end_ms"]),
		DueAt:          dueAt,
		Status:         st,
		IsOverdue:      isOverdue,
		FulfilledAt:    asInt64(rec.Fields["fulfilled_at"]),
		EvidenceNote:   asString(rec.Fields["evidence_note"]),
		CreatedAt:      rec.CreatedAt,
		UpdatedAt:      rec.UpdatedAt,
	}
}

func listMemoryCandidatesHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	filters := map[string]any{}
	if rid := strings.TrimSpace(r.URL.Query().Get("recording_id")); rid != "" {
		filters[domainrec.FieldRecording] = rid
	}
	if cid := strings.TrimSpace(r.URL.Query().Get("contact_id")); cid != "" {
		filters[domainrec.FieldContact] = cid
	}
	if st := strings.TrimSpace(r.URL.Query().Get("status")); st != "" {
		filters["status"] = st
	}
	page, err := engine.List(r.Context(), domainrec.MemoryCandidateObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 50),
		Filters:    filters,
		Sorts:      []runtimeengine.Sort{{Field: "created_at", Direction: "desc"}},
	})
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.memory.list_failed", Message: "读取候选记忆失败", Cause: err})
		return
	}
	recTitles := map[string]string{}
	contactNames := map[string]string{}
	items := make([]memoryCandidateDTO, 0, len(page.Items))
	for _, rec := range page.Items {
		rid := asString(rec.Fields[domainrec.FieldRecording])
		cid := asString(rec.Fields[domainrec.FieldContact])
		if rid != "" && recTitles[rid] == "" {
			if rItem, err := engine.Get(r.Context(), domainrec.ObjectKey, rid); err == nil {
				recTitles[rid] = asString(rItem.Fields["title"])
			}
		}
		if cid != "" && contactNames[cid] == "" {
			if cItem, err := engine.Get(r.Context(), domainrec.ContactObject, cid); err == nil {
				contactNames[cid] = asString(cItem.Fields["name"])
			}
		}
		items = append(items, recordToMemoryCandidateDTO(rec, recTitles[rid], contactNames[cid]))
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func acceptMemoryCandidateHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.memory.id_required", Message: "candidate id required"})
		return
	}
	var body struct {
		Content   string `json:"content"`
		ContactID string `json:"contact_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	cand, err := engine.Get(r.Context(), domainrec.MemoryCandidateObject, id)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusNotFound, Code: "praxis.memory.not_found", Message: "候选记忆不存在"})
		return
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		content = strings.TrimSpace(asString(cand.Fields["content"]))
	}
	recID := asString(cand.Fields[domainrec.FieldRecording])
	segID := asString(cand.Fields["segment"])

	confirmedMemoryID := ""
	// Try confirming through authoritative person_memory.create_confirmed action (requires speaker mapped to contact)
	if recID != "" && segID != "" {
		if res, actErr := engine.InvokeAction(r.Context(), runtimeengine.ActionRequest{
			ObjectKey: domainrec.PersonMemoryObject,
			ActionKey: domainrec.CreatePersonMemory,
			Input: map[string]any{
				"recording_id": recID,
				"segment_id":   segID,
				"content":      content,
				"confirmed":    true,
			},
		}); actErr == nil && res.Output != nil {
			confirmedMemoryID = asString(res.Output["id"])
		}
	}

	updateFields := map[string]any{
		"status":  "accepted",
		"content": content,
	}
	if confirmedMemoryID != "" {
		updateFields["confirmed_memory"] = confirmedMemoryID
	}
	if strings.TrimSpace(body.ContactID) != "" {
		updateFields[domainrec.FieldContact] = strings.TrimSpace(body.ContactID)
	}
	updated, err := engine.Update(r.Context(), domainrec.MemoryCandidateObject, id, updateFields)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.memory.accept_failed", Message: "采纳候选记忆失败", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"candidate":        recordToMemoryCandidateDTO(updated, "", ""),
		"confirmed_memory": confirmedMemoryID,
	})
}

func dismissMemoryCandidateHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.memory.id_required", Message: "candidate id required"})
		return
	}
	updated, err := engine.Update(r.Context(), domainrec.MemoryCandidateObject, id, map[string]any{"status": "dismissed"})
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.memory.dismiss_failed", Message: "忽略候选记忆失败", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"candidate": recordToMemoryCandidateDTO(updated, "", "")})
}

func listCommitmentsHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	filters := map[string]any{}
	if cid := strings.TrimSpace(r.URL.Query().Get("contact_id")); cid != "" {
		filters[domainrec.FieldContact] = cid
	}
	if rid := strings.TrimSpace(r.URL.Query().Get("recording_id")); rid != "" {
		filters[domainrec.FieldRecording] = rid
	}
	if st := strings.TrimSpace(r.URL.Query().Get("status")); st != "" && st != "overdue" {
		filters["status"] = st
	}
	page, err := engine.List(r.Context(), domainrec.CommitmentItemObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 100),
		Filters:    filters,
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	})
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.commitments.list_failed", Message: "读取承诺台账失败", Cause: err})
		return
	}
	nowMs := time.Now().UTC().UnixMilli()
	recTitles := map[string]string{}
	contactNames := map[string]string{}
	onlyOverdue := strings.TrimSpace(r.URL.Query().Get("status")) == "overdue"
	items := make([]commitmentDTO, 0, len(page.Items))
	openCount, overdueCount, fulfilledCount := 0, 0, 0
	for _, rec := range page.Items {
		rid := asString(rec.Fields[domainrec.FieldRecording])
		cid := asString(rec.Fields[domainrec.FieldContact])
		if rid != "" && recTitles[rid] == "" {
			if rItem, err := engine.Get(r.Context(), domainrec.ObjectKey, rid); err == nil {
				recTitles[rid] = asString(rItem.Fields["title"])
			}
		}
		if cid != "" && contactNames[cid] == "" {
			if cItem, err := engine.Get(r.Context(), domainrec.ContactObject, cid); err == nil {
				contactNames[cid] = asString(cItem.Fields["name"])
			}
		}
		dto := recordToCommitmentDTO(rec, recTitles[rid], contactNames[cid], nowMs)
		switch dto.Status {
		case "open":
			openCount++
			if dto.IsOverdue {
				overdueCount++
			}
		case "fulfilled":
			fulfilledCount++
		}
		if onlyOverdue && !dto.IsOverdue {
			continue
		}
		items = append(items, dto)
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"items":           items,
		"total":           len(items),
		"open_count":      openCount,
		"overdue_count":   overdueCount,
		"fulfilled_count": fulfilledCount,
	})
}

func createCommitmentHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	var body struct {
		ContactID    string `json:"contact_id"`
		RecordingID  string `json:"recording_id"`
		SegmentID    string `json:"segment_id"`
		Direction    string `json:"direction"`
		Title        string `json:"title"`
		Quote        string `json:"quote"`
		SpeakerLabel string `json:"speaker_label"`
		StartMS      int64  `json:"start_ms"`
		EndMS        int64  `json:"end_ms"`
		DueAt        int64  `json:"due_at"`
		EvidenceNote string `json:"evidence_note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.commitments.invalid", Message: "invalid request body"})
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.commitments.title_required", Message: "承诺内容不能为空"})
		return
	}
	dir := strings.TrimSpace(body.Direction)
	if dir != "i_promised" && dir != "they_promised" && dir != "mutual" {
		dir = "i_promised"
	}
	fields := map[string]any{
		"direction":     dir,
		"title":         title,
		"quote":         strings.TrimSpace(body.Quote),
		"speaker_label": strings.TrimSpace(body.SpeakerLabel),
		"status":        "open",
		"evidence_note": strings.TrimSpace(body.EvidenceNote),
	}
	if cid := strings.TrimSpace(body.ContactID); cid != "" {
		fields[domainrec.FieldContact] = cid
	}
	if rid := strings.TrimSpace(body.RecordingID); rid != "" {
		fields[domainrec.FieldRecording] = rid
	}
	if sid := strings.TrimSpace(body.SegmentID); sid != "" {
		fields["segment"] = sid
	}
	if body.StartMS > 0 {
		fields["start_ms"] = body.StartMS
	}
	if body.EndMS > 0 {
		fields["end_ms"] = body.EndMS
	}
	if body.DueAt > 0 {
		fields["due_at"] = body.DueAt
	}
	created, err := engine.Create(r.Context(), domainrec.CommitmentItemObject, fields)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.commitments.create_failed", Message: "创建承诺失败", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusCreated, recordToCommitmentDTO(created, "", "", time.Now().UTC().UnixMilli()))
}

func updateCommitmentHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.commitments.id_required", Message: "commitment id required"})
		return
	}
	var body struct {
		Status       *string `json:"status"`
		DueAt        *int64  `json:"due_at"`
		EvidenceNote *string `json:"evidence_note"`
		LinkedTodoID *string `json:"linked_todo_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.commitments.invalid", Message: "invalid update body"})
		return
	}
	fields := map[string]any{}
	if body.Status != nil {
		st := strings.TrimSpace(*body.Status)
		if st != "open" && st != "fulfilled" && st != "overdue" && st != "cancelled" {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.commitments.invalid_status", Message: "invalid status"})
			return
		}
		fields["status"] = st
		if st == "fulfilled" {
			fields["fulfilled_at"] = time.Now().UTC().UnixMilli()
		}
	}
	if body.DueAt != nil {
		fields["due_at"] = *body.DueAt
	}
	if body.EvidenceNote != nil {
		fields["evidence_note"] = strings.TrimSpace(*body.EvidenceNote)
	}
	if body.LinkedTodoID != nil {
		fields["linked_todo"] = strings.TrimSpace(*body.LinkedTodoID)
	}
	updated, err := engine.Update(r.Context(), domainrec.CommitmentItemObject, id, fields)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.commitments.update_failed", Message: "更新承诺失败", Cause: err})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, recordToCommitmentDTO(updated, "", "", time.Now().UTC().UnixMilli()))
}

func convertCommitmentToTodoHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.commitments.id_required", Message: "commitment id required"})
		return
	}
	com, err := engine.Get(r.Context(), domainrec.CommitmentItemObject, id)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusNotFound, Code: "praxis.commitments.not_found", Message: "承诺记录不存在"})
		return
	}
	if existingTodo := asString(com.Fields["linked_todo"]); existingTodo != "" {
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"todo_id": existingTodo, "already_linked": true})
		return
	}
	todoFields := map[string]any{
		domaintodo.FieldTitle:     asString(com.Fields["title"]),
		domaintodo.FieldObjective: asString(com.Fields["quote"]),
		domaintodo.FieldStatus:    domaintodo.StatusPlanned,
		domaintodo.FieldPriority:  "high",
	}
	if rid := asString(com.Fields[domainrec.FieldRecording]); rid != "" {
		todoFields[domaintodo.FieldSourceRecording] = rid
	}
	if dueAt := asInt64(com.Fields["due_at"]); dueAt > 0 {
		todoFields[domaintodo.FieldDueAt] = dueAt
	}
	createdTodo, err := engine.Create(r.Context(), domaintodo.ObjectTodo, todoFields)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.commitments.todo_failed", Message: "转为推进待办失败", Cause: err})
		return
	}
	_, _ = engine.Update(r.Context(), domainrec.CommitmentItemObject, id, map[string]any{"linked_todo": createdTodo.ID})
	httpresponse.WriteJSON(w, http.StatusCreated, map[string]any{
		"todo_id":       createdTodo.ID,
		"commitment_id": id,
	})
}

type briefRecordingRef struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	DurationMS int64  `json:"duration_ms"`
	CreatedAt  string `json:"created_at"`
}

type briefMemoryRef struct {
	ID             string `json:"id"`
	Content        string `json:"content"`
	Status         string `json:"status"`
	RecordingID    string `json:"recording_id,omitempty"`
	RecordingTitle string `json:"recording_title,omitempty"`
	SegmentID      string `json:"segment_id,omitempty"`
	StartMS        int64  `json:"start_ms,omitempty"`
	EndMS          int64  `json:"end_ms,omitempty"`
}

type briefTodoRef struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	Priority      string `json:"priority"`
	BlockerReason string `json:"blocker_reason,omitempty"`
	DueAt         int64  `json:"due_at,omitempty"`
}

func getPersonBriefHTTP(w http.ResponseWriter, r *http.Request, engine runtimeengine.Engine) {
	contactID := strings.TrimSpace(r.PathValue("id"))
	if contactID == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.brief.contact_required", Message: "contact id required"})
		return
	}
	contact, err := engine.Get(r.Context(), domainrec.ContactObject, contactID)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusNotFound, Code: "praxis.brief.contact_not_found", Message: "联系人不存在"})
		return
	}
	contactName := asString(contact.Fields["name"])
	contactNotes := asString(contact.Fields["notes"])
	nowMs := time.Now().UTC().UnixMilli()

	// 1. Recent recordings featuring this contact (via speaker_assignment)
	recentRecordings := make([]briefRecordingRef, 0)
	recTitles := map[string]string{}
	recSeen := map[string]bool{}
	if spPage, err := engine.List(r.Context(), "speaker_assignment", runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 20),
		Filters:    map[string]any{domainrec.FieldContact: contactID},
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	}); err == nil {
		for _, sp := range spPage.Items {
			rid := asString(sp.Fields[domainrec.FieldRecording])
			if rid == "" || recSeen[rid] {
				continue
			}
			recSeen[rid] = true
			if rItem, rErr := engine.Get(r.Context(), domainrec.ObjectKey, rid); rErr == nil {
				st := asString(rItem.Fields["status"])
				if st == "deleting" || st == "deleted" {
					continue
				}
				title := asString(rItem.Fields["title"])
				recTitles[rid] = title
				recentRecordings = append(recentRecordings, briefRecordingRef{
					ID:         rid,
					Title:      title,
					DurationMS: asInt64(rItem.Fields["duration_ms"]),
					CreatedAt:  rItem.CreatedAt,
				})
			}
		}
	}

	resolveRecTitle := func(rid string) string {
		if rid == "" {
			return ""
		}
		if t, ok := recTitles[rid]; ok {
			return t
		}
		if rItem, err := engine.Get(r.Context(), domainrec.ObjectKey, rid); err == nil {
			t := asString(rItem.Fields["title"])
			recTitles[rid] = t
			return t
		}
		return ""
	}

	// 2. Confirmed person memories + evidence timestamps
	confirmedMemories := make([]briefMemoryRef, 0)
	preferences := make([]string, 0)
	if memPage, err := engine.List(r.Context(), domainrec.PersonMemoryObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 30),
		Filters:    map[string]any{domainrec.FieldContact: contactID},
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	}); err == nil {
		for _, m := range memPage.Items {
			st := asString(m.Fields["status"])
			if st == "removed" {
				continue
			}
			content := asString(m.Fields["content"])
			ref := briefMemoryRef{ID: m.ID, Content: content, Status: st}
			if evPage, evErr := engine.List(r.Context(), domainrec.MemoryEvidenceObject, runtimeengine.Query{
				Pagination: runtimeengine.OffsetPage(1, 1),
				Filters:    map[string]any{"memory": m.ID},
			}); evErr == nil && len(evPage.Items) > 0 {
				ev := evPage.Items[0]
				ref.RecordingID = asString(ev.Fields[domainrec.FieldRecording])
				ref.RecordingTitle = resolveRecTitle(ref.RecordingID)
				ref.SegmentID = asString(ev.Fields["segment"])
				ref.StartMS = asInt64(ev.Fields["start_ms"])
				ref.EndMS = asInt64(ev.Fields["end_ms"])
			}
			confirmedMemories = append(confirmedMemories, ref)
			if strings.Contains(content, "偏好") || strings.Contains(content, "习惯") || strings.Contains(content, "喜欢") || strings.Contains(content, "先看结论") {
				preferences = append(preferences, content)
			}
		}
	}

	// 3. Pending candidate memories for this contact
	pendingCandidates := make([]memoryCandidateDTO, 0)
	if cPage, err := engine.List(r.Context(), domainrec.MemoryCandidateObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 20),
		Filters:    map[string]any{domainrec.FieldContact: contactID, "status": "pending"},
		Sorts:      []runtimeengine.Sort{{Field: "created_at", Direction: "desc"}},
	}); err == nil {
		for _, item := range cPage.Items {
			rid := asString(item.Fields[domainrec.FieldRecording])
			pendingCandidates = append(pendingCandidates, recordToMemoryCandidateDTO(item, resolveRecTitle(rid), contactName))
		}
	}

	// 4. Structured commitments for this contact
	openCommitments := make([]commitmentDTO, 0)
	fulfilledCount := 0
	if comPage, err := engine.List(r.Context(), domainrec.CommitmentItemObject, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 50),
		Filters:    map[string]any{domainrec.FieldContact: contactID},
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	}); err == nil {
		for _, item := range comPage.Items {
			rid := asString(item.Fields[domainrec.FieldRecording])
			dto := recordToCommitmentDTO(item, resolveRecTitle(rid), contactName, nowMs)
			if dto.Status == "fulfilled" {
				fulfilledCount++
			} else if dto.Status == "open" || dto.Status == "overdue" {
				openCommitments = append(openCommitments, dto)
			}
		}
	}

	// 5. Related active todos (matching contact name or recordings)
	relatedTodos := make([]briefTodoRef, 0)
	if tPage, err := engine.List(r.Context(), domaintodo.ObjectTodo, runtimeengine.Query{
		Pagination: runtimeengine.OffsetPage(1, 50),
		Sorts:      []runtimeengine.Sort{{Field: "updated_at", Direction: "desc"}},
	}); err == nil {
		firstName := strings.Fields(contactName)
		matchToken := strings.ToLower(contactName)
		if len(firstName) > 0 && len([]rune(firstName[0])) >= 2 {
			matchToken = strings.ToLower(firstName[0])
		}
		for _, t := range tPage.Items {
			st := asString(t.Fields[domaintodo.FieldStatus])
			if st == domaintodo.StatusDone || st == domaintodo.StatusCancelled {
				continue
			}
			title := asString(t.Fields[domaintodo.FieldTitle])
			obj := asString(t.Fields[domaintodo.FieldObjective])
			srcRec := asString(t.Fields[domaintodo.FieldSourceRecording])
			matched := (srcRec != "" && recSeen[srcRec]) ||
				(matchToken != "" && (strings.Contains(strings.ToLower(title), matchToken) || strings.Contains(strings.ToLower(obj), matchToken)))
			if matched {
				relatedTodos = append(relatedTodos, briefTodoRef{
					ID:            t.ID,
					Title:         title,
					Status:        st,
					Priority:      asString(t.Fields[domaintodo.FieldPriority]),
					BlockerReason: asString(t.Fields[domaintodo.FieldBlockerReason]),
					DueAt:         asInt64(t.Fields[domaintodo.FieldDueAt]),
				})
			}
		}
	}

	if len(preferences) == 0 && contactNotes != "" {
		preferences = append(preferences, contactNotes)
	}

	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"contact": map[string]any{
			"id":     contact.ID,
			"name":   contactName,
			"notes":  contactNotes,
			"status": asString(contact.Fields["status"]),
		},
		"recent_recordings":         recentRecordings,
		"confirmed_memories":        confirmedMemories,
		"pending_candidates":        pendingCandidates,
		"open_commitments":          openCommitments,
		"fulfilled_commitment_count": fulfilledCount,
		"related_todos":             relatedTodos,
		"communication_preferences": preferences,
		"generated_at":              nowMs,
	})
}
