package recording

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type TranscriptWindow struct {
	StartMS     int64
	EndMS       int64
	ReadMS      int64
	ReadUntilMS int64
	Speech      *Transcript
}

type TranscriptMerger struct {
	Transcript       Transcript
	previous         []SpeechSegment
	previousIDs      map[string]string
	previousReadEnd  int64
	previousRowStart int
	previousClipped  []clippedWindowRow
	nextSpeaker      int
}

type clippedWindowRow struct {
	sourceIndex int
	rowIndex    int
}

const (
	minimumSpeakerOverlapMS = 600
	competingSpeechMS       = 100
)

func (m *TranscriptMerger) Add(window TranscriptWindow) error {
	var absolute []SpeechSegment
	if spoken := window.Speech; spoken != nil {
		if m.Transcript.Model.ID == "" {
			m.Transcript.Model, m.Transcript.Configuration = spoken.Model, spoken.Configuration
		}
		if m.Transcript.Model != spoken.Model || m.Transcript.Configuration != spoken.Configuration {
			failure := PublicFailure(CodeAnalysisConfigurationChanged)
			return &failure
		}
		m.Transcript.ProcessingMS += spoken.ProcessingMS
		absolute = make([]SpeechSegment, len(spoken.Segments))
		for i, segment := range spoken.Segments {
			segment.StartMS += window.ReadMS
			segment.EndMS += window.ReadMS
			absolute[i] = segment
		}
	}
	sharedEnd := min(m.previousReadEnd, window.ReadUntilMS)
	ids := m.alignSpeakers(absolute, window.ReadMS, window.StartMS, sharedEnd)
	next := m.Transcript.Segments
	previousCount := len(next)
	next = append(next, m.recoverBoundarySpeech(absolute, window.ReadMS, window.StartMS, sharedEnd, ids)...)
	var clipped []clippedWindowRow
	for sourceIndex, source := range absolute {
		segment := source
		if segment.Speaker != nil {
			local := *segment.Speaker
			name, found := ids[local]
			if !found {
				name = strconv.Itoa(m.nextSpeaker)
				m.nextSpeaker++
				ids[local] = name
			}
			segment.Speaker = &name
		}
		midpoint := speechMidpoint(segment)
		if midpoint < window.StartMS || midpoint >= window.EndMS {
			continue
		}
		segment.EndMS = min(segment.EndMS, window.EndMS)
		if segment.StartMS < sharedEnd && (duplicateAtBoundary(next[m.previousRowStart:previousCount], segment, window.ReadMS) ||
			m.extendClippedSpeech(next, source, segment, absolute, window.ReadMS, sharedEnd)) {
			continue
		}
		segment.StartMS = max(segment.StartMS, window.StartMS)
		if segment.StartMS < segment.EndMS {
			if source.EndMS > segment.EndMS {
				clipped = append(clipped, clippedWindowRow{sourceIndex: sourceIndex, rowIndex: len(next)})
			}
			next = append(next, segment)
		}
	}
	if window.ReadMS < window.StartMS && window.StartMS < sharedEnd {
		prior := speechInRange(m.previous, window.ReadMS, sharedEnd)
		current := speechInRange(absolute, window.ReadMS, sharedEnd)
		published := next[m.previousRowStart:]
		fallback := contextOnlySpeech(prior, current, published, window.StartMS, sharedEnd, m.previousIDs)
		fallback = append(fallback, contextOnlySpeech(current, prior, published, window.ReadMS, window.StartMS, ids)...)
		for _, segment := range fallback {
			if !duplicateAtBoundary(next[m.previousRowStart:], segment, window.ReadMS) {
				next = append(next, segment)
			}
		}
	}
	m.previous, m.previousIDs = absolute, ids
	m.previousReadEnd, m.previousRowStart = window.ReadUntilMS, previousCount
	m.previousClipped = clipped
	m.Transcript.Segments = next
	if len(next) > MaxTranscriptSegments {
		return ErrInvalidTranscript
	}
	return nil
}

func contextOnlySpeech(source, neighbor, published []SpeechSegment, start, end int64, ids map[string]string) []SpeechSegment {
	var result []SpeechSegment
	for _, segment := range source {
		midpoint := speechMidpoint(segment)
		if midpoint < start || midpoint >= end || slices.ContainsFunc(neighbor, func(other SpeechSegment) bool {
			return speechOverlaps(segment, other) && !confirmsMissingFragment(segment, other, published)
		}) {
			continue
		}
		// Use the speaker from the window that recognized the utterance.
		if segment.Speaker != nil {
			id := ids[*segment.Speaker]
			segment.Speaker = nil
			if id != "" {
				segment.Speaker = &id
			}
		}
		result = append(result, segment)
	}
	return result
}

