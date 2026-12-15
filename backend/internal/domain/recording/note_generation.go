package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	GenerateNoteDrafts     = "recording.generate_note_drafts"
	ProcessNoteDrafts      = "recording.process_note_drafts"
	NoteQueueAudit         = "recorder.note_generation_requested"
	NoteGeneratedAudit     = "recorder.note_generation_finished"
	NoteQueueRevision      = "5"
	NoteGenerationRevision = "10"

	FieldNoteGenerationTemplate    = "note_generation_template"
	FieldNoteGenerationStatus      = "note_generation_status"
	FieldNoteGenerationAttempt     = "note_generation_attempt"
	FieldNoteGenerationRequestedAt = "note_generation_requested_at"
	FieldNoteGenerationCount       = "note_generation_count"
	FieldNoteGenerationModelKey    = "note_generation_model_key"
	FieldNoteGenerationFailure     = "note_generation_failure"
	FieldNoteGenerationNextBatch   = "note_generation_next_batch"
	FieldNoteGenerationWorker      = "note_generation_worker"
	NoteCheckpointObject           = "note_generation_checkpoint"
	FieldNoteCheckpointPayload     = "checkpoint_payload"
	FieldNoteCheckpointContacts    = "contact_refs"
	FieldDraftOrigin               = "draft_origin"
	FieldDraftModel                = "draft_model"
	FieldDraftGenerationAttempt    = "generation_attempt"
	NoteModelDraft                 = "model"
	FieldNoteRunAttempt            = "attempt"
	FieldNoteDraftCount            = "count"
	FieldNoteCompletedBatches      = "completed_batches"
	FieldNoteRunModelKey           = "model_key"
	NoteGenerationIdle             = "idle"

	CodeNoteGenerationUnavailable  = "recorder.note_model_unavailable"
	CodeNoteGenerationBusy         = "recorder.note_model_busy"
	CodeNoteGenerationAccessDenied = "recorder.note_model_access_denied"
	CodeNoteGenerationTimeout      = "recorder.note_model_timeout"
	CodeNoteGenerationInvalid      = "recorder.note_model_response_invalid"
	CodeNoteGenerationBudget       = "recorder.note_generation_budget"
	CodeNoteGenerationNoSpeech     = "recorder.note_generation_no_speech"
	CodeNoteGenerationExpired      = "recorder.note_generation_expired"
	CodeNoteGenerationModelChanged = "recorder.note_generation_model_changed"

	MaxNoteTranscriptBytes  = 768 << 10
	MaxNoteModelDrafts      = 256
	MaxNoteGenerationWaitMS = 20 * 60 * 1000
)

var ErrNoteModelUnavailable = errors.New("笔记草稿生成服务尚未配置。")

type NoteGenerationRequest struct {
	ExpectedAttempt int64  `json:"expected_attempt"`
	Confirmed       bool   `json:"confirmed"`
	Resume          bool   `json:"resume,omitempty"`
	Template        string `json:"template,omitempty"`
}

type QueueNoteGenerationRequest struct {
	RecordingID string                `json:"recording_id"`
	Generation  NoteGenerationRequest `json:"generation"`
}

type NoteGenerationJob struct {
	Attempt  int64  `json:"attempt"`
	Batch    int64  `json:"batch"`
	Template string `json:"template,omitempty"`
}

func NormalizeNoteTemplate(template string) string {
	switch strings.TrimSpace(strings.ToLower(template)) {
	case "general", "memo", "conversation", "lecture", "minutes", "sales", "one_on_one", "interview":
		return strings.TrimSpace(strings.ToLower(template))
	default:
		return "general"
	}
}

