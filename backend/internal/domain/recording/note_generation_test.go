package recording

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestNoteProgressRetainsDistinctDraftsAcrossBatches(t *testing.T) {
	const batchCount = 24
	var input NoteTranscriptInput
	var batches []GeneratedNoteBatch
	for batch := range batchCount {
		source := NoteEvidence{SegmentID: fmt.Sprintf("rec_%032x", batch), TextSHA: strings.Repeat("1", 64)}
		input.Lines = append(input.Lines, NoteSourceLine{Evidence: source})
		batches = append(batches, noteDraftBatch(source.SegmentID, 0, 12))
	}
	last := &batches[len(batches)-1]
	last.Entries = append(last.Entries, GeneratedNoteDraft{Kind: NoteTask, SegmentID: last.Entries[0].SegmentID, Text: "核对最后一批测试结果"})
	progress := NoteGenerationProgress{Fingerprint: input.Fingerprint()}
	for index, batch := range batches {
		if err := progress.Add(input, batch); err != nil {
			t.Fatalf("batch %d should fit after removing repeated drafts: %v", index+1, err)
		}
		// Each next batch reads the persisted progress rather than sharing memory.
		payload, err := json.Marshal(progress)
		if err != nil {
			t.Fatal(err)
		}
		progress = NoteGenerationProgress{}
		if err := json.Unmarshal(payload, &progress); err != nil {
			t.Fatal(err)
		}
	}
	if len(progress.Drafts) != 13 || progress.Drafts[12].Input.Kind != NoteTask ||
		progress.Drafts[12].Evidence.SegmentID != input.Lines[batchCount-1].Evidence.SegmentID {
		t.Fatalf("expected repeated drafts and the unique last task with its source, got %d", len(progress.Drafts))
	}
	for _, draft := range progress.Drafts[:12] {
		if draft.Evidence.SegmentID != input.Lines[0].Evidence.SegmentID {
			t.Fatal("later duplicates displaced the earliest source")
		}
	}
}

func TestNoteProgressRejectsNewDraftBeyondDistinctLimit(t *testing.T) {
	source := NoteEvidence{SegmentID: "rec_" + strings.Repeat("a", 32), TextSHA: strings.Repeat("1", 64)}
	input := NoteTranscriptInput{Lines: []NoteSourceLine{{Evidence: source}}}
	progress := NoteGenerationProgress{Fingerprint: input.Fingerprint()}
	for first := 0; first < MaxNoteModelDrafts; first += 12 {
		if err := progress.Add(input, noteDraftBatch(source.SegmentID, first, min(12, MaxNoteModelDrafts-first))); err != nil {
			t.Fatal(err)
		}
	}
	if err := progress.Add(input, noteDraftBatch(source.SegmentID, 0, 1)); err != nil {
		t.Fatalf("duplicate should fit at the limit: %v", err)
	}
	err := progress.Add(input, noteDraftBatch(source.SegmentID, MaxNoteModelDrafts, 1))
	var failure *NoteGenerationFailure
	if !errors.As(err, &failure) || failure.Code != CodeNoteGenerationBudget || len(progress.Drafts) != MaxNoteModelDrafts {
		t.Fatalf("expected the distinct-draft budget failure with prior progress preserved, got %v", err)
	}
}

func noteDraftBatch(segmentID string, first, count int) GeneratedNoteBatch {
	batch := GeneratedNoteBatch{
		GeneratedNoteDrafts: GeneratedNoteDrafts{Model: "test"},
		ModelKey:            "test-model",
	}
	for index := range count {
		batch.Entries = append(batch.Entries, GeneratedNoteDraft{
			Kind: NoteDiscussion, SegmentID: segmentID, Text: fmt.Sprintf("核对第 %d 项会议记录", first+index),
		})
	}
	return batch
}

func TestNoteDraftsRequireAssigneeEvidenceAndNormalizeDuplicates(t *testing.T) {
	firstID := "rec_" + strings.Repeat("a", 32)
	secondID := "rec_" + strings.Repeat("b", 32)
	source := NoteEvidence{SegmentID: "rec_" + strings.Repeat("c", 32), ContactID: firstID, TextSHA: strings.Repeat("1", 64)}
	input := NoteTranscriptInput{
		Lines:        []NoteSourceLine{{Evidence: source}},
		Participants: []NoteParticipant{{ID: firstID, Name: "小林"}, {ID: secondID, Name: "小吴"}},
	}
	draft := func(text, quote, assignee string) GeneratedNoteDraft {
		return GeneratedNoteDraft{Kind: NoteTask, Text: text, Quote: quote, AssigneeID: assignee, SegmentID: source.SegmentID}
	}
	rows, err := input.BindDrafts(GeneratedNoteDrafts{Model: "test", Entries: []GeneratedNoteDraft{
		draft("复测导出", "小吴，请你负责复测导出。", secondID),
		draft("复测导出。", "小吴，请你负责复测导出。", secondID),
		draft("复测导入", "收到，我来复测导入。", firstID),
		draft("检查权限", "小吴上次提到权限，这次还没有人负责。", secondID),
		draft("整理日志", "我会整理日志。", secondID),
		draft("同步配置", "小吴负责同步配置吗？", secondID),
		draft("复测导出", "收到，我来复测导出。", firstID),
		draft("整理清单", "收到，清单由我整理并发给团队。", firstID),
		draft("提交方案", "这次不能由我提交方案。", firstID),
	}})
	if err != nil || len(rows) != 8 {
		t.Fatalf("expected eight distinct tasks: %+v %v", rows, err)
	}
	for i, want := range []string{secondID, firstID, "", "", "", firstID, firstID, ""} {
		if got := rows[i].Input.AssigneeID; got != want {
			t.Errorf("task %q assignee %q, want %q", rows[i].Input.Text, got, want)
		}
	}
	input.Participants[0].Name = "小吴"
	rows, err = input.BindDrafts(GeneratedNoteDrafts{Model: "test", Entries: []GeneratedNoteDraft{
		draft("复测导出", "小吴，请你负责复测导出。", secondID),
	}})
	if err != nil || len(rows) != 1 || rows[0].Input.AssigneeID != "" {
		t.Fatalf("a name shared by two participants did not identify an assignee: %+v %v", rows, err)
	}
}

func TestExplicitOwnerlessTaskNeedsInstructionAndUnassignedStatus(t *testing.T) {
	if task, ok := ExplicitOwnerlessTask("请检查备份是否成功，这项还没有人负责。"); !ok || task != "检查备份是否成功" {
		t.Fatalf("explicit unassigned task was missed: %q, %v", task, ok)
	}
	for _, quote := range []string{"建议检查备份，负责人待定。", "检查备份了吗？负责人待定。", "检查已完成，负责人待定。", "检查备份，是否要指派负责人？", "验证了备份，负责人待定。"} {
		if task, ok := ExplicitOwnerlessTask(quote); ok {
			t.Errorf("should not generate task %q from %q", task, quote)
		}
	}
}

