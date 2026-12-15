package recording

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const noteReferenceGapMS = 3000
const noteSentenceEnd = "。！？；!?;\n"

var (
	placementSubject = regexp.MustCompile(`^(?:每个|各个|各)(?:部门|区域)儿?(?:每天|每日)?都有([\p{Han}\p{N}]{2,18})$`)
	placementCommand = regexp.MustCompile(`^(?:这个|这些|这批|它们)(?:一定要|务必|必须)(放到|摆到|摆放)(.*)$`)
	transferRole     = regexp.MustCompile(`^(?:你们|各)(?:哪个|各个|个)?区域(?:的)?负责人(?:啊|呀)?$`)
	transferVerb     = regexp.MustCompile(`送到|放回|归还到`)
)

type linkedNoteTask struct {
	draft   recording.GeneratedNoteDraft
	command string
	verb    string
}

type linkedTransfer struct {
	draft          recording.GeneratedNoteDraft
	firstSource    int
	lastSource     int
	destinationEnd int
}

func addLinkedNoteTasks(lines []recording.NoteSourceLine, start, end int, drafts []recording.GeneratedNoteDraft, roster []recording.NoteParticipant) []recording.GeneratedNoteDraft {
	// A transfer can start in the previous batch. Each batch removes the
	// partial drafts it produced, and the batch containing the command adds
	// the complete transfer once.
	for index := max(0, start-noteQuoteFragments+1); index < end; index++ {
		if transfer, found := linkedTransferTask(lines, index); found && transfer.lastSource >= start {
			drafts = mergeLinkedTransfer(drafts, transfer, lines, roster, index >= start)
		}
		if index < start {
			continue
		}
		if task, found := linkedTeamNoteFollowUp(lines, index); found {
			drafts = appendLinkedTeamFollowUp(drafts, task)
		}
		if task, found := linkedResponseTask(lines, index); found {
			drafts = appendLinkedInstruction(drafts, task)
		}
		if task, found := linkedPrecautionTask(lines, index); found {
			drafts = appendLinkedInstruction(drafts, task)
		}
		task, found := linkedPlacementTask(lines, index)
		if !found {
			continue
		}
		if !slices.ContainsFunc(drafts, func(existing recording.GeneratedNoteDraft) bool {
			return existing.Kind == recording.NoteTask && strings.Contains(noteQuoteText(existing.Quote), task.verb) &&
				(existing.SegmentID == task.command || slices.Contains(existing.FollowingSegments, task.command))
		}) {
			drafts = append(drafts, task.draft)
		}
	}
	return drafts
}

func linkedTeamNoteFollowUp(lines []recording.NoteSourceLine, index int) (recording.GeneratedNoteDraft, bool) {
	if index == 0 {
		return recording.GeneratedNoteDraft{}, false
	}
	previous, current := lines[index-1], lines[index]
	lead := strings.TrimSpace(previous.Text)
	if !(strings.HasSuffix(lead, "，") || strings.HasSuffix(lead, ",")) || !noteQuoteContinues(previous.Evidence, current.Evidence) {
		return recording.GeneratedNoteDraft{}, false
	}
	joined := recording.NoteSourceLine{Evidence: previous.Evidence, Text: previous.Text + current.Text}
	for _, draft := range recording.ExplicitNoteFollowUps(joined, "", nil) {
		if draft.Text != draft.Quote && noteQuoteFragmentCount(lines[index-1:index+1], draft.Quote) == 2 {
			draft.FollowingSegments = []string{current.Evidence.SegmentID}
			return draft, true
		}
	}
	return recording.GeneratedNoteDraft{}, false
}

func appendLinkedTeamFollowUp(drafts []recording.GeneratedNoteDraft, task recording.GeneratedNoteDraft) []recording.GeneratedNoteDraft {
	current := task.FollowingSegments[0]
	quote := noteQuoteText(task.Quote)
	for index, existing := range drafts {
		if existing.Kind != recording.NoteTask || existing.AssigneeID != "" ||
			(existing.SegmentID != current && !slices.Contains(existing.FollowingSegments, current)) {
			continue
		}
		prior := noteQuoteText(existing.Quote)
		if prior != "" && strings.Contains(quote, prior) {
			drafts[index] = task
			return drafts
		}
		if strings.Contains(prior, quote) {
			return drafts
		}
	}
	return append(drafts, task)
}