func NoteTemplateGuidance(template string) string {
	switch NormalizeNoteTemplate(template) {
	case "conversation":
		return "访谈记录。围绕关键问题整理受访者的观点、经历和例证，区分提问与回答。"
	case "lecture":
		return "学习笔记。按主题提炼知识点、方法、步骤与实例，保留原话中的条件和限制。"
	case "minutes":
		return "会议纪要。整理明确的议题、结论、未决问题和有原话支持的行动分工。"
	case "sales":
		return "客户拜访。优先提取客户核心需求、价格/交付/SLA承诺、异议风险和下一步跟进动作；证据不足时宁缺毋滥。"
	case "one_on_one":
		return "1-on-1。优先提取个人目标进展、当前阻塞与需要的支持、双方反馈和明确跟进项。"
	case "interview":
		return "面试评估。优先提取有原话依据的候选人能力亮点、风险顾虑和评估结论，不编造未提及的评价。"
	case "memo":
		return "个人备忘。优先提取个人关键想法、要点结论和明确需要自己执行的行动项。"
	default:
		return "根据录音内容整理核心信息和重要细节。单人叙述保留想法与经历，多人对话区分各方观点。没有明确决定或待办时只整理内容要点。"
	}
}

type NoteGenerationState struct {
	Template    string `json:"-"`
	Status      string `json:"status"`
	Attempt     int64  `json:"attempt"`
	Count       int64  `json:"count"`
	FailureCode string `json:"failure_code,omitempty"`
	ModelKey    string `json:"model_key,omitempty"`
	// RequestedAt is the time the current batch was queued.
	RequestedAt int64  `json:"-"`
	NextBatch   int64  `json:"completed_batches"`
	Worker      string `json:"-"`
}

func (state NoteGenerationState) Expired(now int64) bool {
	return state.Status == string(Queued) && (state.RequestedAt == 0 || now-state.RequestedAt >= MaxNoteGenerationWaitMS)
}

func (state NoteGenerationState) CanResume(worker string, now int64) bool {
	if state.Status == string(Failed) {
		return state.NextBatch > 0
	}
	if state.Status != string(Queued) {
		return false
	}
	return workerID(state.Worker).replacedBy(worker) || (state.NextBatch > 0 && state.Expired(now))
}

type NoteSourceLine struct {
	Evidence NoteEvidence
	Text     string
}

type NoteParticipant struct {
	ID, Name string
}

type NoteTranscriptInput struct {
	Lines        []NoteSourceLine
	Participants []NoteParticipant
}

