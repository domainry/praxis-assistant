package recording

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSuggestedTitle(t *testing.T) {
	for _, test := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"empty", nil, ""},
		{"greetings", []string{"喂，大家好。", "能听到吗？", "嗯。"}, ""},
		{"topic", []string{"大家好，等一下还有一位同事要来。", "今天我们主要讨论一下客户报价和交付计划。", "下周一确认。"}, "客户报价和交付计划"},
		{"short", []string{"预算复盘。"}, "预算复盘"},
		{"english", []string{"Hi everyone, today we will review the launch plan."}, "the launch plan"},
		{"line breaks", []string{"嗯。新版本\t上线安排\n下一步"}, "新版本 上线安排"},
		{"invalid", []string{"\x00错误", "下周客户拜访安排。"}, "下周客户拜访安排"},
		{"long", []string{strings.Repeat("会", 80)}, strings.Repeat("会", 24) + "…"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var transcript Transcript
			for _, text := range test.lines {
				transcript.Segments = append(transcript.Segments, SpeechSegment{Text: text})
			}
			if got := transcript.SuggestedTitle(); got != test.want || !utf8.ValidString(got) {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}
