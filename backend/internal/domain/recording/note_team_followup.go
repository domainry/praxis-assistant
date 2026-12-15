package recording

import "strings"

func (c noteClause) materialVerb() string {
	switch c {
	case "安排收集", "收集起来":
		return "收集"
	case "整理出来":
		return "整理"
	default:
		return ""
	}
}

func (c noteClause) describesMaterial() bool {
	return fieldText(c).storable(12) && !strings.ContainsAny(string(c), "不没，,？?")
}

func teamNoteFollowUp(sentence string, clauses []noteFollowUpSpan, index int) (action, quote string) {
	span := clauses[index]
	clause := span.text(sentence)
	intro, promise, found := strings.Cut(clause, "我们")
	if !found {
		return "", ""
	}
	intro = teamNoteIntro(intro)
	if intro != "" && !teamNoteMaterial(intro) {
		return "", ""
	}
	promise, _ = cutNotePrefix(promise, "会后", "稍后", "随后", "之后")
	promise, committed := cutNotePrefix(promise, "也会", "会", "将")
	if !committed {
		return "", ""
	}
	verb := noteClause(promise).materialVerb()
	if intro != "" && verb != "" {
		return verb + intro, clause
	}
	if objectAndVerb, fronted := cutNotePrefix(promise, "把"); fronted {
		for _, verb := range []string{"剪辑", "整理", "收集"} {
			object, ending := strings.CutSuffix(objectAndVerb, verb)
			if ending && teamNoteMaterial(object) {
				if index+1 < len(clauses) {
					if approval := teamNoteConfirmation(clauses[index+1].text(sentence)); approval != "" {
						span.end = clauses[index+1].end
						return verb + object + "，" + approval, span.text(sentence)
					}
				}
				return verb + object, clause
			}
		}
		return "", ""
	}
	if index > 0 {
		previous := clauses[index-1]
		if topic := teamNotePreviousMaterial(previous.text(sentence)); topic != "" {
			context := noteFollowUpSpan{start: previous.start, end: span.end}.text(sentence)
			if verb != "" {
				return verb + topic, context
			}
			if recipient, sending := strings.CutPrefix(promise, "发到"); sending && teamNoteDestination(recipient) {
				return "把" + topic + promise, context
			}
		}
	}
	for _, verb := range []string{"发送", "收集", "整理", "剪辑", "发布"} {
		if object, ok := cutNotePrefix(promise, verb); ok && teamNoteMaterial(object) {
			return promise, clause
		}
	}
	return "", ""
}

func teamNoteIntro(text string) string {
	text = strings.TrimSpace(text)
	text, _ = cutNotePrefix(text, "然后", "那")
	text, _ = cutNotePrefix(text, "后边的时候", "后面的话", "会后", "稍后", "随后", "接下来", "之后")
	return text
}

func teamNoteMaterial(object string) bool {
	if !fieldText(object).storable(24) || strings.ContainsAny(object, "，,。！？?!") || strings.Contains(object, "或者") || strings.Contains(object, "是否") {
		return false
	}
	for _, material := range []string{"卡片", "表格", "材料", "资料", "数据", "意见", "反馈", "记录", "名单", "问题", "摘要", "视频", "文件", "建议", "待办"} {
		if strings.HasSuffix(object, material) {
			return true
		}
	}
	return false
}

func teamNotePreviousMaterial(clause string) string {
	clause = teamNoteIntro(clause)
	if teamNoteMaterial(clause) {
		return clause
	}
	if object, found := strings.CutSuffix(clause, "在这里"); found && teamNoteMaterial(object) {
		return object
	}
	if object, description, found := strings.Cut(clause, "都"); found && teamNoteMaterial(object) &&
		noteClause(description).describesMaterial() {
		return object
	}
	return ""
}

func teamNoteDestination(recipient string) bool {
	if !fieldText(recipient).storable(32) || strings.ContainsAny(recipient, "，,。？！?不没哪") {
		return false
	}
	for _, suffix := range []string{"里面去", "里去", "里面", "里"} {
		if shorter, ok := strings.CutSuffix(recipient, suffix); ok {
			recipient = shorter
			break
		}
	}
	return strings.HasSuffix(recipient, "群") || strings.HasSuffix(recipient, "邮箱") || strings.HasSuffix(recipient, "共享目录")
}

func teamNoteConfirmation(clause string) string {
	confirmation, linked := cutNotePrefix(clause, "然后", "并")
	if !linked {
		return ""
	}
	for _, supported := range []string{"给大家确认", "给各位确认", "交给团队确认", "请参会者确认"} {
		if confirmation == supported {
			return confirmation
		}
	}
	return ""
}