func (input NoteTranscriptInput) Fingerprint() string {
	data, _ := json.Marshal(input)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

type GeneratedNoteDraft struct {
	Kind                               NoteKind
	Text, SegmentID, AssigneeID, Quote string
	FollowingSegments                  []string
}

func (entry GeneratedNoteDraft) hasValidAssignee(known bool) bool {
	return entry.AssigneeID == "" || (entry.Kind == NoteTask && known)
}

type GeneratedNoteDrafts struct {
	Model   string
	Entries []GeneratedNoteDraft
}

type GeneratedNoteBatch struct {
	GeneratedNoteDrafts
	ModelKey string
	Total    int64
}

type NoteGenerationProgress struct {
	Fingerprint string
	ModelKey    string
	Model       string
	Drafts      []BoundNoteDraft
}

func (input NoteTranscriptInput) ContactIDs() []string {
	var contacts []string
	seen := make(map[string]bool)
	for _, line := range input.Lines {
		if id := line.Evidence.ContactID; id != "" && !seen[id] {
			seen[id] = true
			contacts = append(contacts, id)
		}
	}
	return contacts
}

func (progress *NoteGenerationProgress) Add(input NoteTranscriptInput, batch GeneratedNoteBatch) error {
	drafts, err := input.BindDrafts(batch.GeneratedNoteDrafts)
	if err != nil {
		return err
	}
	capacity := min(MaxNoteModelDrafts, len(progress.Drafts)+len(drafts))
	seen := make(map[NoteDraftKey]bool, capacity)
	merged := make([]BoundNoteDraft, 0, capacity)
	for _, entries := range [][]BoundNoteDraft{progress.Drafts, drafts} {
		for _, draft := range entries {
			key := draft.Key()
			if seen[key] {
				continue
			}
			if len(merged) == MaxNoteModelDrafts {
				return &NoteGenerationFailure{Code: CodeNoteGenerationBudget}
			}
			seen[key] = true
			merged = append(merged, draft)
		}
	}
	progress.Model, progress.ModelKey = batch.Model, batch.ModelKey
	progress.Drafts = merged
	return nil
}

type BoundNoteDraft struct {
	Input    NoteDraftInput
	Evidence NoteEvidence
}

func (draft BoundNoteDraft) Key() NoteDraftKey {
	return NewNoteDraftKey(draft.Input.Kind, draft.Input.Text, draft.Input.AssigneeID)
}

type NoteGenerationFailure struct {
	Code      string
	Temporary bool
}

func (e *NoteGenerationFailure) Error() string { return e.Code }

func NoteGenerationMessage(code string) string {
	switch code {
	case CodeNoteGenerationUnavailable:
		return "暂时无法连接录音整理模型服务。"
	case CodeNoteGenerationBusy:
		return "录音整理模型服务正在限流，请稍后重试。"
	case CodeNoteGenerationAccessDenied:
		return "录音整理模型服务拒绝访问，请联系管理员检查模型配置。"
	case CodeNoteGenerationTimeout:
		return "录音整理模型服务响应超时，请稍后重试。"
	case CodeNoteGenerationInvalid:
		return "模型返回的草稿格式或来源无效。"
	case CodeNoteGenerationBudget:
		return "这条转录超出单次生成容量。"
	case CodeNoteGenerationNoSpeech:
		return "这条录音没有可用于生成的转录。"
	case CodeNoteGenerationExpired:
		return "生成等待时间已超过上限，可以重新提交。"
	case CodeNoteGenerationModelChanged:
		return "生成期间模型配置已变化，请重新生成。"
	case CodeNoteSource:
		return "生成期间转录或说话人已变化，请重新生成。"
	default:
		return "生成笔记草稿失败。"
	}
}

type NoteDraftKey struct {
	Kind             NoteKind
	Text, AssigneeID string
}

func NewNoteDraftKey(kind NoteKind, text, assigneeID string) NoteDraftKey {
	text = strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	return NoteDraftKey{Kind: kind, Text: strings.ToLower(strings.Join(strings.Fields(text), " ")), AssigneeID: assigneeID}
}

// ExplicitOwnerlessTask recognizes a direct instruction followed by an
// explicit unassigned status. Both clauses must come from the same speaker.
func ExplicitOwnerlessTask(text string) (string, bool) {
	action, status, ok := strings.Cut(strings.ReplaceAll(text, ",", "，"), "，")
	if !ok || strings.Contains(status, "，") {
		return "", false
	}
	trim := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }
	status = strings.TrimFunc(status, trim)
	status = strings.TrimPrefix(status, "这项")
	status = strings.TrimPrefix(status, "暂时")
	switch status {
	case "还没人负责", "还没有人负责", "没人负责", "没有人负责", "负责人待定", "尚未指定负责人", "尚未确定负责人":
	default:
		return "", false
	}
	if strings.ContainsAny(action, "?？") {
		return "", false
	}
	return directNoteAction(strings.TrimPrefix(strings.TrimFunc(action, trim), "请"))
}

type noteClause string

func (c noteClause) startsWithAny(prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(string(c), prefix) {
			return true
		}
	}
	return false
}

func (c noteClause) pendingActionObject() bool {
	return c != "" && !c.startsWithAny("了", "过", "已完成", "不需要", "待决定")
}

func (c noteClause) tentative() bool {
	return noteConditional(string(c)) || TentativeNoteStatement(string(c))
}

func (c noteClause) statesDecision() bool {
	return c != "" && !c.startsWithAny("过", "是否")
}

func (c noteClause) isSingleStatement() bool {
	return !strings.ContainsAny(string(c), "，,。；;！!：:\n") &&
		!strings.HasSuffix(string(c), "吗") && !strings.HasSuffix(string(c), "么")
}

func (c noteClause) canReportCheck(text, preceding string) bool {
	return !strings.ContainsAny(text, "?？") && c.isSingleStatement() &&
		!noteConditional(preceding) && fieldText(c).storable(MaxNoteTextChars)
}

func (c noteClause) suggestsAction() bool {
	return strings.Contains(string(c), "建议") || strings.Contains(string(c), "考虑")
}

