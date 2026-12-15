package recording

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	titleGreeting = regexp.MustCompile(`(?i)^(?:(?:大家好|各位好|早上好|下午好|晚上好|你好|喂|嗯+|呃+|好[的了]?|那个|hello everyone|hi everyone)[ ，,。！!、]*)+`)
	titleTopic    = regexp.MustCompile(`(?i)^(?:今天|这次|本次|现在)?(?:我们|咱们)?(?:主要|重点|先)?(?:来)?(?:讨论|聊聊|聊|谈谈|说说|讲讲|介绍|梳理|确认一下|复盘一下|分享)(?:一下|的是)?[ ：:，,]*(?:关于)?|^(?:今天|本次|这次)?(?:会议|开会)?(?:的)?(?:主题|议题)(?:是|为|就是)?[ ：:]*|^(?:today we(?:'ll| will)? (?:discuss|review)|let's talk about) +`)
)

// SuggestedTitle extracts a topic from the final transcript without sending
// recording content to another service. Prefer an announced topic to small talk.
func (t Transcript) SuggestedTitle() string {
	var best string
	bestScore := 0
	for _, segment := range t.Segments[:min(len(t.Segments), 32)] {
		for _, line := range strings.FieldsFunc(segment.Text, titleBoundary) {
			text := strings.Join(strings.Fields(line), " ")
			text = titleGreeting.ReplaceAllString(text, "")
			subject := titleTopic.ReplaceAllString(text, "")
			subject = strings.Trim(subject, " 、，,：:。.…")
			score := titleScore(subject)
			if score == 0 {
				continue
			}
			if subject != text {
				return shortenTitle(subject)
			}
			if score > bestScore {
				best, bestScore = subject, score
			}
		}
	}
	return shortenTitle(best)
}

func titleBoundary(r rune) bool {
	return strings.ContainsRune("。！？!?；;，,\n", r)
}

func titleScore(text string) int {
	switch strings.ToLower(text) {
	case "能听见吗", "能听到吗", "听得到吗", "可以听到吗", "谢谢大家", "我们开始吧", "谢谢", "再见", "hello", "okay", "thank you":
		return 0
	}
	if !ValidateName(text, MaxTranscriptTextLength) {
		return 0
	}
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 2 {
		return 0
	}
	return min(letters, 8)
}

func shortenTitle(text string) string {
	const limit = 24
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	cut := limit
	for i := limit; i >= limit/2; i-- {
		if unicode.IsSpace(runes[i]) {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}
