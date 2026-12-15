package recording

import (
	"slices"
	"strings"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestPlacementUsesTheAdjacentObjectEvenAcrossBatches(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "每个部门每天都有特价商品。", Evidence: recording.NoteEvidence{SegmentID: "inventory", Speaker: "lead", EndMS: 2000}},
		{Text: "这个一定要放到，那儿就是门口。", Evidence: recording.NoteEvidence{SegmentID: "instruction", Speaker: "lead", StartMS: 4500, EndMS: 6500}},
	}
	if drafts := addLinkedNoteTasks(lines, 0, 1, nil, nil); len(drafts) != 0 {
		t.Fatal("the context-only batch must not publish the task")
	}
	drafts := addLinkedNoteTasks(lines, 1, 2, nil, nil)
	if len(drafts) != 1 || drafts[0].Text != "摆放特价商品" || drafts[0].SegmentID != "inventory" ||
		!slices.Equal(drafts[0].FollowingSegments, []string{"instruction"}) || drafts[0].AssigneeID != "" {
		t.Fatalf("lost the referred object or its source: %+v", drafts)
	}
	for _, override := range []struct {
		text    string
		speaker string
		startMS int64
	}{
		{"这个一定要放到门口。", "other", 4500},
		{"这个一定要放到门口。", "lead", 5200},
		{"这个可以放到门口。", "lead", 4500},
		{"这个一定要放到门口吗？", "lead", 4500},
	} {
		modified := slices.Clone(lines)
		modified[1].Text, modified[1].Evidence.Speaker, modified[1].Evidence.StartMS = override.text, override.speaker, override.startMS
		if drafts := addLinkedNoteTasks(modified, 1, 2, nil, nil); len(drafts) != 0 {
			t.Fatalf("merged an ambiguous or disconnected command: %+v", drafts)
		}
	}
}

func TestTeamFollowUpKeepsTheObjectAcrossTranscriptAndBatchBoundaries(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "这份表格，", Evidence: recording.NoteEvidence{SegmentID: "material", Speaker: "lead", ContactID: "known", EndMS: 900}},
		{Text: "我们随后会安排收集。", Evidence: recording.NoteEvidence{SegmentID: "promise", Speaker: "lead", ContactID: "known", StartMS: 1000, EndMS: 2400}},
	}
	if got := addLinkedNoteTasks(lines, 0, 1, nil, nil); len(got) != 0 {
		t.Fatalf("context without a promise became a task: %+v", got)
	}
	partial := recording.GeneratedNoteDraft{Kind: recording.NoteTask, SegmentID: "promise", Quote: "我们随后会安排收集", Text: "收集表格"}
	got := addLinkedNoteTasks(lines, 1, 2, []recording.GeneratedNoteDraft{partial}, nil)
	if len(got) != 1 || got[0].Text != "收集这份表格" || got[0].SegmentID != "material" || got[0].AssigneeID != "" ||
		!slices.Equal(got[0].FollowingSegments, []string{"promise"}) || noteQuoteFragmentCount(lines, got[0].Quote) != 2 {
		t.Fatalf("expected one team task with both original fragments: %+v", got)
	}
	for _, source := range []recording.NoteEvidence{
		{Speaker: "other", ContactID: "known", StartMS: 1000, EndMS: 2400},
		{Speaker: "lead", ContactID: "other", StartMS: 1000, EndMS: 2400},
		{Speaker: "lead", ContactID: "known", StartMS: 2500, EndMS: 3600},
	} {
		modified := slices.Clone(lines)
		modified[1].Evidence = source
		if got := addLinkedNoteTasks(modified, 1, 2, nil, nil); len(got) != 0 {
			t.Fatalf("joined a disconnected promise to the preceding material: %+v", got)
		}
	}
}