func (c noteClause) definiteAction() bool {
	return c != "" && !strings.ContainsAny(string(c), "不没非否") && !c.suggestsAction()
}

func (c noteClause) positiveClaim() bool {
	return c != "" && !c.startsWithAny("不", "没", "别") && c != "not" && !c.startsWithAny("not ")
}

func directNoteAction(action string, additionalVerbs ...string) (string, bool) {
	verbs := []string{"检查", "核对", "复测", "验证", "整理", "更新", "补充", "提交", "准备", "修复"}
	for _, verb := range append(verbs, additionalVerbs...) {
		if rest, found := strings.CutPrefix(action, verb); found && noteClause(rest).pendingActionObject() {
			return action, true
		}
	}
	return "", false
}

func postNoteAction(clause string) (personal, ok bool) {
	clause, _ = cutNotePrefix(strings.TrimSpace(clause), "这个")
	action, found := strings.CutPrefix(clause, "会后")
	if !found {
		return false, false
	}
	action = strings.TrimLeftFunc(action, func(r rune) bool {
		return unicode.IsSpace(r) || r == '，' || r == ','
	})
	collective := strings.HasPrefix(action, "我们")
	action, found = cutNotePrefix(action, "我们", "我")
	if !found {
		return false, false
	}
	action, committed := cutNotePrefix(action, "还要", "会", "将", "要")
	action, _ = cutNotePrefix(action, "单独", "一起", "统一")
	action, _ = cutNotePrefix(action, "再", "先")
	if _, direct := directNoteAction(action, "联系", "上报", "发送", "回复", "培训", "通知", "汇总", "跟进"); direct {
		return !collective, true
	}
	// A concrete promise may name the person being contacted before the verb.
	// The contact is the recipient, while the speaker owns the action.
	if recipientAndAction, found := cutNotePrefix(action, "和", "跟"); committed && found {
		recipient, contact := strings.CutSuffix(recipientAndAction, "联系")
		if contact && recipient != "" && !strings.ContainsAny(recipient, "不没，,") {
			return !collective, true
		}
	}
	return false, false
}

func personalNoteFollowUp(clause string) bool {
	clause, _ = cutNotePrefix(clause, "未来", "后续", "稍后", "接下来")
	action, committed := cutNotePrefix(clause, "我也会", "我会", "我将")
	if !committed {
		return false
	}
	action, _ = cutNotePrefix(action, "再", "先")
	if rest, found := strings.CutPrefix(action, "把"); found {
		object, collecting := strings.CutSuffix(rest, "收集起来")
		return collecting && strings.TrimSpace(object) != "" && !strings.ContainsAny(object, "不没，,")
	}
	if rest, found := cutNotePrefix(action, "跟", "和"); found {
		recipient, consulting := strings.CutSuffix(rest, "商量")
		return consulting && strings.TrimSpace(recipient) != "" && !strings.ContainsAny(recipient, "不没，,")
	}
	return false
}

type noteFollowUpSpan struct{ start, end int }