func mergeLinkedTransfer(drafts []recording.GeneratedNoteDraft, transfer linkedTransfer, lines []recording.NoteSourceLine,
	roster []recording.NoteParticipant, add bool) []recording.GeneratedNoteDraft {
	destination := lines[transfer.lastSource]
	quote := noteQuoteText(transfer.draft.Quote)
	destinationText := noteQuoteText(destination.Text)
	tail := strings.TrimLeftFunc(destination.Text[transfer.destinationEnd:], noteSpaceOrPunctuation)
	containsSource := func(id string) bool {
		return id == transfer.draft.SegmentID || slices.Contains(transfer.draft.FollowingSegments, id)
	}
	replaced := make(map[recording.NoteDraftKey]bool)
	kept := drafts[:0]
	for _, existing := range drafts {
		if existing.Kind != recording.NoteTask || existing.AssigneeID != "" || !containsSource(existing.SegmentID) ||
			slices.ContainsFunc(existing.FollowingSegments, func(id string) bool { return !containsSource(id) }) {
			kept = append(kept, existing)
			continue
		}
		prior := noteQuoteText(existing.Quote)
		if prior != "" && noteQuoteIndex(quote, prior) >= 0 {
			replaced[recording.NewNoteDraftKey(existing.Kind, existing.Text, existing.AssigneeID)] = true
			continue
		}
		if tail != "" && existing.SegmentID == destination.Evidence.SegmentID && len(existing.FollowingSegments) == 0 &&
			prior == destinationText && noteQuoteText(existing.Text) == prior {
			// A whole-turn extract may include a separate statement after the
			// destination. Keep that evidence independently of the transfer.
			existing = recording.DraftSelectedNoteEvidence(tail, "", destination.Evidence, roster)
		}
		kept = append(kept, existing)
	}
	if first := transfer.firstSource; first > 0 && noteQuoteContinues(lines[first-1].Evidence, lines[first].Evidence) {
		// The provider may have repeated exactly the same task against the
		// preceding explanation. Keep the citation that actually orders it.
		previous := lines[first-1].Evidence.SegmentID
		kept = slices.DeleteFunc(kept, func(existing recording.GeneratedNoteDraft) bool {
			return existing.SegmentID == previous && len(existing.FollowingSegments) == 0 &&
				replaced[recording.NewNoteDraftKey(existing.Kind, existing.Text, existing.AssigneeID)]
		})
	}
	if add {
		kept = append(kept, transfer.draft)
	}
	return kept
}

func linkedPlacementTask(lines []recording.NoteSourceLine, index int) (linkedNoteTask, bool) {
	if index == 0 {
		return linkedNoteTask{}, false
	}
	previous, current := lines[index-1], lines[index]
	if !noteEvidenceContinues(previous.Evidence, current.Evidence, noteReferenceGapMS) ||
		recording.TentativeNoteStatement(previous.Text) || recording.TentativeNoteStatement(current.Text) {
		return linkedNoteTask{}, false
	}
	subject := strings.FieldsFunc(previous.Text, breaksNoteClause)
	command := strings.FieldsFunc(current.Text, breaksNoteClause)
	if len(subject) == 0 || len(command) == 0 {
		return linkedNoteTask{}, false
	}
	antecedent, instruction := strings.TrimSpace(subject[len(subject)-1]), strings.TrimSpace(command[0])
	object := placementSubject.FindStringSubmatch(antecedent)
	action := placementCommand.FindStringSubmatch(instruction)
	if len(object) == 0 || len(action) == 0 {
		return linkedNoteTask{}, false
	}
	text := "摆放" + object[1]
	if location := strings.TrimSpace(action[2]); location != "" && action[1] != "摆放" {
		text = "把" + object[1] + action[1] + location
	}
	if utf8.RuneCountInString(text) > recording.MaxNoteTextChars {
		return linkedNoteTask{}, false
	}
	return linkedNoteTask{command: current.Evidence.SegmentID, verb: action[1], draft: recording.GeneratedNoteDraft{
		Kind: recording.NoteTask, Text: text, SegmentID: previous.Evidence.SegmentID,
		Quote: previous.Text + instruction, FollowingSegments: []string{current.Evidence.SegmentID},
	}}, true
}