func TestNoteFollowUpsGroundCollectiveWorkAndPersonalCommitments(t *testing.T) {
	participants := []NoteParticipant{{ID: "moderator", Name: "主持人"}, {ID: "principal", Name: "校长"}}
	line := NoteSourceLine{Evidence: NoteEvidence{SegmentID: "line", ContactID: "moderator"}}
	for _, sample := range []struct{ text, quote, owner string }{
		{"还有其他几个问题，会后我们单独再联系校长，刚才信号不太好。", "会后我们单独再联系校长", ""},
		{"你们各个部门儿这个下面员工一定要培训一下儿。", "你们各个部门儿这个下面员工一定要培训一下儿", ""},
		{"当然还有就是连那个你们各个部门这个下边员工一定要培训一下。", "当然还有就是连那个你们各个部门这个下边员工一定要培训一下", ""},
		{"会后我先核对清单。", "会后我先核对清单", "moderator"},
		{"这个我在想，这个会后，我还要和校长们多联系，进一步了解经验。", "这个会后，我还要和校长们多联系", "moderator"},
		{"问题还没有答完，会后，我们将整理剩下的提问。", "会后，我们将整理剩下的提问", ""},
		{"有很多提问，未来我也会把这个问题收集起来。", "未来我也会把这个问题收集起来", "moderator"},
		{"我们之后可能会整理，我会再跟几位老师商量。", "我会再跟几位老师商量", "moderator"},
	} {
		line.Text = sample.text
		drafts := ExplicitNoteFollowUps(line, "", participants)
		if len(drafts) != 1 || drafts[0].Kind != NoteTask || drafts[0].AssigneeID != sample.owner || drafts[0].Quote != sample.quote {
			t.Fatalf("unexpected drafts for %q: %+v", sample.text, drafts)
		}
	}
	if !noteAssigneeEvidence(line.Evidence, "会后我先核对清单", participants[0], true) ||
		!noteAssigneeEvidence(line.Evidence, "这个会后，我还要和校长们多联系", participants[0], true) ||
		!noteAssigneeEvidence(line.Evidence, "未来我也会把这个问题收集起来", participants[0], true) ||
		noteAssigneeEvidence(line.Evidence, "未来我也会把这个问题收集起来", participants[1], true) ||
		noteAssigneeEvidence(line.Evidence, "这个会后，我还要和校长们多联系", participants[1], true) ||
		noteAssigneeEvidence(line.Evidence, "会后我们单独再联系校长", participants[1], true) {
		t.Fatal("ownership must distinguish a speaker's commitment from the people being contacted")
	}
	for _, text := range []string{
		"会后我们单独再联系校长？", "要是还有问题，会后我联系校长。", "建议会后我联系校长。",
		"如果没听清，会后，我还要和校长们多联系。", "会后，我本来就和校长有联系。",
		"会后，我不打算和校长再联系。", "有兴趣的朋友，可以会后跟我联系。", "会后。我们已经整理过问题。",
		"你们各部门不一定要培训员工。", "你们是否一定要培训员工。", "我来补充一下。",
		"未来我也可能把问题收集起来。", "如果老师同意，我会再和几位老师商量。", "我会和老师商量吗？",
	} {
		line.Text = text
		if drafts := ExplicitNoteFollowUps(line, "", participants); len(drafts) != 0 {
			t.Fatalf("non-committal sentence produced tasks for %q: %+v", text, drafts)
		}
	}
	line.Text = "会后我联系校长。"
	if drafts := ExplicitNoteFollowUps(line, "如果有新的问题，", participants); len(drafts) != 0 {
		t.Fatalf("a conditional continuation produced task drafts: %+v", drafts)
	}
}

func TestNoteFollowUpsRecoverTeamPromisesWithTheMaterialInTheirSource(t *testing.T) {
	participants := []NoteParticipant{{ID: "moderator", Name: "主持人"}}
	line := NoteSourceLine{Evidence: NoteEvidence{SegmentID: "line", ContactID: "moderator"}}
	for _, sample := range []struct{ sentence, action, quote string }{
		{"这张卡片我们随后会安排收集，跟大家对接。", "收集这张卡片", "这张卡片我们随后会安排收集"},
		{"中考数据在这里,那后边的时候我们也会发到我们相应的一个家长群里面去，大家可以看到。", "把中考数据发到我们相应的一个家长群里面去", "中考数据在这里,那后边的时候我们也会发到我们相应的一个家长群里面去"},
		{"然后后面的话我们会把这个视频剪辑，然后给大家确认，然后还有这个文稿可以吧。", "剪辑这个视频，给大家确认", "然后后面的话我们会把这个视频剪辑，然后给大家确认"},
		{"然后意见都非常宝贵，我们会整理出来。", "整理意见", "然后意见都非常宝贵，我们会整理出来"},
		{"我们稍后会发送录音摘要。", "发送录音摘要", "我们稍后会发送录音摘要"},
	} {
		line.Text = sample.sentence
		drafts := ExplicitNoteFollowUps(line, "", participants)
		if len(drafts) != 1 || drafts[0].Kind != NoteTask || drafts[0].AssigneeID != "" ||
			drafts[0].Text != sample.action || drafts[0].Quote != sample.quote {
			t.Errorf("unexpected team task for %q: %+v", sample.sentence, drafts)
		}
	}
	for _, sentence := range []string{
		"如果拿到同意，我们会把这个视频剪辑。", "这张卡片我们可以安排收集。", "我们可能会整理录音摘要。",
		"我们会整理出来。", "数据在这里，我们会发到哪个群吗？", "我们会把这个视频剪辑过的部分重新播放。",
		"主持人刚才说了，我们会整理出来。", "资料在这里，我们会整理出来了。", "我们会发到家长群。",
	} {
		line.Text = sentence
		if drafts := ExplicitNoteFollowUps(line, "", participants); len(drafts) != 0 {
			t.Errorf("unsupported team task for %q: %+v", sentence, drafts)
		}
	}
}