func (span noteFollowUpSpan) text(sentence string) string {
	return strings.TrimFunc(sentence[span.start:span.end], func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
}

func noteFollowUpClauses(sentence string) []noteFollowUpSpan {
	var clauses []noteFollowUpSpan
	start := 0
	for index, separator := range sentence {
		if separator != '，' && separator != ',' {
			continue
		}
		part := sentence[start:index]
		if cue, _ := cutNotePrefix(strings.TrimSpace(part), "这个"); cue == "会后" {
			continue
		}
		clauses = append(clauses, noteFollowUpSpan{start: start, end: index})
		start = index + utf8.RuneLen(separator)
	}
	return append(clauses, noteFollowUpSpan{start: start, end: len(sentence)})
}

func explicitGroupInstruction(clause string) bool {
	for {
		cleaned, found := cutNotePrefix(clause, "还有就是", "连那个", "当然", "那个")
		if !found {
			break
		}
		clause = cleaned
	}
	if _, addressed := cutNotePrefix(clause, "你们", "各个部门", "各部门", "各位"); !addressed {
		return false
	}
	for _, cue := range []string{"一定要", "务必", "必须"} {
		if subject, action, found := strings.Cut(clause, cue); found {
			subject = strings.TrimSpace(subject)
			for _, negation := range []string{"不", "不是", "不见得", "并非"} {
				if strings.HasSuffix(subject, negation) {
					return false
				}
			}
			_, ok := directNoteAction(strings.TrimSpace(action), "培训", "巡查", "联系", "汇总", "回复", "上报")
			return ok
		}
	}
	return false
}

// ExplicitNoteFollowUps keeps literal commitments and direct group
// instructions available even when the provider omits them from its drafts.
func ExplicitNoteFollowUps(line NoteSourceLine, preceding string, participants []NoteParticipant) []GeneratedNoteDraft {
	var result []GeneratedNoteDraft
	for index, remaining := 0, line.Text; remaining != ""; index++ {
		end := len(remaining)
		if offset := strings.IndexAny(remaining, "。！？!?；;\n"); offset >= 0 {
			_, width := utf8.DecodeRuneInString(remaining[offset:])
			end = offset + width
		}
		sentence := strings.TrimSpace(remaining[:end])
		remaining = remaining[end:]
		if noteClause(sentence).tentative() || (index == 0 && noteClause(preceding).tentative()) {
			continue
		}
		blocked := false
		for _, cue := range []string{"建议", "希望", "考虑", "可以", "要不", "可能", "是否", "未必", "不用", "不需要", "不必", "没必要"} {
			if strings.Contains(sentence, cue) {
				blocked = true
				break
			}
		}
		if strings.HasSuffix(strings.TrimSpace(sentence), "吗") || strings.HasSuffix(strings.TrimSpace(sentence), "么") {
			continue
		}
		clauses := noteFollowUpClauses(sentence)
		for part, span := range clauses {
			clause := span.text(sentence)
			personal := personalNoteFollowUp(clause)
			text, quote, followUp := clause, clause, personal
			if !followUp && !blocked {
				personal, followUp = postNoteAction(clause)
				followUp = followUp || explicitGroupInstruction(clause)
			}
			if !followUp {
				text, quote = teamNoteFollowUp(sentence, clauses, part)
			}
			if text == "" || !fieldText(text).storable(MaxNoteTextChars) || !fieldText(quote).storable(MaxNoteTextChars) {
				continue
			}
			draft := GeneratedNoteDraft{Kind: NoteTask, Text: text, Quote: quote, SegmentID: line.Evidence.SegmentID}
			if personal {
				for _, participant := range participants {
					if participant.ID == line.Evidence.ContactID {
						draft.AssigneeID = participant.ID
						break
					}
				}
			}
			result = append(result, draft)
		}
	}
	return result
}

func TentativeNoteStatement(text string) bool {
	if strings.ContainsAny(text, "?？") {
		return true
	}
	text = noteStatementOpening(text)
	opening := text
	if index := strings.IndexAny(text, "，,"); index >= 0 {
		opening = text[:index]
	}
	if noteConditional(opening) {
		return true
	}
	if _, proposal := cutNotePrefix(text, "我建议", "我们建议", "我的建议是", "我提议", "建议", "希望", "我希望", "我们希望"); proposal {
		return true
	}
	for _, pending := range []string{"还没决定", "还没有决定", "尚未决定", "尚未确定", "并未决定", "没有定下来"} {
		if strings.Contains(text, pending) {
			return true
		}
	}
	return false
}

func noteStatementOpening(text string) string {
	for {
		text = strings.TrimLeftFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
		remaining, hesitation := cutNotePrefix(text, "呃", "嗯", "啊")
		if !hesitation {
			return text
		}
		text = remaining
	}
}

// DraftSelectedNoteEvidence keeps a selected excerpt reviewable. Only a
// literal instruction, commitment or decision can upgrade its category.
func DraftSelectedNoteEvidence(text, preceding string, source NoteEvidence, participants []NoteParticipant) GeneratedNoteDraft {
	draft := GeneratedNoteDraft{Kind: NoteDiscussion, SegmentID: source.SegmentID, Text: text, Quote: text}
	if TentativeNoteStatement(text) || noteConditional(text) || noteConditional(preceding) {
		return draft
	}
	if assigned, ok := ExplicitAssignedTask(text, participants); ok {
		assigned.SegmentID = source.SegmentID
		return assigned
	}
	if task, ok := ExplicitOwnerlessTask(text); ok {
		draft.Kind, draft.Text = NoteTask, task
		return draft
	}
	if task, ok := ExplicitOutstandingTask(text, preceding); ok {
		draft.Kind, draft.Text = NoteTask, task
		return draft
	}
	clause := strings.TrimRightFunc(noteStatementOpening(text), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	if body, ok := cutNotePrefix(clause, "这次会议决定", "这次会议确定", "会议决定", "会议确定", "我们决定", "我们一致同意"); ok &&
		noteClause(body).statesDecision() {
		draft.Kind = NoteDecision
		return draft
	}
	if body, ok := cutNotePrefix(clause, "请", "待办是", "任务是"); ok {
		if task, found := directNoteAction(strings.TrimSpace(body)); found {
			draft.Kind, draft.Text = NoteTask, task
			return draft
		}
	}
	names := make(map[string]int, len(participants))
	for _, person := range participants {
		names[strings.ToLower(strings.TrimSpace(person.Name))]++
	}
	var assignee string
	for _, person := range participants {
		if noteAssigneeEvidence(source, text, person, names[strings.ToLower(strings.TrimSpace(person.Name))] == 1) {
			if assignee != "" {
				return draft
			}
			assignee = person.ID
		}
	}
	if assignee != "" {
		draft.Kind, draft.AssigneeID = NoteTask, assignee
	} else if body, commitment := cutNotePrefix(clause, "我来", "我会", "我负责", "我将"); commitment {
		if _, action := directNoteAction(body, "联系", "回复", "通知", "发送", "跟进"); action {
			draft.Kind = NoteTask
		}
	}
	return draft
}

// ExplicitOutstandingTask preserves a literal requirement from a single
// declarative clause and leaves the assignee unset.
func ExplicitOutstandingTask(text, preceding string) (string, bool) {
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, "?？") || strings.HasSuffix(text, "，") || strings.HasSuffix(text, ",") {
		return "", false
	}
	clause := strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	if clause == "" || !noteClause(clause).isSingleStatement() || !fieldText(clause).storable(MaxNoteTextChars) {
		return "", false
	}
	if noteConditional(clause) || noteConditional(preceding) {
		return "", false
	}
	for _, qualifier := range []string{"是否需要", "可能", "或许", "建议", "考虑", "不确定", "以为", "原本", "已经", "并不", "不用", "无需", "不再", "不需要", "未必", "没有必要"} {
		if strings.Contains(clause, qualifier) {
			return "", false
		}
	}
	for _, cue := range []string{"还需要", "仍需要", "尚需要", "还需", "仍需", "尚需"} {
		subject, action, ok := strings.Cut(clause, cue)
		if !ok {
			continue
		}
		subject, action = strings.TrimSpace(subject), strings.TrimSpace(action)
		if action == "" || strings.Contains(subject, "是否") || noteClause(action).startsWithAny("不", "没") {
			return "", false
		}
		for _, verb := range []string{"复测", "补测", "检查", "核对", "验证", "测试", "修复", "整理", "更新", "补充", "提交", "准备"} {
			if object, found := strings.CutPrefix(action, verb); found {
				switch object {
				case "结果", "报告", "数据", "计划", "环境", "工具":
					continue
				case "", "一下":
					if subject == "" {
						continue
					}
				}
				return clause, true
			}
			if strings.HasSuffix(action, verb) {
				return clause, true
			}
		}
		return "", false
	}
	return "", false
}

// ExplicitCompletedNoteCheck keeps a speaker's report of a check in their
// own words, including the distinction between performing it and passing it.
func ExplicitCompletedNoteCheck(text, preceding string) (string, bool) {
	clause := strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	if !noteClause(clause).canReportCheck(text, preceding) {
		return "", false
	}

	dates := []string{"昨天", "今天", "昨晚", "今早", "刚才", "刚刚", "上周", "本周"}
	body, _ := cutNotePrefix(clause, dates...)
	body, _ = cutNotePrefix(body, "我们", "我")
	body, _ = cutNotePrefix(body, dates...)
	body, completed := cutNotePrefix(body, "已经", "已")
	body, check := cutNotePrefix(body, "复测", "验证", "测试", "核对", "检查")
	for _, noun := range []string{"过程", "过去", "过期"} {
		if strings.HasPrefix(body, noun) && !completed {
			return "", false
		}
	}
	object, past := cutNotePrefix(body, "了", "过")
	switch object {
	case "", "一下", "一遍", "这个", "那个", "这项", "那项":
		return "", false
	}
	return clause, check && (completed || past)
}

func cutNotePrefix(text string, prefixes ...string) (string, bool) {
	for _, prefix := range prefixes {
		if rest, ok := strings.CutPrefix(text, prefix); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return text, false
}

func noteConditional(text string) bool {
	for _, qualifier := range []string{"如果", "假如", "假设", "要是", "除非", "前提是", "视情况", "取决于"} {
		if strings.Contains(text, qualifier) {
			return true
		}
	}
	return false
}

// ExplicitAssignedTask recovers a single literal assignment from a turn.
// Questions, ambiguous names and turns with several assignments need review.
func ExplicitAssignedTask(text string, participants []NoteParticipant) (GeneratedNoteDraft, bool) {
	if strings.ContainsAny(text, "?？") {
		return GeneratedNoteDraft{}, false
	}
	names := make(map[string]int, len(participants))
	for _, participant := range participants {
		names[strings.TrimSpace(participant.Name)]++
	}
	var task GeneratedNoteDraft
	for _, sentence := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("。！？!?；;\n", r) }) {
		quote := strings.TrimSpace(sentence)
		if index := strings.IndexAny(quote, "：:"); index >= 0 {
			switch strings.TrimSpace(quote[:index]) {
			case "确认", "最后确认", "结束前确认", "会议结束前确认", "再次确认":
				quote = strings.TrimLeftFunc(quote[index:], func(r rune) bool { return r == '：' || r == ':' || unicode.IsSpace(r) })
			}
		}
		for _, participant := range participants {
			name := strings.TrimSpace(participant.Name)
			if name == "" || names[name] != 1 {
				continue
			}
			prefixes := []string{name + "负责", "由" + name + "负责", "请" + name + "负责", name + "，请你负责", name + ",请你负责"}
			for _, prefix := range prefixes {
				action, found := strings.CutPrefix(quote, prefix)
				if !found {
					continue
				}
				action = strings.TrimLeftFunc(action, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '，' })
				first, _ := utf8.DecodeRuneInString(action)
				if action == "" || strings.ContainsRune("不没别过了的", first) || !fieldText(action).storable(MaxNoteTextChars) {
					continue
				}
				if task.Text != "" {
					return GeneratedNoteDraft{}, false
				}
				task = GeneratedNoteDraft{Kind: NoteTask, Text: action, AssigneeID: participant.ID, Quote: quote}
			}
		}
	}
	return task, task.Text != ""
}