func linkedTransferTask(lines []recording.NoteSourceLine, index int) (linkedTransfer, bool) {
	line := lines[index]
	lead, body, found := strings.Cut(line.Text, "及时把")
	if !found || recording.TentativeNoteStatement(line.Text) {
		return linkedTransfer{}, false
	}
	start := index
	if strings.TrimSpace(lead) == "" && index > 0 && noteQuoteContinues(lines[index-1].Evidence, line.Evidence) {
		start, lead = index-1, lines[index-1].Text
	}
	roles := strings.FieldsFunc(strings.TrimFunc(lead, noteSpaceOrPunctuation), breaksNoteClause)
	if recording.TentativeNoteStatement(lead) || len(roles) == 0 {
		return linkedTransfer{}, false
	}
	role := strings.TrimSpace(roles[len(roles)-1])
	if !transferRole.MatchString(role) {
		return linkedTransfer{}, false
	}
	beforeRole := lead[:strings.LastIndex(lead, role)]
	quoteStart := 0
	if boundary := strings.LastIndexAny(beforeRole, noteSentenceEnd); boundary >= 0 {
		_, width := utf8.DecodeRuneInString(beforeRole[boundary:])
		quoteStart = boundary + width
	}
	for end := index; end < min(len(lines), start+noteQuoteFragments); end++ {
		if end > index {
			if !noteQuoteContinues(lines[end-1].Evidence, lines[end].Evidence) || recording.TentativeNoteStatement(lines[end].Text) {
				break
			}
			body += lines[end].Text
		}
		text, quoteEnd, ok := directedTransfer(body)
		if !ok {
			continue
		}
		destinationEnd := len(lines[end].Text) - (len(body) - quoteEnd)
		if destinationEnd <= 0 {
			return linkedTransfer{}, false
		}
		draft := recording.GeneratedNoteDraft{Kind: recording.NoteTask, Text: text, SegmentID: lines[start].Evidence.SegmentID}
		for i := start; i <= end; i++ {
			fragment := lines[i].Text
			if i == end {
				fragment = fragment[:destinationEnd]
			}
			if i == start {
				fragment = fragment[quoteStart:]
			}
			draft.Quote += fragment
			if i > start {
				draft.FollowingSegments = append(draft.FollowingSegments, lines[i].Evidence.SegmentID)
			}
		}
		return linkedTransfer{draft: draft, firstSource: start, lastSource: end, destinationEnd: destinationEnd}, true
	}
	return linkedTransfer{}, false
}

func directedTransfer(body string) (text string, quoteEnd int, ok bool) {
	position := transferVerb.FindStringIndex(body)
	if position == nil {
		return "", 0, false
	}
	object := strings.TrimFunc(body[:position[0]], noteSpaceOrPunctuation)
	object = strings.TrimPrefix(object, "这个")
	object = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(object, "呃啊嗯"), "及时的"), "呃啊嗯 ")
	destination, end := firstTransferDestination(body[position[1]:])
	if object == "" || destination == "" || recording.TentativeNoteStatement(object) ||
		strings.Contains(object, "不要") || strings.Contains(object, "不用") || strings.Contains(object, "要不要") {
		return "", 0, false
	}
	verb := body[position[0]:position[1]]
	text = "及时把" + object + verb + destination
	return text, position[1] + end, utf8.RuneCountInString(text) <= recording.MaxNoteTextChars
}

func firstTransferDestination(tail string) (string, int) {
	offset := 0
	for _, clause := range strings.FieldsFunc(tail, breaksNoteClause) {
		offset += strings.Index(tail[offset:], clause) + len(clause)
		destination := strings.TrimSpace(clause)
		for {
			trimmed, removed := cutTransferFiller(destination)
			if !removed {
				break
			}
			destination = strings.TrimSpace(trimmed)
		}
		if destination == "" {
			continue
		}
		for _, cue := range []string{"以便", "便于", "方便", "下一个"} {
			destination, _, _ = strings.Cut(destination, cue)
		}
		for _, prefix := range []string{"不", "没", "或者", "还是", "我们", "你们", "他们", "然后", "可能"} {
			if strings.HasPrefix(destination, prefix) {
				return "", 0
			}
		}
		return strings.TrimSpace(destination), endOfTransferQuote(tail, offset)
	}
	return "", 0
}

func endOfTransferQuote(tail string, end int) int {
	separator, width := utf8.DecodeRuneInString(tail[end:])
	if separator == '，' || separator == ',' {
		after := tail[end+width:]
		purpose := strings.TrimSpace(after)
		if strings.HasPrefix(purpose, "以便") || strings.HasPrefix(purpose, "便于") || strings.HasPrefix(purpose, "方便") {
			boundary := strings.IndexFunc(after, breaksNoteClause)
			if boundary < 0 {
				return len(tail)
			}
			end += width + boundary
			separator, width = utf8.DecodeRuneInString(tail[end:])
		}
	}
	if strings.ContainsRune(noteSentenceEnd, separator) {
		end += width
	}
	return end
}

func cutTransferFiller(text string) (string, bool) {
	for _, filler := range []string{"咱们那个", "咱那个", "现现在那个", "现在那个", "的那个", "那个", "呃", "啊"} {
		if remainder, found := strings.CutPrefix(text, filler); found {
			return remainder, true
		}
	}
	return text, false
}

func breaksNoteClause(r rune) bool       { return strings.ContainsRune("，,。；;！？!?\n", r) }
func noteSpaceOrPunctuation(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }
