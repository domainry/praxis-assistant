package recording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func generateNoteBatches(ctx context.Context, model *NoteModel, recordingID string, job recording.NoteGenerationJob, input recording.NoteTranscriptInput) (recording.GeneratedNoteDrafts, error) {
	var result recording.GeneratedNoteDrafts
	var modelKey string
	for {
		batch, err := model.GenerateBatch(ctx, recordingID, job, input, modelKey)
		if err != nil {
			return recording.GeneratedNoteDrafts{}, err
		}
		result.Model, modelKey = batch.Model, batch.ModelKey
		result.Entries = append(result.Entries, batch.Entries...)
		job.Batch++
		if job.Batch >= batch.Total {
			return result, nil
		}
	}
}

func TestNoteCitationPreservesNumericValuesAcrossFragments(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Evidence: recording.NoteEvidence{SegmentID: "first", Speaker: "one", StartMS: 0, EndMS: 1000}, Text: "截止时间１５ ："},
		{Evidence: recording.NoteEvidence{SegmentID: "second", Speaker: "one", StartMS: 1100, EndMS: 2000}, Text: " ３０，预算4.5万元，温度－5度。"},
	}
	for _, tc := range []struct {
		quote string
		count int
	}{
		{"截止时间15:30", 2},
		{"截止时间15:30，预算4.5万元", 2},
		{"截止时间1530", 0},
		{"截止时间15", 0},
		{"5:30，预算4.5万元", 0},
		{"截止时间15:30，预算45万元", 0},
	} {
		if count := noteQuoteFragmentCount(lines, tc.quote); count != tc.count {
			t.Errorf("quote %q matched %d fragments, want %d", tc.quote, count, tc.count)
		}
	}
	for _, incorrect := range []string{"预算45万元", "预算4", "5万元", "温度5度"} {
		if matchesNoteQuote(lines[1:], incorrect) {
			t.Errorf("quote %q changed a source number", incorrect)
		}
	}
}

func TestNoteDraftKeepsVerifiableNumericDetails(t *testing.T) {
	const quote = "请在12月13日１５：３０前提交，预算4.5万元。"
	for _, text := range []string{"提交截止时间为5:30", "今天1530前提交", "预算45万元", "预算4万元", "预算4.5元", "提交截止时间为13月12日"} {
		if got := noteDraftText(text, quote, nil); got != quote {
			t.Errorf("draft %q introduced unverified numbers and returned %q", text, got)
		}
	}
	const valid = "15:30前提交，预算4.5万元"
	if got := noteDraftText(valid, quote, nil); got != valid {
		t.Errorf("draft should preserve supported numbers, got %q", got)
	}
}

func TestNoteModelResolvesWindowLocalEvidenceAndAssignee(t *testing.T) {
	input := recording.NoteTranscriptInput{
		Participants: []recording.NoteParticipant{{ID: "private-contact-a", Name: "甲"}, {ID: "private-contact-b", Name: "乙"}},
	}
	for i := range noteChunkLines + 1 {
		input.Lines = append(input.Lines, recording.NoteSourceLine{
			Evidence: recording.NoteEvidence{SegmentID: fmt.Sprintf("private-segment-%d", i), ContactID: "private-contact-a"},
			Text:     "乙负责核对验收材料。",
		})
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		window := calls.Add(1)
		body, err := io.ReadAll(r.Body)
		var outer noteModelRequest
		if err != nil || json.Unmarshal(body, &outer) != nil || len(outer.Messages) != 2 {
			t.Error("invalid model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-token" ||
			outer.Model != "note-fixture" || outer.ResponseFormat.Type != "json_schema" || !outer.ResponseFormat.JSONSchema.Strict ||
			strings.Contains(outer.Messages[1].Content, "private-") {
			t.Error("model request did not use private numeric references")
		}
		source := 2
		if window == 2 {
			source = 1
		}
		content := fmt.Sprintf(`{"entries":[{"kind":"task","text":"核对验收材料","source":%d,"quote":"乙负责核对验收材料","assignee":2}]}`, source)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || len(result.Entries) != 2 || result.Entries[0].SegmentID != "private-segment-1" ||
		result.Entries[1].SegmentID != fmt.Sprintf("private-segment-%d", noteChunkLines) ||
		result.Entries[0].AssigneeID != "private-contact-b" {
		t.Fatalf("invalid source or assignee resolution: %+v", result)
	}
}

func TestNoteModelBatchesFitTheEncodedRequest(t *testing.T) {
	for _, test := range []struct {
		name, symbols string
		wantBatches   int
	}{
		{"literal markup", "<>&", 1},
		{"double-escaped operators", `\"`, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			var input recording.NoteTranscriptInput
			for index := range 3 {
				input.Lines = append(input.Lines, recording.NoteSourceLine{
					Text:     fmt.Sprintf("确认配置%d：", index) + strings.Repeat(test.symbols, 5399/len(test.symbols)),
					Evidence: recording.NoteEvidence{SegmentID: fmt.Sprintf("segment-%d", index)},
				})
			}
			unsent := make([]string, len(input.Lines))
			for index, line := range input.Lines {
				unsent[index] = line.Text
			}
			requests := make(chan []noteModelLine, 3)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(io.LimitReader(r.Body, maxNoteRequest+1))
				var request noteModelRequest
				var content struct {
					Transcript []noteModelLine `json:"transcript"`
				}
				if err != nil || len(body) > maxNoteRequest || json.Unmarshal(body, &request) != nil ||
					len(request.Messages) != 2 || json.Unmarshal([]byte(request.Messages[1].Content), &content) != nil || len(content.Transcript) == 0 {
					t.Error("invalid or oversized model request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				requests <- content.Transcript
				source := strings.SplitN(content.Transcript[0].Text, "：", 2)[0]
				entry := fmt.Sprintf(`{"entries":[{"kind":"discussion","text":%q,"quote":%q,"source":1,"assignee":null}]}`, source, source)
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
					"finish_reason": "stop", "message": map[string]any{"content": entry},
				}}})
			}))
			defer server.Close()
			model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
			if err != nil {
				t.Fatal(err)
			}
			result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
			if err != nil || len(result.Entries) != test.wantBatches || len(requests) != test.wantBatches {
				t.Fatalf("wanted %d model batches, got %d, error %v", test.wantBatches, len(requests), err)
			}
			for _, entry := range result.Entries {
				wantSource := input.Lines[len(input.Lines)-len(unsent)].Evidence.SegmentID
				for _, line := range <-requests {
					if len(unsent) == 0 || line.Text != unsent[0] {
						t.Fatal("request altered or reordered the source text")
					}
					unsent = unsent[1:]
				}
				if entry.SegmentID != wantSource {
					t.Fatal("response was bound to the wrong source")
				}
			}
			if len(unsent) != 0 {
				t.Fatal("request omitted source text")
			}
		})
	}
}