func noteAssigneeEvidence(source NoteEvidence, quote string, participant NoteParticipant, unambiguousName bool) bool {
	if strings.ContainsAny(quote, "?？") {
		return false
	}
	compact := func(value string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || unicode.IsPunct(r) {
				return -1
			}
			return unicode.ToLower(r)
		}, value)
	}
	chinese := compact(quote)
	english := strings.ToLower(strings.Join(strings.Fields(quote), " "))
	for _, acknowledgment := range []string{"收到", "好的", "没问题", "好"} {
		if rest, ok := strings.CutPrefix(chinese, acknowledgment); ok {
			chinese = rest
			break
		}
	}
	for _, acknowledgment := range []string{"okay, ", "ok, "} {
		if rest, ok := strings.CutPrefix(english, acknowledgment); ok {
			english = rest
			break
		}
	}
	if name := compact(participant.Name); unambiguousName && name != "" {
		for _, assignment := range []string{"请" + name, name + "请你", "交给" + name, "由" + name + "负责", name + "负责"} {
			if positiveNoteCommitment(chinese, assignment) {
				return true
			}
		}
		name = strings.ToLower(strings.Join(strings.Fields(participant.Name), " "))
		if positiveNoteCommitment(english, "please "+name+" ") || positiveNoteCommitment(english, name+", please ") {
			return true
		}
	}
	if source.ContactID == participant.ID {
		if personalNoteFollowUp(quote) {
			return true
		}
		if personal, action := postNoteAction(quote); personal && action {
			return true
		}
		for _, commitment := range []string{"我来", "我会", "我负责", "我将", "由我"} {
			if positiveNoteCommitment(chinese, commitment) {
				return true
			}
		}
		// A speaker can put the action before the commitment, for example
		// “测试清单由我整理”. Exclude phrases that negate or merely suggest it.
		return noteClause(chinese).hasFrontedCommitment() || noteClause(english).promisesInEnglish()
	}
	return false
}