func TestTransferRetainsTheRoleObjectAndDestinationSources(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "你们哪个区域负责人啊，", Evidence: recording.NoteEvidence{SegmentID: "role", Speaker: "lead", EndMS: 800}},
		{Text: "及时把他们遗留的小推车，", Evidence: recording.NoteEvidence{SegmentID: "object", Speaker: "lead", StartMS: 900, EndMS: 2000}},
		{Text: "送到规划区，以便其他客户使用。", Evidence: recording.NoteEvidence{SegmentID: "destination", Speaker: "lead", StartMS: 2200, EndMS: 3200}},
	}
	drafts := addLinkedNoteTasks(lines, 1, 2, nil, nil)
	if len(drafts) != 1 || drafts[0].Text != "及时把他们遗留的小推车送到规划区" || drafts[0].SegmentID != "role" ||
		!slices.Equal(drafts[0].FollowingSegments, []string{"object", "destination"}) || drafts[0].AssigneeID != "" {
		t.Fatalf("the transfer needs the complete source with no invented owner: %+v", drafts)
	}
	if !strings.Contains(drafts[0].Quote, lines[2].Text) {
		t.Fatal("the stored evidence omitted the destination")
	}
	if got := addLinkedNoteTasks(lines, 1, 2, drafts, nil); len(got) != 1 {
		t.Fatalf("the same provider task must not be added twice: %+v", got)
	}
	for _, replace := range []recording.NoteSourceLine{
		{Text: "送到规划区。", Evidence: recording.NoteEvidence{Speaker: "other", StartMS: 2200, EndMS: 3200}},
		{Text: "送到规划区。", Evidence: recording.NoteEvidence{Speaker: "lead", ContactID: "different", StartMS: 2200, EndMS: 3200}},
		{Text: "送到哪里？", Evidence: lines[2].Evidence},
		{Text: "送到那个。我们还是继续讨论。", Evidence: lines[2].Evidence},
	} {
		other := slices.Clone(lines)
		other[2] = replace
		if drafts := addLinkedNoteTasks(other, 1, 2, nil, nil); len(drafts) != 0 {
			t.Fatalf("invented an unconfirmed transfer: %+v", drafts)
		}
	}
}

func TestTransferReplacesPartialDraftsAndKeepsOtherWorkAcrossBatches(t *testing.T) {
	lines := []recording.NoteSourceLine{
		{Text: "推车挡住通道。", Evidence: recording.NoteEvidence{SegmentID: "context", Speaker: "lead", EndMS: 900}},
		{Text: "先检查货品。你们哪个区域负责人啊，及时把遗留的推车，送到咱那个。",
			Evidence: recording.NoteEvidence{SegmentID: "command", Speaker: "lead", StartMS: 1000, EndMS: 3000}},
		{Text: "现现在那个规划区那儿，以便下一位顾客使用，请小吴负责整理标签。",
			Evidence: recording.NoteEvidence{SegmentID: "destination", Speaker: "lead", StartMS: 3200, EndMS: 7200}},
	}
	first := recording.GeneratedNoteDraft{Kind: recording.NoteTask, SegmentID: "command", Text: "检查货品", Quote: "先检查货品"}
	partial := recording.GeneratedNoteDraft{Kind: recording.NoteTask, SegmentID: "command", Text: "移动推车", Quote: "及时把遗留的推车，送到咱那个"}
	echo := recording.GeneratedNoteDraft{Kind: recording.NoteTask, SegmentID: "context", Text: partial.Text, Quote: lines[0].Text}
	destination := recording.GeneratedNoteDraft{Kind: recording.NoteTask, SegmentID: "destination", Text: "把推车放到规划区", Quote: "现现在那个规划区那儿，以便下一位顾客使用"}
	wholeTurn := recording.GeneratedNoteDraft{Kind: recording.NoteTask, SegmentID: "destination", Text: lines[2].Text, Quote: lines[2].Text}
	participants := []recording.NoteParticipant{{ID: "wu", Name: "小吴"}}

	for _, split := range []bool{false, true} {
		var got []recording.GeneratedNoteDraft
		if split {
			got = addLinkedNoteTasks(lines, 0, 2, []recording.GeneratedNoteDraft{echo, first, partial}, participants)
			got = append(got, addLinkedNoteTasks(lines, 2, 3, []recording.GeneratedNoteDraft{destination, wholeTurn}, participants)...)
		} else {
			got = addLinkedNoteTasks(lines, 0, 3, []recording.GeneratedNoteDraft{echo, first, partial, destination, wholeTurn}, participants)
		}
		if len(got) != 3 || !slices.ContainsFunc(got, func(d recording.GeneratedNoteDraft) bool {
			return d.Kind == recording.NoteTask && d.Text == "整理标签" && d.AssigneeID == "wu" && d.SegmentID == "destination"
		}) || !slices.ContainsFunc(got, func(d recording.GeneratedNoteDraft) bool {
			return d.Kind == recording.NoteTask && d.Text == first.Text && d.Quote == first.Quote
		}) {
			t.Fatalf("split=%v: independent tasks should survive with their evidence: %+v", split, got)
		}
		if !slices.ContainsFunc(got, func(draft recording.GeneratedNoteDraft) bool {
			return draft.Text == "及时把遗留的推车送到规划区那儿" && draft.AssigneeID == "" &&
				draft.SegmentID == "command" && slices.Equal(draft.FollowingSegments, []string{"destination"}) &&
				!strings.Contains(draft.Quote, "检查货品") && !strings.Contains(draft.Quote, "整理标签") &&
				noteQuoteFragmentCount(lines[1:], draft.Quote) == 2
		}) {
			t.Fatalf("split=%v: expected a complete, single transfer with an exact quote: %+v", split, got)
		}
	}
}