func TestNoteModelPlansForLargerEvidenceRetries(t *testing.T) {
	var input recording.NoteTranscriptInput
	for index := range 3 {
		input.Lines = append(input.Lines, recording.NoteSourceLine{
			Text:     strings.Repeat("值？", 800),
			Evidence: recording.NoteEvidence{SegmentID: fmt.Sprintf("segment-%d", index)},
		})
	}
	var regular, retries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxNoteRequest+1))
		var request noteModelRequest
		if err != nil || len(body) > maxNoteRequest || json.Unmarshal(body, &request) != nil {
			t.Error("invalid or oversized model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		content := `{"entries":[{"kind":"discussion","text":"核对配置","source":1,"quote":"这里没有的原句","assignee":null}]}`
		if request.ResponseFormat.JSONSchema.Name == "note_evidence" {
			var user struct {
				Sections []noteEvidenceSection `json:"sections"`
			}
			if len(request.Messages) != 2 || json.Unmarshal([]byte(request.Messages[1].Content), &user) != nil || len(user.Sections) == 0 {
				t.Error("invalid evidence request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			picks := make(map[string][]int, len(user.Sections))
			for _, section := range user.Sections {
				picks[section.Name] = []int{section.First}
			}
			result, err := json.Marshal(extractiveNoteResult{Picks: picks})
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			content = string(result)
			retries.Add(1)
		} else {
			regular.Add(1)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil || regular.Load() < 2 || regular.Load() != retries.Load() || len(result.Entries) != len(input.Lines) {
		t.Fatalf("evidence retry did not fit: normal=%d retries=%d entries=%d error=%v", regular.Load(), retries.Load(), len(result.Entries), err)
	}
	for index, entry := range result.Entries {
		if entry.SegmentID != input.Lines[index].Evidence.SegmentID || entry.Quote != "值？" {
			t.Fatal("evidence retry lost its original source")
		}
	}
}

func TestNoteModelRepairsOnlyAnUnambiguousQuoteReference(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"entries\":[{\"kind\":\"task\",\"text\":\"检查授权状态\",\"source\":1,\"quote\":\"检查授权状态\",\"assignee\":null}]}"}}]}`)
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.NoteTranscriptInput{Lines: []recording.NoteSourceLine{
		{Text: "我们先讨论上线排期"},
		{Text: "待办是检查授权状态", Evidence: recording.NoteEvidence{SegmentID: "verified-source"}},
	}}
	result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil || len(result.Entries) != 1 || result.Entries[0].SegmentID != "verified-source" {
		t.Fatalf("expected the source containing the unique quote: %+v %v", result, err)
	}
	input.Lines = append(input.Lines, recording.NoteSourceLine{Text: "第二次提到检查授权状态"})
	result, err = generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	var failure *recording.NoteGenerationFailure
	if !errors.As(err, &failure) || failure.Code != recording.CodeNoteGenerationInvalid || len(result.Entries) != 0 {
		t.Fatalf("ambiguous quote produced an accepted draft: entries=%d error=%v", len(result.Entries), err)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected one normal request and exactly two attempts for the ambiguous response, got %d", calls.Load())
	}
}

func TestNoteModelKeepsVerifiedDraftsWhenAnotherCitationNeedsRecovery(t *testing.T) {
	const first = `{"entries":[
		{"kind":"discussion","text":"销售在周末增长","source":1,"quote":"嗯，周末的销售情况明显比平日好。","assignee":null},
		{"kind":"discussion","text":"例句里的未证实事项","source":2,"quote":"复测导出，负责人待定","assignee":null}
	]}`
	var calls atomic.Int32
	var invalidRecovery atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request noteModelRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		calls.Add(1)
		content := first
		if request.ResponseFormat.JSONSchema.Name == "note_evidence" {
			content = `{"picks":{"1":[1],"2":[2]}}`
			if invalidRecovery.Load() {
				content = `{"picks":{"1":[9],"2":[2]}}`
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.NoteTranscriptInput{Lines: []recording.NoteSourceLine{
		{Text: "周末的销售情况明显比平日好。", Evidence: recording.NoteEvidence{SegmentID: "sales"}},
		{Text: "值得讨论的是排队时间。", Evidence: recording.NoteEvidence{SegmentID: "queue"}},
	}}
	result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil || calls.Load() != 2 || len(result.Entries) != 2 {
		t.Fatalf("expected verified and recovered entries, got %+v, calls %d, error %v", result, calls.Load(), err)
	}
	if kept := result.Entries[0]; kept.Text != "销售在周末增长" || kept.Quote != input.Lines[0].Text || kept.SegmentID != "sales" {
		t.Fatalf("lost the verified first-pass summary or retained the added filler: %+v", kept)
	}
	if recovered := result.Entries[1]; recovered.Text != input.Lines[1].Text || recovered.SegmentID != "queue" {
		t.Fatalf("recovery did not keep the original words from the second turn: %+v", recovered)
	}
	for _, quote := range []string{"嗯，我们决定停止销售。", "嗯，周末的销售情况明显比平日差。", "周末的销售情况嗯明显比平日好。"} {
		if _, _, ok := resolveNoteQuote(input.Lines, 0, quote); ok {
			t.Fatalf("accepted a changed statement as literal: %q", quote)
		}
	}
	invalidRecovery.Store(true)
	result, err = generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 2}, input)
	var failure *recording.NoteGenerationFailure
	if !errors.As(err, &failure) || failure.Code != recording.CodeNoteGenerationInvalid || calls.Load() != 4 || len(result.Entries) != 0 {
		t.Fatalf("published an incomplete batch after recovery failed: %+v, calls %d, error %v", result, calls.Load(), err)
	}
}

func TestNoteModelKeepsAStatedHopeAsDiscussion(t *testing.T) {
	line := recording.NoteSourceLine{Text: "呃，希望大家继续保持现在的服务状态。",
		Evidence: recording.NoteEvidence{SegmentID: "public-discussion"}}
	var result noteModelResult
	if err := json.Unmarshal([]byte(`{"entries":[{"kind":"decision","text":"决定延续当前的服务做法","source":1,"quote":"继续保持现在的服务状态","assignee":null}]}`), &result); err != nil {
		t.Fatal(err)
	}
	chunk := []recording.NoteSourceLine{line}
	drafts, err := resolveNoteDrafts(chunk, noteModelLines(chunk, nil), nil, result)
	if err != nil || len(drafts) != 1 || drafts[0].Kind != recording.NoteDiscussion || drafts[0].Quote != line.Text || drafts[0].Text != line.Text {
		t.Fatalf("a stated hope became a decision: %+v, %v", drafts, err)
	}
}

func TestNoteModelKeepsUnspokenRosterNamesOutOfDraftText(t *testing.T) {
	const rosterName = "验收专名"
	const decision = "这次会议确定周五完成发布。"
	const commitment = "我会整理发布说明。"
	const spoken = "王小雨提交了评审材料。"
	input := recording.NoteTranscriptInput{
		Participants: []recording.NoteParticipant{{ID: "participant-a", Name: rosterName}, {ID: "participant-b", Name: "王小雨"}},
		Lines: []recording.NoteSourceLine{
			{Text: decision, Evidence: recording.NoteEvidence{SegmentID: "decision", ContactID: "participant-a"}},
			{Text: commitment, Evidence: recording.NoteEvidence{SegmentID: "task", ContactID: "participant-a"}},
			{Text: spoken, Evidence: recording.NoteEvidence{SegmentID: "discussion", ContactID: "participant-b"}},
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request noteModelRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) != 2 ||
			!strings.Contains(request.Messages[1].Content, rosterName) {
			t.Error("fixture requires the confirmed roster label in the model request")
		}
		content := fmt.Sprintf(`{"entries":[
			{"kind":"decision","text":"验收专名确定周五发布","source":1,"quote":%q,"assignee":null},
			{"kind":"task","text":"验收 专名整理发布说明","source":2,"quote":%q,"assignee":1},
			{"kind":"discussion","text":"王小雨已提交材料","source":3,"quote":%q,"assignee":null}
		]}`, decision, commitment, spoken)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	drafts, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil || len(drafts.Entries) != 3 {
		t.Fatalf("expected three drafts: %+v %v", drafts, err)
	}
	first, second, third := drafts.Entries[0], drafts.Entries[1], drafts.Entries[2]
	if first.Text != decision || first.SegmentID != "decision" || first.Kind != recording.NoteDecision {
		t.Errorf("unexpected decision: %+v", first)
	}
	if second.Text != commitment || second.AssigneeID != "participant-a" || second.Kind != recording.NoteTask {
		t.Errorf("unexpected task: %+v", second)
	}
	if third.Text != "王小雨已提交材料" || third.SegmentID != "discussion" {
		t.Errorf("unexpected discussion: %+v", third)
	}
}

func TestNoteModelRetriesInvalidEvidenceWithTheSameTranscript(t *testing.T) {
	const original = "请核对上一版的采购清单"
	const transcript = "这一轮先汇报。" + original + "。"
	requests := make(chan noteModelRequest, 4)
	var calls atomic.Int32
	var emptyRetry atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request noteModelRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- request
		attempt := calls.Add(1)
		content := `{"entries":[{"kind":"task","text":"核对采购清单","source":1,"quote":"采购部门已经确认了下单。","assignee":null}]}`
		if attempt == 2 {
			content = `{"picks":{"1":[2]}}`
			if emptyRetry.Load() {
				content = `{"picks":{"1":[]}}`
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "fixture-model", "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.NoteTranscriptInput{Lines: []recording.NoteSourceLine{
		{Text: transcript, Evidence: recording.NoteEvidence{SegmentID: "verified-source", StartMS: 100, EndMS: 500}},
	}}
	batch, err := model.GenerateBatch(t.Context(), "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input, "")
	if err != nil || calls.Load() != 2 || len(batch.Entries) != 1 || batch.Entries[0].Quote != original+"。" ||
		batch.Entries[0].Kind != recording.NoteTask || batch.Entries[0].Text != "核对上一版的采购清单" || batch.Entries[0].SegmentID != "verified-source" {
		t.Fatalf("expected exactly one draft supported by the second response, got %+v and %v", batch.Entries, err)
	}
	first, second := <-requests, <-requests
	var selection struct{ Transcript []noteModelLine }
	guidance := "\n\n【整理要求】\n" + recording.NoteTemplateGuidance("general")
	if first.Messages[0].Content != noteProviderPrompt+guidance || second.Messages[0].Content != noteEvidenceRetryPrompt+guidance ||
		json.Unmarshal([]byte(second.Messages[1].Content), &selection) != nil || len(selection.Transcript) != 2 ||
		selection.Transcript[1].Reference != 2 || selection.Transcript[1].Text != original+"。" {
		t.Fatal("evidence retry did not supply the original transcript sentences as selectable sources")
	}
	// An empty repair must not be published as a successful replacement.
	calls.Store(0)
	emptyRetry.Store(true)
	batch, err = model.GenerateBatch(t.Context(), "fixture-recording", recording.NoteGenerationJob{Attempt: 2}, input, "")
	var failure *recording.NoteGenerationFailure
	if !errors.As(err, &failure) || failure.Code != recording.CodeNoteGenerationInvalid || calls.Load() != 2 || len(batch.Entries) != 0 {
		t.Fatalf("expected empty repair to leave the job failed, got %+v and %v", batch.Entries, err)
	}
}

func TestExtractiveNoteSelectionSpreadsEvidenceAndRequiresLiteralAction(t *testing.T) {
	const contact = "confirmed-person"
	chunk := []recording.NoteSourceLine{
		{Text: "各位校长大家好。现在开始介绍政策。", Evidence: recording.NoteEvidence{SegmentID: "opening"}},
		{Text: "上周主管部门印发意见，要求检查采购清单。", Evidence: recording.NoteEvidence{SegmentID: "context"}},
		{Text: "这项工作我们已经完成。", Evidence: recording.NoteEvidence{SegmentID: "completed"}},
		{Text: "会议决定保留两套配置。", Evidence: recording.NoteEvidence{SegmentID: "decision"}},
		{Text: "请核对库存数据？", Evidence: recording.NoteEvidence{SegmentID: "question"}},
		{Text: "我会整理并发送本周清单。", Evidence: recording.NoteEvidence{SegmentID: "task", ContactID: contact}},
	}
	roster := []recording.NoteParticipant{{ID: contact, Name: "阿青"}}
	lines := extractiveNoteLines(chunk, map[string]int{contact: 1})
	sections := noteEvidenceSections(lines)
	if len(sections) != 3 || sections[0].First != 1 || sections[0].Last != 3 || sections[1].First != 4 ||
		sections[1].Last != 5 || sections[2].First != 6 || sections[2].Last != 7 {
		t.Fatalf("expected three sections with no source turn split across sections: %+v", sections)
	}
	properties := extractiveNoteFormat(sections).JSONSchema.Schema["properties"].(map[string]any)
	choices := properties["picks"].(map[string]any)["anyOf"].([]map[string]any)
	if len(choices) != len(sections) {
		t.Fatal("every section must be able to provide the required selection")
	}
	for index, choice := range choices {
		for name, schema := range choice["properties"].(map[string]any) {
			minItems, required := schema.(map[string]any)["minItems"]
			if required != (name == sections[index].Name) || required && minItems != 1 {
				t.Fatalf("expected one required pick with the other sections allowed to be empty: %+v", choice)
			}
		}
	}
	result := extractiveNoteResult{Picks: map[string][]int{"1": {1, 2}, "2": {4, 5}, "3": {6, 7}}}
	drafts, err := bindExtractiveNoteDrafts(chunk, lines, roster, sections, result)
	if err != nil || len(drafts) != 5 || drafts[0].Kind != recording.NoteDiscussion || drafts[1].Kind != recording.NoteDiscussion ||
		drafts[2].Kind != recording.NoteDecision || drafts[3].Kind != recording.NoteDiscussion || drafts[4].Kind != recording.NoteTask ||
		drafts[4].AssigneeID != contact {
		t.Fatalf("unexpected classifications or duplicated turns: %+v, %v", drafts, err)
	}
	result.Picks["1"] = []int{7}
	if _, err := bindExtractiveNoteDrafts(chunk, lines, roster, sections, result); err == nil {
		t.Fatal("accepted a reference from another section")
	}
}

func TestNoteQuoteCanContinueAcrossAdjacentFragmentsOfTheSameSpeaker(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "请检查设备，", Evidence: recording.NoteEvidence{Speaker: "0", EndMS: 900}},
		{Text: "这项暂时还没人负责。", Evidence: recording.NoteEvidence{Speaker: "0", StartMS: 1100, EndMS: 2300}},
		{Text: "我们晚些再决定。", Evidence: recording.NoteEvidence{Speaker: "1", StartMS: 2400}},
	}
	if !matchesNoteQuote(lines, "检查设备。这项暂时还没人负责。") {
		t.Fatal("continuous quote spanning two fragments was rejected")
	}
	for _, quote := range []string{"这项暂时还没人负责。", "检查设备，这项暂时还没人负责。我们晚些再决定。", "，。"} {
		if matchesNoteQuote(lines, quote) {
			t.Fatalf("quote was not anchored to the first speaker and fragment: %q", quote)
		}
	}
}

func TestNoteCitationKeepsOnlyTheFragmentsUsedByTheQuote(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "请整理清单，", Evidence: recording.NoteEvidence{SegmentID: "first", Speaker: "s", EndMS: 1200}},
		{Text: "发给团队，", Evidence: recording.NoteEvidence{SegmentID: "second", Speaker: "s", StartMS: 1300, EndMS: 2400}},
		{Text: "并记录当天的结果。", Evidence: recording.NoteEvidence{SegmentID: "third", Speaker: "s", StartMS: 2500, EndMS: 3700}},
	}
	drafts := []recording.GeneratedNoteDraft{
		{SegmentID: "first", Quote: "整理清单"},
		{SegmentID: "first", Quote: "整理清单，发给团队"},
		{SegmentID: "first", Quote: "整理清单，发给团队，并记录当天的结果"},
	}
	if err := bindNoteCitationFragments(lines, drafts); err != nil {
		t.Fatal(err)
	}
	for index, want := range [][]string{nil, {"second"}, {"second", "third"}} {
		if !slices.Equal(drafts[index].FollowingSegments, want) {
			t.Fatalf("quote %d references %v, want %v", index+1, drafts[index].FollowingSegments, want)
		}
	}
}

func TestNoteModelKeepsActionAndOwnerStatusInOneLine(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "检查设备，", Evidence: recording.NoteEvidence{Speaker: "0", EndMS: 900}},
		{Text: "这项暂时还没人负责。", Evidence: recording.NoteEvidence{Speaker: "0", StartMS: 1100, EndMS: 2300}},
		{Text: "另外补测网络，", Evidence: recording.NoteEvidence{Speaker: "1", StartMS: 2400, EndMS: 3200}},
		{Text: "我来记录结果。", Evidence: recording.NoteEvidence{Speaker: "0", StartMS: 3300, EndMS: 4400}},
	}
	merged := noteModelLines(lines, nil)
	if len(merged) != 3 || merged[0].Text != "检查设备，这项暂时还没人负责。" ||
		merged[1].Reference != 2 || merged[1].start != 2 || merged[2].start != 3 {
		t.Fatalf("invalid model context or source mapping: %+v", merged)
	}
}

func TestNoteDraftsKeepTheConditionOrQuestionInTheSource(t *testing.T) {
	const person = "contact-a"
	roster := []recording.NoteParticipant{{ID: person, Name: "阿青"}}
	chunk := []recording.NoteSourceLine{
		{Text: "如果法务同意，", Evidence: recording.NoteEvidence{SegmentID: "condition", Speaker: "0", EndMS: 1200}},
		{Text: "阿青负责发送通知。", Evidence: recording.NoteEvidence{SegmentID: "conditional-task", Speaker: "0", StartMS: 1350, EndMS: 2300}},
		{Text: "建议下周试用新版。", Evidence: recording.NoteEvidence{SegmentID: "proposal"}},
		{Text: "原定周五，是否改到周四？", Evidence: recording.NoteEvidence{SegmentID: "question"}},
		{Text: "上线日期还没决定。", Evidence: recording.NoteEvidence{SegmentID: "pending"}},
		{Text: "有人建议周一上线。会议决定周五上线。", Evidence: recording.NoteEvidence{SegmentID: "decision"}},
		{Text: "阿青负责整理资料。", Evidence: recording.NoteEvidence{SegmentID: "confirmed-task"}},
	}
	var result noteModelResult
	const response = `{"entries":[
		{"kind":"task","text":"发送通知","quote":"阿青负责发送通知","source":1,"assignee":1},
		{"kind":"decision","text":"下周试用新版","quote":"下周试用新版","source":2,"assignee":null},
		{"kind":"decision","text":"改到周四","quote":"改到周四","source":3,"assignee":null},
		{"kind":"decision","text":"确定上线日期","quote":"上线日期","source":4,"assignee":null},
		{"kind":"decision","text":"周五上线","quote":"周五上线","source":5,"assignee":null},
		{"kind":"task","text":"整理资料","quote":"整理资料","source":6,"assignee":null}
	]}`
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		t.Fatal(err)
	}
	drafts, err := resolveNoteDrafts(chunk, noteModelLines(chunk, nil), roster, result)
	if err != nil || len(drafts) != 6 {
		t.Fatalf("expected six drafts with verified sources: %d %v", len(drafts), err)
	}
	for i, want := range []struct{ source, text string }{
		{"condition", "如果法务同意，阿青负责发送通知。"},
		{"proposal", chunk[2].Text},
		{"question", chunk[3].Text},
		{"pending", chunk[4].Text},
	} {
		draft := drafts[i]
		if draft.Kind != recording.NoteDiscussion || draft.AssigneeID != "" ||
			draft.Text != want.text || draft.Quote != want.text || draft.SegmentID != want.source {
			t.Errorf("draft %d should preserve its tentative source: %+v", i, draft)
		}
	}
	if drafts[4].Kind != recording.NoteDecision || drafts[4].SegmentID != "decision" ||
		drafts[5].Kind != recording.NoteTask || drafts[5].AssigneeID != person || drafts[5].SegmentID != "confirmed-task" ||
		drafts[5].Quote != "阿青负责整理资料" {
		t.Fatalf("expected the literal assignment and its confirmed participant: %+v", drafts[5])
	}
	lines := extractiveNoteLines(chunk[:2], nil)
	sections := noteEvidenceSections(lines)
	evidence := extractiveNoteResult{Picks: map[string][]int{"1": {}, "2": {2}}}
	retried, err := bindExtractiveNoteDrafts(chunk[:2], lines, roster, sections, evidence)
	if err != nil || len(retried) != 1 || !reflect.DeepEqual(retried[0], drafts[0]) {
		t.Fatalf("the evidence selection retry lost the original condition: %+v %v", retried, err)
	}
}

func TestNoteChunksPreserveAContinuationAtTheLineAndByteLimits(t *testing.T) {
	action := recording.NoteSourceLine{Text: "检查设备，", Evidence: recording.NoteEvidence{Speaker: "0", StartMS: 3000, EndMS: 3500}}
	status := recording.NoteSourceLine{Text: "这项还没有人负责。", Evidence: recording.NoteEvidence{Speaker: "0", StartMS: 3700, EndMS: 4700}}
	for name, prefix := range map[string][]recording.NoteSourceLine{
		"line limit": make([]recording.NoteSourceLine, noteChunkLines-1),
		"byte limit": {{Text: strings.Repeat("a", noteChunkBytes-60)}},
	} {
		t.Run(name, func(t *testing.T) {
			chunks, err := splitNoteInput(append(prefix, action, status))
			if err != nil || len(chunks) != 2 || len(chunks[0]) != len(prefix) || len(chunks[1]) != 2 {
				t.Fatalf("continuation was split across requests: %d chunks, error %v", len(chunks), err)
			}
			modelLines := noteModelLines(chunks[1], nil)
			if len(modelLines) != 1 || modelLines[0].Text != action.Text+status.Text || modelLines[0].start != 0 {
				t.Fatalf("model did not get the combined turn with its source: %+v", modelLines)
			}
		})
	}
}

func TestNoteModelKeepsExplicitUnassignedActionWhenModelLabelsItDiscussion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"entries\":[{\"kind\":\"discussion\",\"text\":\"讨论设备检查安排\",\"source\":1,\"quote\":\"暂时还没人负责\",\"assignee\":null}]}"}}]}`)
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.NoteTranscriptInput{Lines: []recording.NoteSourceLine{
		{Text: "检查设备，", Evidence: recording.NoteEvidence{SegmentID: "action-source", Speaker: "0", EndMS: 900}},
		{Text: "这项暂时还没人负责。", Evidence: recording.NoteEvidence{SegmentID: "status-source", Speaker: "0", StartMS: 1100}},
	}}
	result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil || len(result.Entries) != 1 {
		t.Fatalf("expected one recovered action: %+v %v", result, err)
	}
	got := result.Entries[0]
	if got.Kind != recording.NoteTask || got.AssigneeID != "" || got.SegmentID != "action-source" || got.Text != "检查设备" {
		t.Fatalf("unexpected unassigned task: %+v", got)
	}
}