func (s SpeechSegment) startsCombinedUtterance(combined SpeechSegment, text, combinedText string) bool {
	return speechMidpoint(s) < speechMidpoint(combined) && strings.HasPrefix(combinedText, text)
}

func (s SpeechSegment) endsCombinedUtterance(combined SpeechSegment, text, combinedText string) bool {
	return speechMidpoint(s) > speechMidpoint(combined) && strings.HasSuffix(combinedText, text)
}

// The other window may have put the missing utterance at one end of a longer
// recognition that was discarded. Use it only if its other words are already
// represented and the missing interval has no published text.
func confirmsMissingFragment(fragment, combined SpeechSegment, published []SpeechSegment) bool {
	shared := min(fragment.EndMS, combined.EndMS) - max(fragment.StartMS, combined.StartMS)
	if shared*3 < (fragment.EndMS-fragment.StartMS)*2 {
		return false
	}
	text := textForWindowComparison(fragment.Text)
	combinedText := textForWindowComparison(combined.Text)
	before := fragment.startsCombinedUtterance(combined, text, combinedText)
	after := fragment.endsCombinedUtterance(combined, text, combinedText)
	if text == "" || text == combinedText || (!before && !after) {
		return false
	}
	remainder := strings.TrimSuffix(combinedText, text)
	if before {
		remainder = strings.TrimPrefix(combinedText, text)
	}
	represented := false
	for _, segment := range published {
		if speechOverlaps(fragment, segment) {
			return false
		}
		if speechOverlaps(combined, segment) {
			displayed := textForWindowComparison(segment.Text)
			if strings.Contains(displayed, text) {
				return false
			}
			represented = represented || sharesContextWords(remainder, displayed, before)
		}
	}
	return represented
}

func sharesContextWords(reference, displayed string, atStart bool) bool {
	left, right := []rune(reference), []rune(displayed)
	count := min(4, len(left), len(right))
	if count < 2 {
		return false
	}
	if atStart {
		return slices.Equal(left[:count], right[:count])
	}
	return slices.Equal(left[len(left)-count:], right[len(right)-count:])
}

func speechOverlaps(first, second SpeechSegment) bool {
	return first.StartMS < second.EndMS && second.StartMS < first.EndMS
}

func duplicateAtBoundary(previous []SpeechSegment, current SpeechSegment, readMS int64) bool {
	for i := len(previous) - 1; i >= 0; i-- {
		prior := &previous[i]
		if prior.EndMS <= readMS || !sameSpeakerLabel(prior.Speaker, current.Speaker) {
			continue
		}
		if sameUtterance(*prior, current) {
			prior.EndMS = max(prior.EndMS, current.EndMS)
			return true
		}
	}
	return false
}

func (m *TranscriptMerger) extendClippedSpeech(rows []SpeechSegment, source, current SpeechSegment, speech []SpeechSegment, sharedStart, sharedEnd int64) bool {
	if current.Speaker == nil {
		return false
	}
	match := -1
	var joinedText string
	for _, projection := range m.previousClipped {
		prior := m.previous[projection.sourceIndex]
		if !sameSpeakerLabel(rows[projection.rowIndex].Speaker, current.Speaker) {
			continue
		}
		// The displayed row ends at the old window boundary. Use the original
		// times to check the audio both windows actually heard.
		start, end := max(prior.StartMS, source.StartMS, sharedStart), min(prior.EndMS, source.EndMS, sharedEnd)
		if !enoughSharedSpeech(prior, source, end-start) || prior.hasCompetition(m.previous, start, end) ||
			source.hasCompetition(speech, start, end) {
			continue
		}
		joined := ""
		if !sameUtterance(prior, source) {
			joined = joinBoundaryText(prior, source)
			if joined == "" {
				continue
			}
		}
		if match != -1 {
			return false
		}
		match = projection.rowIndex
		joinedText = joined
	}
	if match == -1 {
		return false
	}
	rows[match].EndMS = max(rows[match].EndMS, current.EndMS)
	if joinedText != "" {
		rows[match].Text = joinedText
		rows[match].Confidence = nil
	}
	return true
}