func (c noteClause) hasFrontedCommitment() bool {
	quote := string(c)
	action, _, found := strings.Cut(quote, "由我")
	return found && noteClause(action).definiteAction() && positiveNoteCommitment(quote[len(action):], "由我")
}

func (c noteClause) promisesInEnglish() bool {
	return positiveNoteCommitment(string(c), "i will ") || positiveNoteCommitment(string(c), "i'll ") ||
		positiveNoteCommitment(string(c), "i’ll ")
}

func positiveNoteCommitment(quote, cue string) bool {
	claim, found := strings.CutPrefix(quote, cue)
	return found && noteClause(claim).positiveClaim()
}

func (input NoteTranscriptInput) BindDrafts(result GeneratedNoteDrafts) ([]BoundNoteDraft, error) {
	invalid := &NoteGenerationFailure{Code: CodeNoteGenerationInvalid}
	if !ValidateName(result.Model, 120) || len(result.Entries) > MaxNoteModelDrafts {
		return nil, invalid
	}
	segments := make(map[string]NoteEvidence, len(input.Lines))
	for _, line := range input.Lines {
		segments[line.Evidence.SegmentID] = line.Evidence
	}
	participants := make(map[string]NoteParticipant, len(input.Participants))
	names := make(map[string]int, len(input.Participants))
	for _, participant := range input.Participants {
		participants[participant.ID] = participant
		names[strings.ToLower(strings.TrimSpace(participant.Name))]++
	}
	seen := make(map[NoteDraftKey]bool, len(result.Entries))
	drafts := make([]BoundNoteDraft, 0, len(result.Entries))
	for _, entry := range result.Entries {
		source, ok := segments[entry.SegmentID]
		participant, known := participants[entry.AssigneeID]
		if !ok || !entry.hasValidAssignee(known) {
			return nil, invalid
		}
		if len(entry.FollowingSegments) >= MaxNoteCitationFragments {
			return nil, invalid
		}
		end := source.EndMS
		for _, id := range entry.FollowingSegments {
			part, found := segments[id]
			if !found || !part.follows(end) || !part.sameSpeaker(source) {
				return nil, invalid
			}
			source.Following = append(source.Following, part.fragment())
			end = part.EndMS
		}
		if entry.AssigneeID != "" && !noteAssigneeEvidence(source, entry.Quote, participant,
			names[strings.ToLower(strings.TrimSpace(participant.Name))] == 1) {
			entry.AssigneeID = ""
		}
		draft := NoteDraftInput{
			Kind: entry.Kind, SegmentID: entry.SegmentID, ExpectedSHA: source.TextSHA,
			Text: entry.Text, AssigneeID: entry.AssigneeID, ExpectedSpeaker: source.Speaker, ExpectedContact: source.ContactID,
		}
		if err := draft.Prepare(); err != nil {
			return nil, invalid
		}
		key := NewNoteDraftKey(entry.Kind, draft.Text, draft.AssigneeID)
		if !seen[key] {
			drafts = append(drafts, BoundNoteDraft{Input: draft, Evidence: source})
			seen[key] = true
		}
	}
	return drafts, nil
}
