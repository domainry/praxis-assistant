package recording

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

var (
	mandatoryGroupCue = regexp.MustCompile(`^(?:[呃嗯啊] *)*(?:你们|我们|咱们|各(?:个)?部门|各位)(?:一定要|必须|务必)`)
	responseTrigger   = regexp.MustCompile(`^(?:[呃嗯啊] *)*一[旦但]([^。；！？!?]{4,85}?)(?:[，, ]|就要|就应|就|应当|应|须|要|和)*及时(?:进行)?(回答|答复|回复|通知|上报|汇报|报告|处理)([^，,。；！？!?]{0,25})$`)
	precautionTopic   = regexp.MustCompile(`^(?:(?:比如|例如|[呃嗯啊]) *)*(?:这个|这些|这批|这份)?([\p{Han}\p{N}]{2,15}?)(?:那个|这个|啊|呢)?(?:你们|我们|咱们)?(?:一定要|必须|务必)(?:注意|留意)$`)
	preventableError  = regexp.MustCompile(`^(?:你们|我们|咱们)?(?:不要|不得|别)([贴填写发选放录传记][错漏反])[呃嗯啊呀]*$`)
)

type groundedNoteInstruction struct {
	draft  recording.GeneratedNoteDraft
	action string
}

func linkedResponseTask(lines []recording.NoteSourceLine, index int) (groundedNoteInstruction, bool) {
	line := lines[index]
	if recording.TentativeNoteStatement(line.Text) {
		return groundedNoteInstruction{}, false
	}
	clauses := strings.FieldsFunc(line.Text, func(r rune) bool { return strings.ContainsRune(noteSentenceEnd, r) })
	for position, raw := range clauses {
		match := responseTrigger.FindStringSubmatch(strings.TrimFunc(raw, noteSpaceOrPunctuation))
		if len(match) == 0 || !literalResponseAction(match[1], match[3]) {
			continue
		}
		var earlier []string
		for _, sentence := range clauses[:position] {
			earlier = append(earlier, strings.FieldsFunc(sentence, breaksNoteClause)...)
		}
		origin, found := responseInstructionOrigin(lines, index, earlier)
		if !found {
			continue
		}
		condition := strings.TrimSpace(strings.ReplaceAll(match[1], "呃", ""))
		action := match[2] + strings.Trim(strings.TrimSpace(match[3]), "呃嗯啊呀 ")
		return newGroundedInstruction(lines[origin:index+1], "一旦"+condition+"，及时"+action, match[2])
	}
	return groundedNoteInstruction{}, false
}

func literalResponseAction(trigger, target string) bool {
	if !strings.Contains(trigger, "遇到") && !strings.Contains(trigger, "发现") && !strings.Contains(trigger, "收到") &&
		!strings.Contains(trigger, "发生") && !strings.Contains(trigger, "出现") {
		return false
	}
	for _, cue := range []string{"要是", "如果", "可以", "建议", "未必", "不必", "不用", "不需要", "是否", "待决定", "还没决定"} {
		if strings.Contains(trigger, cue) || strings.Contains(target, cue) {
			return false
		}
	}
	trigger = strings.TrimSpace(trigger)
	return !strings.HasSuffix(trigger, "不") && !strings.HasSuffix(trigger, "没") &&
		!strings.HasPrefix(target, "了") && !strings.HasPrefix(target, "过") && !strings.HasPrefix(target, "吗") &&
		!strings.HasSuffix(target, "吗") && !strings.HasSuffix(target, "么")
}

func responseInstructionOrigin(lines []recording.NoteSourceLine, index int, earlier []string) (int, bool) {
	for previous := index; previous >= max(0, index-noteQuoteFragments+1); previous-- {
		if previous < index {
			if !noteQuoteContinues(lines[previous].Evidence, lines[previous+1].Evidence) {
				break
			}
			earlier = strings.FieldsFunc(lines[previous].Text, breaksNoteClause)
		}
		for _, part := range slices.Backward(earlier) {
			part = strings.TrimSpace(part)
			if strings.Trim(part, "呃嗯啊呀 ") == "" {
				continue
			}
			return previous, mandatoryGroupCue.MatchString(part) && !recording.TentativeNoteStatement(part) &&
				!recording.TentativeNoteStatement(lines[previous].Text)
		}
	}
	return 0, false
}

func linkedPrecautionTask(lines []recording.NoteSourceLine, index int) (groundedNoteInstruction, bool) {
	line := lines[index]
	if recording.TentativeNoteStatement(line.Text) {
		return groundedNoteInstruction{}, false
	}
	parts := strings.FieldsFunc(line.Text, breaksNoteClause)
	for position, part := range parts {
		match := preventableError.FindStringSubmatch(strings.TrimSpace(part))
		if len(match) == 0 {
			continue
		}
		origin, topic := index, ""
		if position > 0 {
			topic = parts[position-1]
		} else if index > 0 && noteQuoteContinues(lines[index-1].Evidence, line.Evidence) &&
			!recording.TentativeNoteStatement(lines[index-1].Text) {
			previous := strings.FieldsFunc(lines[index-1].Text, breaksNoteClause)
			if len(previous) > 0 {
				origin, topic = index-1, previous[len(previous)-1]
			}
		}
		if reference := precautionTopic.FindStringSubmatch(strings.TrimSpace(topic)); len(reference) > 0 {
			return newGroundedInstruction(lines[origin:index+1], "注意"+reference[1]+"，不要"+match[1], match[1])
		}
	}
	return groundedNoteInstruction{}, false
}

func newGroundedInstruction(lines []recording.NoteSourceLine, text, action string) (groundedNoteInstruction, bool) {
	if utf8.RuneCountInString(text) > recording.MaxNoteTextChars {
		return groundedNoteInstruction{}, false
	}
	draft := recording.GeneratedNoteDraft{Kind: recording.NoteTask, Text: text, SegmentID: lines[0].Evidence.SegmentID}
	var quote strings.Builder
	for index, line := range lines {
		quote.WriteString(line.Text)
		if index > 0 {
			draft.FollowingSegments = append(draft.FollowingSegments, line.Evidence.SegmentID)
		}
	}
	draft.Quote = quote.String()
	return groundedNoteInstruction{draft: draft, action: action}, true
}

func appendLinkedInstruction(drafts []recording.GeneratedNoteDraft, task groundedNoteInstruction) []recording.GeneratedNoteDraft {
	for _, existing := range drafts {
		if existing.Kind != recording.NoteTask ||
			(existing.SegmentID != task.draft.SegmentID && !slices.Contains(task.draft.FollowingSegments, existing.SegmentID)) {
			continue
		}
		if strings.Contains(noteQuoteText(existing.Quote), task.action) && strings.Contains(existing.Text, task.action) {
			return drafts
		}
	}
	return append(drafts, task.draft)
}