func (m *TranscriptMerger) alignSpeakers(current []SpeechSegment, sharedStart, boundary, sharedEnd int64) map[string]string {
	ids := make(map[string]string)
	if sharedEnd-sharedStart < minimumSpeakerOverlapMS {
		return ids
	}
	previous := speechInRange(m.previous, sharedStart, sharedEnd)
	current = speechInRange(current, sharedStart, sharedEnd)
	matches, reverse := make(map[string]map[string]bool), make(map[string]map[string]bool)
	for _, prior := range previous {
		if prior.Speaker == nil {
			continue
		}
		before := m.previousIDs[*prior.Speaker]
		if before == "" {
			continue
		}
		for _, next := range current {
			if next.StartMS >= prior.EndMS {
				break
			}
			start := max(prior.StartMS, next.StartMS, sharedStart)
			end := min(prior.EndMS, next.EndMS, sharedEnd)
			if next.Speaker == nil || !prior.sharesSpeakerEvidence(next, boundary, end-start) ||
				prior.hasCompetition(previous, start, end) || next.hasCompetition(current, start, end) {
				continue
			}
			after := *next.Speaker
			recordPartner(matches, after, before)
			recordPartner(reverse, before, after)
		}
	}
	for local, candidates := range matches {
		if len(candidates) == 1 {
			for prior := range candidates {
				if len(reverse[prior]) == 1 {
					ids[local] = prior
				}
			}
		}
	}
	return ids
}

func (m *TranscriptMerger) recoverBoundarySpeech(current []SpeechSegment, sharedStart, boundary, sharedEnd int64, ids map[string]string) []SpeechSegment {
	if boundary <= sharedStart || boundary >= sharedEnd || sharedEnd-sharedStart < minimumSpeakerOverlapMS {
		return nil
	}
	previous := speechInRange(m.previous, sharedStart, sharedEnd)
	current = speechInRange(current, sharedStart, sharedEnd)
	if len(previous) == 0 || len(current) == 0 {
		return nil
	}
	type match struct{ index, count int }
	matches := make([]match, len(previous))
	currentCounts := make([]int, len(current))
	texts := make([]string, len(current))
	for i, segment := range current {
		texts[i] = textForWindowComparison(segment.Text)
	}
	for i, prior := range previous {
		text := textForWindowComparison(prior.Text)
		if utf8.RuneCountInString(text) < 2 {
			continue
		}
		for j, segment := range current {
			if segment.StartMS >= prior.EndMS {
				break
			}
			start := max(prior.StartMS, segment.StartMS, sharedStart)
			end := min(prior.EndMS, segment.EndMS, sharedEnd)
			if text == texts[j] && enoughSharedSpeech(prior, segment, end-start) {
				matches[i] = match{index: j, count: matches[i].count + 1}
				currentCounts[j]++
			}
		}
	}

	var recovered []SpeechSegment
	for i, pair := range matches {
		if pair.count != 1 || currentCounts[pair.index] != 1 {
			continue
		}
		prior, segment := previous[i], current[pair.index]
		// Normally each core takes the utterances whose midpoint it contains. A
		// unique shared utterance can be omitted by both when timestamps shift.
		if speechMidpoint(prior) < boundary || speechMidpoint(segment) >= boundary {
			continue
		}
		start := max(prior.StartMS, segment.StartMS, sharedStart)
		end := min(prior.EndMS, segment.EndMS, sharedEnd)
		var speaker *string
		if prior.Speaker != nil && segment.Speaker != nil {
			id := ids[*segment.Speaker]
			if id != "" && id == m.previousIDs[*prior.Speaker] &&
				!prior.hasCompetition(previous, start, end) && !segment.hasCompetition(current, start, end) {
				speaker = &id
			}
		}
		segment.StartMS, segment.EndMS, segment.Speaker = start, end, speaker
		recovered = append(recovered, segment)
	}
	return recovered
}

func speechMidpoint(segment SpeechSegment) int64 {
	return segment.StartMS + (segment.EndMS-segment.StartMS)/2
}

func speechInRange(segments []SpeechSegment, start, end int64) []SpeechSegment {
	var result []SpeechSegment
	for _, segment := range segments {
		if segment.StartMS >= end {
			break
		}
		if segment.EndMS > start {
			result = append(result, segment)
		}
	}
	return result
}