func TestNoteModelRecoversOnlyUncoveredOutstandingActions(t *testing.T) {
	for _, test := range []struct {
		name   string
		output string
		want   string
	}{
		{"omitted action", `[]`, "长录音还需要真机复测"},
		{"classified as discussion", `[{"kind":"discussion","text":"提到真机复测","source":1,"quote":"真机复测","assignee":null}]`, "长录音还需要真机复测"},
		{"already a task", `[{"kind":"task","text":"长录音真机复测","source":1,"quote":"真机复测","assignee":null}]`, "长录音真机复测"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
					"finish_reason": "stop", "message": map[string]any{"content": `{"entries":` + test.output + `}`},
				}}})
			}))
			defer server.Close()
			model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
			if err != nil {
				t.Fatal(err)
			}
			input := recording.NoteTranscriptInput{Lines: []recording.NoteSourceLine{
				{Text: "长录音还需要真机复测。", Evidence: recording.NoteEvidence{SegmentID: "required-source"}},
				{Text: "还需要复测设备吗？", Evidence: recording.NoteEvidence{SegmentID: "question-source"}},
			}}
			result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
			if err != nil || len(result.Entries) != 1 {
				t.Fatalf("expected one action: %+v %v", result, err)
			}
			got := result.Entries[0]
			if got.Kind != recording.NoteTask || got.Text != test.want || got.AssigneeID != "" || got.SegmentID != "required-source" {
				t.Fatalf("unexpected outstanding task: %+v", got)
			}
		})
	}
}