func TestExplicitCompletedNoteCheckRetainsTheReportedResult(t *testing.T) {
	for _, clause := range []string{
		"昨天我验证了浏览器断网续传，", "我们今天复测过恢复流程仍然失败。", "我已经核对验收清单。",
	} {
		check, ok := ExplicitCompletedNoteCheck(clause, "")
		if !ok || check != strings.TrimRight(clause, "，。") {
			t.Errorf("reported check %q produced %q, accepted=%v", clause, check, ok)
		}
	}
	for _, test := range []struct{ clause, preceding string }{
		{"还需要验证断网续传。", ""}, {"我们还没验证录音。", ""}, {"我验证了录音吗", ""},
		{"我们今晚要核对清单。", ""}, {"我验证了录音。", "如果现场允许，"},
		{"测试过期证书。", ""}, {"验证过程要记录。", ""}, {"我测试了一下。", ""},
	} {
		if check, ok := ExplicitCompletedNoteCheck(test.clause, test.preceding); ok {
			t.Errorf("inconclusive report %q unexpectedly produced %q", test.clause, check)
		}
	}
}

func TestExplicitOutstandingTaskKeepsRequirementsWithLiteralActions(t *testing.T) {
	for _, quote := range []string{"长录音还需要真机复测。", "仍需核对退款记录。", "恢复方案尚需验证。"} {
		if task, ok := ExplicitOutstandingTask(quote, ""); !ok || task != strings.TrimSuffix(quote, "。") {
			t.Errorf("literal requirement %q produced %q, accepted=%v", quote, task, ok)
		}
	}
	for _, quote := range []string{
		"长录音还需要真机复测吗", "如果下周上线就还需要复测长录音。", "建议仍需核对数据。",
		"原本还需要复测长录音。", "长录音已经复测。", "长录音不再需要复测。", "长录音还不需要复测。",
		"是否还需复测长录音", "我们还需要测试报告。", "仍需准备。", "还需要讨论上线日期。", "长录音还需要真机复测，",
	} {
		if task, ok := ExplicitOutstandingTask(quote, ""); ok {
			t.Errorf("statement %q unexpectedly produced %q", quote, task)
		}
	}
	if task, ok := ExplicitOutstandingTask("长录音还需要真机复测。", "如果下周决定上线，"); ok {
		t.Errorf("conditional requirement unexpectedly produced %q", task)
	}
}

func TestExplicitAssignedTaskNeedsSingleUnambiguousInstruction(t *testing.T) {
	people := []NoteParticipant{{ID: "contact-a", Name: "小吴"}, {ID: "contact-b", Name: "小林"}}
	text := "背景已经说明。最后确认：小吴负责核对版本，并通知团队。"
	task, ok := ExplicitAssignedTask(text, people)
	if !ok || task.AssigneeID != "contact-a" || task.Quote != "小吴负责核对版本，并通知团队" || task.Text != "核对版本，并通知团队" {
		t.Fatalf("expected literal action and matching assignee: %+v %v", task, ok)
	}
	for _, text := range []string{"小吴负责核对版本吗？", "小吴负责过核对版本。", "小吴负责核对版本。小林负责安装。", "暂未确认：小吴负责核对版本。"} {
		if task, ok := ExplicitAssignedTask(text, people); ok {
			t.Errorf("unsupported inference from %q produced %+v", text, task)
		}
	}
	people[1].Name = people[0].Name
	if _, ok := ExplicitAssignedTask(text, people); ok {
		t.Fatal("an ambiguous name must not identify an assignee")
	}
}
