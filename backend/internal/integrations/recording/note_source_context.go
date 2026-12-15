package recording

import (
	"strings"
	"unicode/utf8"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

// A model can quote only the action and omit a qualifier from the same turn.
// Use the original sentence when the shortened quote identifies it uniquely.
func tentativeNoteDraft(chunk []recording.NoteSourceLine, lines []noteModelLine, sourceIndex int, normalizedQuote string) (recording.GeneratedNoteDraft, bool) {
	turn, match := noteSourceSentence(lines, sourceIndex, normalizedQuote)
	if match == "" || !recording.TentativeNoteStatement(match) {
		return recording.GeneratedNoteDraft{}, false
	}
	index, ok := noteQuoteSource(chunk, turn.start, match)
	if !ok {
		return recording.GeneratedNoteDraft{}, false
	}
	return recording.GeneratedNoteDraft{Kind: recording.NoteDiscussion, SegmentID: chunk[index].Evidence.SegmentID, Text: match, Quote: match}, true
}

func noteSourceSentence(lines []noteModelLine, sourceIndex int, normalizedQuote string) (noteModelLine, string) {
	var turn noteModelLine
	for _, line := range lines {
		if line.start > sourceIndex {
			break
		}
		turn = line
	}
	var match string
	for remainder := turn.Text; remainder != ""; {
		end := len(remainder)
		if offset := strings.IndexAny(remainder, "。！？!?；;\n"); offset >= 0 {
			_, size := utf8.DecodeRuneInString(remainder[offset:])
			end = offset + size
		}
		sentence := strings.TrimSpace(remainder[:end])
		remainder = remainder[end:]
		if !strings.Contains(noteQuoteText(sentence), normalizedQuote) {
			continue
		}
		if match != "" {
			return turn, ""
		}
		match = sentence
	}
	if utf8.RuneCountInString(match) > recording.MaxNoteTextChars {
		return turn, ""
	}
	return turn, match
}

func verifyNoteCategory(chunk []recording.NoteSourceLine, lines []noteModelLine, sourceIndex int, quote string,
	kind recording.NoteKind, roster []recording.NoteParticipant) (recording.GeneratedNoteDraft, bool) {
	if recording.DraftSelectedNoteEvidence(quote, precedingNoteClause(chunk, sourceIndex), chunk[sourceIndex].Evidence, roster).Kind == kind {
		return recording.GeneratedNoteDraft{}, true
	}
	quoted := noteQuoteText(quote)
	turn, sentence := noteSourceSentence(lines, sourceIndex, quoted)
	if sentence != "" {
		if index, ok := noteQuoteSource(chunk, turn.start, sentence); ok {
			sourceIndex, quote = index, sentence
		}
	}
	source := chunk[sourceIndex].Evidence
	preceding := precedingNoteClause(chunk, sourceIndex)
	if kind == recording.NoteTask {
		followUps := recording.ExplicitNoteFollowUps(recording.NoteSourceLine{Evidence: source, Text: quote}, preceding, roster)
		if len(followUps) > 0 {
			// The surrounding sentence may also contain unrelated background.
			for _, followUp := range followUps {
				if strings.Contains(noteQuoteText(followUp.Quote), quoted) {
					return recording.GeneratedNoteDraft{}, true
				}
			}
			return recording.GeneratedNoteDraft{Kind: recording.NoteDiscussion, SegmentID: source.SegmentID, Text: quote, Quote: quote}, false
		}
	}
	if recording.DraftSelectedNoteEvidence(quote, preceding, source, roster).Kind == kind {
		return recording.GeneratedNoteDraft{}, true
	}
	return recording.GeneratedNoteDraft{Kind: recording.NoteDiscussion, SegmentID: source.SegmentID, Text: quote, Quote: quote}, false
}