func TestNoteDraftsKeepReportedCheckSeparateFromFollowUp(t *testing.T) {
	const progress = "昨天我验证了浏览器断网续传"
	const followUp = "长录音还需要真机复测"
	chunk := []recording.NoteSourceLine{
		{Text: progress + "，", Evidence: recording.NoteEvidence{SegmentID: "progress", Speaker: "0", EndMS: 900}},
		{Text: followUp + "。", Evidence: recording.NoteEvidence{SegmentID: "follow-up", Speaker: "0", StartMS: 1100, EndMS: 2200}},
		{Text: progress + "。", Evidence: recording.NoteEvidence{SegmentID: "duplicate-progress", Speaker: "0", StartMS: 4500}},
	}
	for _, output := range []string{
		`{"entries":[]}`,
		`{"entries":[
		  {"kind":"task","text":"验证浏览器续传","source":1,"quote":"验证了浏览器断网续传","assignee":null},
		  {"kind":"discussion","text":"续传测试通过","source":1,"quote":"昨天我验证了浏览器断网续传","assignee":null},
		  {"kind":"task","text":"长录音真机复测","source":1,"quote":"长录音还需要真机复测","assignee":null}
		]}`,
	} {
		var result noteModelResult
		if err := json.Unmarshal([]byte(output), &result); err != nil {
			t.Fatal(err)
		}
		drafts, err := resolveNoteDrafts(chunk, noteModelLines(chunk, nil), nil, result)
		if err != nil || len(drafts) != 2 {
			t.Fatalf("expected exactly one progress note and one task: %+v %v", drafts, err)
		}
		for _, draft := range drafts {
			switch draft.SegmentID {
			case "progress":
				if draft.Kind != recording.NoteDiscussion || draft.Text != progress || draft.Quote != progress {
					t.Errorf("completed check changed meaning: %+v", draft)
				}
			case "follow-up":
				if draft.Kind != recording.NoteTask || draft.Quote != followUp || draft.AssigneeID != "" {
					t.Errorf("follow-up lost its evidence: %+v", draft)
				}
			default:
				t.Errorf("unexpected source: %+v", draft)
			}
		}
		if drafts[0].SegmentID == drafts[1].SegmentID {
			t.Fatalf("one source was duplicated: %+v", drafts)
		}
	}
}