func (s SpeechSegment) hasCompetition(segments []SpeechSegment, start, end int64) bool {
	// The segments are ordered by start time. Count each instant only once
	// even if competing speech was split or has overlapping timestamps.
	coveredUntil := start
	var duration int64
	for _, segment := range segments {
		if segment.StartMS >= end {
			break
		}
		if sameSpeakerLabel(segment.Speaker, s.Speaker) {
			continue
		}
		left, right := max(coveredUntil, segment.StartMS), min(end, segment.EndMS)
		if right <= left {
			continue
		}
		duration += right - left
		if duration >= competingSpeechMS {
			return true
		}
		coveredUntil = right
	}
	return false
}

func sameSpeakerLabel(first, second *string) bool {
	if first == nil || second == nil {
		return first == nil && second == nil
	}
	return *first == *second
}

func speakerEvidenceMatches(first, second SpeechSegment, sharedMS int64) bool {
	if !enoughSharedSpeech(first, second, sharedMS) {
		return false
	}
	left, right := textForWindowComparison(first.Text), textForWindowComparison(second.Text)
	if left == right {
		return utf8.RuneCountInString(left) >= 2
	}
	if len(left) > len(right) {
		left, right = right, left
	}
	// FunASR may split the same utterance at different punctuation in each window.
	return utf8.RuneCountInString(left) >= 4 && (strings.HasPrefix(right, left) || strings.HasSuffix(right, left))
}

func (first SpeechSegment) sharesSpeakerEvidence(second SpeechSegment, boundary, sharedMS int64) bool {
	return speakerEvidenceMatches(first, second, sharedMS) || first.continuesAcrossBoundary(second, boundary, sharedMS)
}

func (first SpeechSegment) continuesAcrossBoundary(second SpeechSegment, boundary, sharedMS int64) bool {
	return first.overlapsBoundaryWith(second, boundary) && first.precedesAcrossBoundary(second, boundary) &&
		enoughSharedSpeech(first, second, sharedMS) && joinBoundaryText(first, second) != ""
}

func (first SpeechSegment) overlapsBoundaryWith(second SpeechSegment, boundary int64) bool {
	return second.StartMS < boundary && boundary < first.EndMS
}

func (first SpeechSegment) precedesAcrossBoundary(second SpeechSegment, boundary int64) bool {
	return speechMidpoint(first) < boundary && boundary <= speechMidpoint(second)
}

func enoughSharedSpeech(first, second SpeechSegment, sharedMS int64) bool {
	shorterDuration := min(first.EndMS-first.StartMS, second.EndMS-second.StartMS)
	return sharedMS >= minimumSpeakerOverlapMS && 3*sharedMS >= 2*shorterDuration
}

func recordPartner(pairs map[string]map[string]bool, key, value string) {
	if pairs[key] == nil {
		pairs[key] = make(map[string]bool)
	}
	pairs[key][value] = true
}

func sameUtterance(first, second SpeechSegment) bool {
	shared := min(first.EndMS, second.EndMS) - max(first.StartMS, second.StartMS)
	if shared < 200 || 2*shared < min(first.EndMS-first.StartMS, second.EndMS-second.StartMS) {
		return false
	}
	text := textForWindowComparison(first.Text)
	return utf8.RuneCountInString(text) >= 2 && text == textForWindowComparison(second.Text)
}

// joinBoundaryText combines two differently punctuated recognitions where the
// second starts and ends later. The caller checks the shared audio and speakers.
func joinBoundaryText(first, second SpeechSegment) string {
	if first.StartMS >= second.StartMS || first.EndMS >= second.EndMS {
		return ""
	}
	left := []rune(textForWindowComparison(first.Text))
	right := []rune(textForWindowComparison(second.Text))
	shorter := min(len(left), len(right))
	for length := shorter - 1; length >= 4 && length*2 >= shorter; length-- {
		if !slices.Equal(left[len(left)-length:], right[:length]) {
			continue
		}
		// Locate the original boundary in the right text. Keep its spelling,
		// punctuation and any intentional repetition beyond the shared words.
		remaining := length
		for index, char := range second.Text {
			if !unicode.IsLetter(char) && !unicode.IsDigit(char) {
				continue
			}
			remaining--
			if remaining == 0 {
				prefix := strings.TrimRightFunc(first.Text, func(char rune) bool {
					return unicode.IsPunct(char) || unicode.IsSpace(char)
				})
				joined := prefix + second.Text[index+utf8.RuneLen(char):]
				if fieldText(joined).nonBlank(MaxTranscriptTextLength) {
					return joined
				}
				return ""
			}
		}
	}
	return ""
}

func textForWindowComparison(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, value)
}