func TestLinkedInstructionsRecoverRequiredResponsesAndPrecautions(t *testing.T) {
	texts := []string{
		"你们一定要对把这个对待客户这块一定要积极主动。",
		"呃，",
		"一旦客户遇到呃不明白的商品和及时进行回答啊，",
		"比如呃这个标签那个你们一定要注意，",
		"咱们不要贴错，",
	}
	lines := make([]recording.NoteSourceLine, len(texts))
	for index, text := range texts {
		lines[index] = recording.NoteSourceLine{Text: text, Evidence: recording.NoteEvidence{
			SegmentID: string(rune('a' + index)), Speaker: "lead", TextSHA: strings.Repeat("a", 64),
			StartMS: int64(index * 1000), EndMS: int64(index*1000 + 900),
		}}
	}
	input := recording.NoteTranscriptInput{Lines: lines}
	for _, boundary := range []int{1, 2, 4} {
		drafts := addLinkedNoteTasks(lines, 0, boundary, nil, nil)
		drafts = append(drafts, addLinkedNoteTasks(lines, boundary, len(lines), nil, nil)...)
		bound, err := input.BindDrafts(recording.GeneratedNoteDrafts{Model: "model", Entries: drafts})
		if err != nil || len(bound) != 2 {
			t.Fatalf("boundary %d: expected two grounded actions, got %+v, %v", boundary, drafts, err)
		}
		if first := drafts[0]; first.Text != "一旦客户遇到不明白的商品，及时回答" || first.SegmentID != "a" ||
			!slices.Equal(first.FollowingSegments, []string{"b", "c"}) || first.AssigneeID != "" ||
			noteQuoteFragmentCount(lines, first.Quote) != 3 {
			t.Fatalf("response lost its trigger, directive, or citation: %+v", first)
		}
		if second := drafts[1]; second.Text != "注意标签，不要贴错" || second.SegmentID != "d" ||
			!slices.Equal(second.FollowingSegments, []string{"e"}) || second.AssigneeID != "" ||
			noteQuoteFragmentCount(lines[3:], second.Quote) != 2 {
			t.Fatalf("precaution lost its object or citation: %+v", second)
		}
		if withExisting := addLinkedNoteTasks(lines, 0, len(lines), drafts, nil); len(withExisting) != 2 {
			t.Fatalf("repeated the same action: %+v", withExisting)
		}
	}

	for _, example := range []struct {
		lead, response, reminder, caution string
		breakSpeaker                      bool
	}{
		{"我们可以主动服务。", texts[2], "标签以前出过问题。", texts[4], false},
		{"如果流程确定，你们一定要主动服务。", texts[2], "前提是开店，这批价签一定要注意。", texts[4], false},
		{texts[0], "一旦出现争议可以及时回答。", texts[3], "咱们不要贴错吗？", false},
		{texts[0], "一旦遇到投诉没及时回复啊。", "这批标签要不要特别注意？", texts[4], false},
		{texts[0], texts[2], texts[3], texts[4], true},
	} {
		modified := slices.Clone(lines)
		modified[0].Text, modified[2].Text, modified[3].Text, modified[4].Text = example.lead, example.response, example.reminder, example.caution
		if example.breakSpeaker {
			modified[2].Evidence.Speaker = "other"
			modified[4].Evidence.ContactID = "different"
		}
		if drafts := addLinkedNoteTasks(modified, 0, len(modified), nil, nil); len(drafts) != 0 {
			t.Fatalf("invented a task from a tentative, retrospective, or disconnected statement: %+v", drafts)
		}
	}
}

func TestLinkedInstructionsUseTheSameRulesInsideOneTurn(t *testing.T) {
	line := recording.NoteSourceLine{
		Text:     "值班人员，你们务必保持联络。一旦收到警报，要及时通知维修人员。这份工单你们一定要注意，咱们不要填错。",
		Evidence: recording.NoteEvidence{SegmentID: "instructions", Speaker: "lead", EndMS: 5000},
	}
	drafts := addLinkedNoteTasks([]recording.NoteSourceLine{line}, 0, 1, nil, nil)
	if len(drafts) != 2 || drafts[0].Text != "一旦收到警报，及时通知维修人员" || drafts[1].Text != "注意工单，不要填错" {
		t.Fatalf("expected both operational instructions: %+v", drafts)
	}
	for _, draft := range drafts {
		if draft.SegmentID != line.Evidence.SegmentID || len(draft.FollowingSegments) != 0 || draft.AssigneeID != "" {
			t.Fatalf("expected one exact source and an unassigned task: %+v", draft)
		}
	}
}