func TestNoteTaskCitationStartsAfterTheConfirmedSpeakersIntroduction(t *testing.T) {
	person := recording.NoteParticipant{ID: "person-a", Name: "阿青"}
	lines := []recording.NoteSourceLine{
		{Text: "我是阿青，", Evidence: recording.NoteEvidence{Speaker: "0", ContactID: person.ID, EndMS: 900}},
		{Text: "收到，测试清单由我整理并发送。", Evidence: recording.NoteEvidence{Speaker: "0", ContactID: person.ID, StartMS: 1100}},
	}
	quote := lines[0].Text + lines[1].Text
	if !matchesNoteQuote(lines, quote) {
		t.Fatal("the original continuous quote must be valid")
	}
	if index, action := noteTaskCitation(lines, 0, quote, person); index != 1 || action != lines[1].Text {
		t.Fatalf("citation remained on the introduction: %d %q", index, action)
	}
	lines[1].Evidence.Speaker = "1"
	if index, action := noteTaskCitation(lines, 0, quote, person); index != 0 || action != quote {
		t.Fatalf("citation crossed a change of speaker: %d %q", index, action)
	}
}

func TestNoteModelRetainsLiteralFollowUpsOmittedByTheProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		content := `{"entries":[{"kind":"discussion","text":"会议背景","source":1,"quote":"会上介绍了背景","assignee":null},` +
			`{"kind":"task","text":"核对清单","source":3,"quote":"会后我先核对清单","assignee":1},` +
			`{"kind":"task","text":"与校长们联系","source":4,"quote":"我还要和校长们多联系","assignee":null}]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.NoteTranscriptInput{
		Participants: []recording.NoteParticipant{{ID: "moderator", Name: "主持人"}},
		Lines: []recording.NoteSourceLine{
			{Text: "会上介绍了背景。", Evidence: recording.NoteEvidence{SegmentID: "context"}},
			{Text: "还有其他几个问题，会后我们单独再联系校长。", Evidence: recording.NoteEvidence{SegmentID: "group-task", ContactID: "moderator"}},
			{Text: "会后我先核对清单。", Evidence: recording.NoteEvidence{SegmentID: "personal-task", ContactID: "moderator"}},
			{Text: "这个我在想，这个会后，我还要和校长们多联系，进一步了解经验。", Evidence: recording.NoteEvidence{SegmentID: "personal-contact", ContactID: "moderator"}},
		},
	}
	for i := range input.Lines {
		input.Lines[i].Evidence.TextSHA = strings.Repeat("a", 64)
		input.Lines[i].Evidence.Speaker = "0"
	}
	result, err := model.GenerateBatch(t.Context(), "sample", recording.NoteGenerationJob{Attempt: 1}, input, "")
	if err != nil || len(result.Entries) != 4 {
		t.Fatalf("expected a single recovered draft alongside the existing entries: %+v, %v", result.Entries, err)
	}
	if recovered := result.Entries[3]; recovered.Kind != recording.NoteTask || recovered.SegmentID != "group-task" ||
		recovered.Quote != "会后我们单独再联系校长" || recovered.AssigneeID != "" {
		t.Fatalf("unexpected recovered follow-up: %+v", recovered)
	}
	if owned := result.Entries[2]; owned.AssigneeID != "moderator" || owned.Quote != "这个会后，我还要和校长们多联系" {
		t.Fatalf("the provider's draft should retain the speaker and literal promise: %+v", owned)
	}
	bound, err := input.BindDrafts(result.GeneratedNoteDrafts)
	if err != nil || len(bound) != len(result.Entries) || bound[2].Input.AssigneeID != "moderator" {
		t.Fatalf("expected a bound speaker as assignee, got %+v, %v", bound, err)
	}
}

func TestNoteModelKeepsBackgroundSeparateFromFollowUpInTheSameSentence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		content := `{"entries":[{"kind":"task","text":"确认仓库里的三类材料","source":1,"quote":"仓库目前有三类材料","assignee":null}]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	input := recording.NoteTranscriptInput{
		Participants: []recording.NoteParticipant{{ID: "moderator", Name: "主持人"}},
		Lines: []recording.NoteSourceLine{{
			Text:     "仓库目前有三类材料，会后我先核对清单。",
			Evidence: recording.NoteEvidence{SegmentID: "source", ContactID: "moderator", Speaker: "0", TextSHA: strings.Repeat("a", 64)},
		}},
	}
	result, err := model.GenerateBatch(t.Context(), "sample", recording.NoteGenerationJob{Attempt: 1}, input, "")
	if err != nil || len(result.Entries) != 2 {
		t.Fatalf("expected the original discussion and one task, got %+v, %v", result.Entries, err)
	}
	note, task := result.Entries[0], result.Entries[1]
	if note.Kind != recording.NoteDiscussion || task.Kind != recording.NoteTask ||
		task.AssigneeID != "moderator" || task.Quote != "会后我先核对清单" {
		t.Fatalf("the background must remain discussion and only the promise may become a task: %+v", result.Entries)
	}
}

