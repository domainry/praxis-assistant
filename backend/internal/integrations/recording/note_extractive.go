package recording

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

const maxNoteEvidencePicks = 2

type noteEvidenceSection struct {
	Name  string `json:"name"`
	First int    `json:"first_ref"`
	Last  int    `json:"last_ref"`
}

type extractiveNoteResult struct {
	Picks map[string][]int `json:"picks"`
}

func extractiveNoteLines(chunk []recording.NoteSourceLine, refs map[string]int) []noteModelLine {
	lines := make([]noteModelLine, 0, len(chunk))
	for index, line := range chunk {
		appendSentence := func(sentence string) {
			remaining := []rune(strings.TrimSpace(sentence))
			for len(remaining) > 0 {
				end := min(len(remaining), recording.MaxNoteTextChars)
				text := strings.TrimSpace(string(remaining[:end]))
				remaining = remaining[end:]
				if strings.IndexFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
					continue
				}
				switch noteQuoteText(text) {
				case "大家好", "谢谢", "谢谢大家", "感谢大家", "好谢谢大家":
					continue
				}
				lines = append(lines, noteModelLine{
					Reference: len(lines) + 1, Speaker: refs[line.Evidence.ContactID], Text: text, start: index,
				})
			}
		}
		start := 0
		for offset, ch := range line.Text {
			if strings.ContainsRune("。！？；!?;\r\n", ch) {
				end := offset + utf8.RuneLen(ch)
				appendSentence(line.Text[start:end])
				start = end
			}
		}
		appendSentence(line.Text[start:])
	}
	return lines
}

func noteEvidenceSections(lines []noteModelLine) []noteEvidenceSection {
	if len(lines) == 0 {
		return nil
	}
	starts := []int{0}
	for index := 1; index < len(lines); index++ {
		if lines[index].start != lines[index-1].start {
			starts = append(starts, index)
		}
	}
	turns, count := len(starts), min(3, len(starts))
	starts = append(starts, len(lines))
	sections := make([]noteEvidenceSection, 0, count)
	for index := range count {
		sections = append(sections, noteEvidenceSection{
			Name: strconv.Itoa(index + 1), First: starts[index*turns/count] + 1, Last: starts[(index+1)*turns/count],
		})
	}
	return sections
}

func extractiveNoteFormat(sections []noteEvidenceSection) noteModelResponseFormat {
	format := noteModelResponseFormat{Type: "json_schema"}
	format.JSONSchema.Name, format.JSONSchema.Strict = "note_evidence", true
	names := make([]string, 0, len(sections))
	for _, section := range sections {
		names = append(names, section.Name)
	}
	choices := make([]map[string]any, 0, len(sections))
	for _, required := range sections {
		groups := make(map[string]any, len(sections))
		for _, section := range sections {
			items := map[string]any{
				"type": "array", "maxItems": maxNoteEvidencePicks,
				"items": map[string]any{"type": "integer", "minimum": section.First, "maximum": section.Last},
			}
			if section.Name == required.Name {
				items["minItems"] = 1
			}
			groups[section.Name] = items
		}
		choices = append(choices, map[string]any{
			"type": "object", "properties": groups, "required": names, "additionalProperties": false,
		})
	}
	format.JSONSchema.Schema = map[string]any{
		"type": "object", "required": []string{"picks"}, "additionalProperties": false,
		"properties": map[string]any{"picks": map[string]any{"anyOf": choices}},
	}
	return format
}

func bindExtractiveNoteDrafts(chunk []recording.NoteSourceLine, lines []noteModelLine, roster []recording.NoteParticipant, sections []noteEvidenceSection, result extractiveNoteResult) ([]recording.GeneratedNoteDraft, error) {
	invalid := noteModelFailure(recording.CodeNoteGenerationInvalid)
	if len(result.Picks) != len(sections) {
		return nil, invalid
	}
	drafts := make([]recording.GeneratedNoteDraft, 0, len(sections)*maxNoteEvidencePicks)
	seenTurns := make(map[int]bool)
	sourceTurns := noteModelLines(chunk, nil)
	for _, section := range sections {
		picks := result.Picks[section.Name]
		if picks == nil || len(picks) > maxNoteEvidencePicks {
			return nil, invalid
		}
		for _, pick := range picks {
			if pick < section.First || pick > section.Last {
				return nil, invalid
			}
			line := lines[pick-1]
			if seenTurns[line.start] {
				continue
			}
			seenTurns[line.start] = true
			preceding := ""
			if pick > 1 && lines[pick-2].start == line.start {
				preceding = lines[pick-2].Text
			}
			draft := recording.DraftSelectedNoteEvidence(line.Text, preceding, chunk[line.start].Evidence, roster)
			if draft.Kind != recording.NoteDiscussion {
				if context, tentative := tentativeNoteDraft(chunk, sourceTurns, line.start, noteQuoteText(draft.Quote)); tentative {
					draft = context
				}
			}
			drafts = append(drafts, draft)
		}
	}
	if len(drafts) == 0 {
		return nil, invalid
	}
	return drafts, nil
}