func TestNoteModelRecoversExplicitTaskWhenDiscussionsFillBatch(t *testing.T) {
	for _, count := range []int{noteChunkDrafts - 1, noteChunkDrafts} {
		t.Run(fmt.Sprintf("%d provider entries", count), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				const entry = `{"kind":"discussion","text":"介绍设备情况","source":1,"quote":"介绍设备情况","assignee":null}`
				content := `{"entries":[` + entry + strings.Repeat(","+entry, count-1) + `]}`
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
					"finish_reason": "stop", "message": map[string]any{"content": content},
				}}})
			}))
			defer server.Close()
			model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
			if err != nil {
				t.Fatal(err)
			}
			input := recording.NoteTranscriptInput{
				Participants: []recording.NoteParticipant{{ID: "confirmed-participant", Name: "小吴"}},
				Lines: []recording.NoteSourceLine{
					{Text: "介绍设备情况", Evidence: recording.NoteEvidence{SegmentID: "discussion-source"}},
					{Text: "最后确认：小吴负责汇总记录，并向团队通报。", Evidence: recording.NoteEvidence{SegmentID: "task-source"}},
				},
			}
			result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
			if err != nil {
				t.Fatal(err)
			}
			if count < noteChunkDrafts {
				if len(result.Entries) != count {
					t.Fatalf("unexpected recovery below the provider limit: %+v", result.Entries)
				}
				return
			}
			if len(result.Entries) != count+1 {
				t.Fatalf("expected one recovered task, got %d entries", len(result.Entries))
			}
			task := result.Entries[count]
			if task.Kind != recording.NoteTask || task.Text != "汇总记录，并向团队通报" ||
				task.SegmentID != "task-source" || task.AssigneeID != "confirmed-participant" {
				t.Fatalf("recovered task lost its wording, source, or assignee: %+v", task)
			}
		})
	}
}

func TestNoteModelRejectsTruncatedOrUnexpectedOutput(t *testing.T) {
	for _, content := range []string{
		`{"choices":[{"finish_reason":"length","message":{"content":"{\"entries\":[]}"}}]}`,
		`{"choices":[{"finish_reason":"stop","message":{"content":"{\"entries\":[]}{}"}}]}`,
		`{"choices":[{"finish_reason":"stop","message":{"content":"{\"entries\":[],\"unexpected\":true}"}}]}`,
		`{"choices":[{"finish_reason":"stop","message":{"content":"{\"entries\":null}"}}]}`,
	} {
		if _, err := readNoteModelResponse(strings.NewReader(content)); err == nil {
			t.Fatal("accepted malformed provider response")
		}
	}
}

func TestNoteModelRetriesOnlyTheInterruptedBatch(t *testing.T) {
	var input recording.NoteTranscriptInput
	for i := range noteChunkLines + 1 {
		input.Lines = append(input.Lines, recording.NoteSourceLine{
			Text: fmt.Sprintf("测试发言 %d", i), Evidence: recording.NoteEvidence{SegmentID: fmt.Sprintf("segment-%d", i), StartMS: int64(i) * 1000},
		})
	}
	received := make(chan string, 8)
	var secondBatchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var outer noteModelRequest
		var data struct {
			Transcript []noteModelLine `json:"transcript"`
		}
		if json.NewDecoder(request.Body).Decode(&outer) != nil || len(outer.Messages) < 2 ||
			json.Unmarshal([]byte(outer.Messages[1].Content), &data) != nil || len(data.Transcript) == 0 {
			t.Error("invalid request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		first := data.Transcript[0].Text
		received <- first
		if first == "测试发言 100" && secondBatchCalls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		content := fmt.Sprintf(`{"entries":[{"kind":"discussion","text":%q,"source":1,"quote":%q,"assignee":null}]}`, first, first)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]any{"content": content},
		}}})
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input)
	if err != nil {
		t.Fatal(err)
	}
	var requests []string
	for len(received) > 0 {
		requests = append(requests, <-received)
	}
	if !slices.Equal(requests, []string{"测试发言 0", "测试发言 100", "测试发言 100"}) ||
		len(result.Entries) != 2 || result.Entries[0].SegmentID != "segment-0" || result.Entries[1].SegmentID != "segment-100" {
		t.Fatalf("expected first batch once, second batch twice and two results, got %v and %+v", requests, result)
	}
}

func TestNoteModelSwitchesToEvidenceSelectionAfterTimeout(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		phase string
		picks string
	}{
		{"waiting for headers", "headers", `{"picks":{"1":[1]}}`},
		{"waiting for the body", "body", `{"picks":{"1":[1]}}`},
		{"gateway timeout", "gateway", `{"picks":{"1":[1]}}`},
		{"unusable retry preserves progress", "gateway", `{"picks":{"1":[]}}`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := calls.Add(1)
				var request noteModelRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if attempt == 1 {
					if request.ResponseFormat.JSONSchema.Name != "note_drafts" {
						t.Error("expected full draft generation first")
					}
					if scenario.phase == "gateway" {
						w.Header().Set("Retry-After", "0")
						w.WriteHeader(http.StatusGatewayTimeout)
						return
					}
					if scenario.phase == "body" {
						w.WriteHeader(http.StatusOK)
						w.(http.Flusher).Flush()
					}
					<-r.Context().Done()
					return
				}
				if attempt != 2 || request.ResponseFormat.JSONSchema.Name != "note_evidence" || request.MaxCompletionTokens != 240 {
					t.Error("expected exactly one bounded evidence-selection retry")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
					"finish_reason": "stop", "message": map[string]any{"content": scenario.picks},
				}}})
			}))
			defer server.Close()
			model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
			if err != nil {
				t.Fatal(err)
			}
			model.client.Timeout = 250 * time.Millisecond
			input := recording.NoteTranscriptInput{Lines: []recording.NoteSourceLine{{
				Text: "请提交核对结果。", Evidence: recording.NoteEvidence{SegmentID: "first", StartMS: 1000},
			}}}
			result, err := model.GenerateBatch(t.Context(), "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, input, "")
			if calls.Load() != 2 {
				t.Fatalf("requests: got %d, want 2", calls.Load())
			}
			if scenario.name == "unusable retry preserves progress" {
				var failure *recording.NoteGenerationFailure
				if !errors.As(err, &failure) || failure.Code != recording.CodeNoteGenerationInvalid || !failure.Temporary {
					t.Fatalf("unusable retry should keep prior batches eligible for resume: %v", err)
				}
				return
			}
			if err != nil || len(result.Entries) != 1 || result.Entries[0].SegmentID != "first" {
				t.Fatalf("expected the selected evidence for the timed-out batch: %+v, %v", result, err)
			}
		})
	}
}

func TestNoteModelReportsTheFailingBatchWithoutLoggingProviderContent(t *testing.T) {
	const privateContent = "fixture-provider-private-payload"
	const token = "fixture-provider-token"
	for _, test := range []struct {
		status int
		code   string
		tries  int
	}{
		{http.StatusTooManyRequests, recording.CodeNoteGenerationBusy, 2},
		{http.StatusUnauthorized, recording.CodeNoteGenerationAccessDenied, 1},
		{http.StatusForbidden, recording.CodeNoteGenerationAccessDenied, 1},
		{http.StatusGatewayTimeout, recording.CodeNoteGenerationTimeout, 2},
		{http.StatusServiceUnavailable, recording.CodeNoteGenerationUnavailable, 2},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			core, logs := observer.New(zap.InfoLevel)
			t.Cleanup(zap.ReplaceGlobals(zap.New(core)))
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 1 {
					_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"entries\":[]}"}}]}`)
					return
				}
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, privateContent)
			}))
			defer server.Close()
			model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", token)
			if err != nil {
				t.Fatal(err)
			}
			var input recording.NoteTranscriptInput
			for i := range noteChunkLines + 1 {
				input.Lines = append(input.Lines, recording.NoteSourceLine{
					Text: privateContent, Evidence: recording.NoteEvidence{StartMS: int64(i * 1000)},
				})
			}
			result, err := generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 7}, input)
			var failure *recording.NoteGenerationFailure
			if !errors.As(err, &failure) || failure.Code != test.code || len(result.Entries) != 0 {
				t.Fatalf("expected terminal %s without partial drafts, got %v and %d drafts", test.code, err, len(result.Entries))
			}
			batches := logs.FilterMessage("recording_note_model_batch_finished")
			if batches.Len() != 1+test.tries || batches.FilterField(zap.Int("batch", 1)).FilterField(zap.String("outcome", "success")).Len() != 1 {
				t.Fatalf("expected a successful first batch before the failure, saw %d messages", batches.Len())
			}
			incident := batches.FilterField(zap.Int("batch", 2)).FilterField(zap.Int("batch_count", 2)).
				FilterField(zap.String("recording_id", "fixture-recording")).FilterField(zap.Int64("attempt", 7)).
				FilterField(zap.Int64("first_source_start_ms", 100000)).FilterField(zap.String("phase", "upstream_status")).
				FilterField(zap.Int("upstream_status", test.status)).FilterField(zap.String("error_code", test.code)).
				FilterField(zap.String("error_message", recording.NoteGenerationMessage(test.code)))
			if incident.Len() != test.tries || incident.FilterField(zap.Int("provider_attempt", test.tries)).Len() != 1 {
				t.Fatal("failed batch log is missing its location or safe failure details")
			}
			formatted := fmt.Sprint(batches.All()[1].ContextMap())
			if strings.Contains(formatted, privateContent) || strings.Contains(formatted, token) || strings.Contains(formatted, server.URL) {
				t.Fatal("failed batch logged sensitive model content or connection details")
			}
		})
	}
}

func TestNoteRetryAfterSupportsSecondsAndHTTPDates(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	for header, want := range map[string]time.Duration{
		"0":    0,
		" 12 ": 12 * time.Second,
		now.Add(-time.Second).Format(http.TimeFormat):    0,
		now.Add(8 * time.Second).Format(http.TimeFormat): 8 * time.Second,
		"31":                         noteMaxRetryDelay + time.Second,
		"10000000000000000000000000": noteMaxRetryDelay + time.Second,
		"n/a":                        noteRetryDelay,
	} {
		if got := noteRetryAfter(header, now); got != want {
			t.Errorf("header %q: got %v, want %v", header, got, want)
		}
	}
}

func TestNoteModelLeavesLongProviderWaitToTheOperator(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = generateNoteBatches(t.Context(), model, "fixture-recording", recording.NoteGenerationJob{Attempt: 1}, recording.NoteTranscriptInput{
		Lines: []recording.NoteSourceLine{{Text: "测试发言"}},
	})
	var failure *recording.NoteGenerationFailure
	if !errors.As(err, &failure) || failure.Code != recording.CodeNoteGenerationBusy || calls.Load() != 1 {
		t.Fatalf("expected one provider call and rate limit error, got %d: %v", calls.Load(), err)
	}
}

func TestNoteModelRejectsACheckpointFromADifferentConfiguration(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer server.Close()
	model, err := newNoteModel(server.URL+"/v1/chat/completions", "note-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = model.GenerateBatch(t.Context(), "fixture", recording.NoteGenerationJob{Attempt: 2, Batch: 1},
		recording.NoteTranscriptInput{}, "prior-model-key")
	var failure *recording.NoteGenerationFailure
	if !errors.As(err, &failure) || failure.Code != recording.CodeNoteGenerationModelChanged || calls.Load() != 0 {
		t.Fatalf("model change must stop before submitting another batch: %v, %d calls", err, calls.Load())
	}
}
