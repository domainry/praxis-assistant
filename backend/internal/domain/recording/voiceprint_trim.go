package recording

import "sort"

const (
	voiceActivityTrimMarginMS = 100
	voiceAnchorDominance      = 2
)

// TrimVoiceProbes refines a confirmed transcript speaker's existing candidates
// using the anonymous speaker activity on the same recording timeline.
func TrimVoiceProbes(transcript, activity []VoiceprintSegment, speaker string, probes []VoiceProbe, durationMS int64) []VoiceProbe {
	if speaker == "" || len(probes) == 0 {
		return nil
	}
	transcriptSolo := exclusiveVoiceSpans(transcript, durationMS)
	activitySolo := exclusiveVoiceSpans(activity, durationMS)
	forward, reverse := voiceAnchorDurations(transcriptSolo, activitySolo, VoiceProbe{})
	track := strongVoiceAnchor(forward[speaker])
	if track == "" || strongVoiceAnchor(reverse[track]) != speaker {
		return nil
	}

	var refined []VoiceProbe
	for _, probe := range probes {
		if probe.StartMS < 0 || probe.EndMS > durationMS || !probe.hasSampleDuration() {
			continue
		}
		// The interval being trimmed cannot provide the independent evidence
		// that the transcript speaker and the retained track are the same.
		outsideForward, outsideReverse := voiceAnchorDurations(transcriptSolo, activitySolo, probe)
		if strongVoiceAnchor(outsideForward[speaker]) != track || strongVoiceAnchor(outsideReverse[track]) != speaker {
			continue
		}
		first := sort.Search(len(activitySolo), func(i int) bool { return activitySolo[i].EndMS > probe.StartMS })
		for _, span := range activitySolo[first:] {
			if span.StartMS >= probe.EndMS {
				break
			}
			if span.Speaker != track {
				continue
			}
			start := max(probe.StartMS, span.StartMS+voiceActivityTrimMarginMS)
			end := min(probe.EndMS, span.EndMS-voiceActivityTrimMarginMS)
			if end-start >= MinVoiceSampleMS && (start > probe.StartMS || end < probe.EndMS) {
				if source := voiceProbeSource(transcript, speaker, start, end, durationMS); source != "" {
					refined = append(refined, VoiceProbe{SegmentID: source, StartMS: start, EndMS: end})
				}
			}
		}
	}
	sort.SliceStable(refined, func(i, j int) bool { return refined[i].Duration() > refined[j].Duration() })
	return refined[:min(len(refined), VoiceProbeBatchSize)]
}

type voiceActivityEvent struct {
	timeMS  int64
	speaker string
	change  int
}

func exclusiveVoiceSpans(segments []VoiceprintSegment, durationMS int64) []VoiceprintSegment {
	events := make([]voiceActivityEvent, 0, 2*len(segments))
	for _, segment := range segments {
		if segment.StartMS < 0 || segment.EndMS <= segment.StartMS || segment.EndMS > durationMS {
			continue
		}
		events = append(events, voiceActivityEvent{segment.StartMS, segment.Speaker, 1}, voiceActivityEvent{segment.EndMS, segment.Speaker, -1})
	}
	sort.Slice(events, func(i, j int) bool { return events[i].timeMS < events[j].timeMS })
	active := make(map[string]int)
	var result []VoiceprintSegment
	var cursor int64
	for _, event := range events {
		if event.timeMS > cursor && len(active) == 1 && active[""] == 0 {
			var speaker string
			for label := range active {
				speaker = label
			}
			if last := len(result) - 1; last >= 0 && result[last].Speaker == speaker && result[last].EndMS == cursor {
				result[last].EndMS = event.timeMS
			} else {
				result = append(result, VoiceprintSegment{Speaker: speaker, StartMS: cursor, EndMS: event.timeMS})
			}
		}
		active[event.speaker] += event.change
		if active[event.speaker] == 0 {
			delete(active, event.speaker)
		}
		cursor = event.timeMS
	}
	return result
}

func voiceAnchorDurations(transcript, activity []VoiceprintSegment, excluded VoiceProbe) (map[string]map[string]int64, map[string]map[string]int64) {
	forward := make(map[string]map[string]int64)
	reverse := make(map[string]map[string]int64)
	for i, j := 0, 0; i < len(transcript) && j < len(activity); {
		left, right := transcript[i], activity[j]
		start, end := max(left.StartMS, right.StartMS), min(left.EndMS, right.EndMS)
		excludedWidth := max(0, min(end, excluded.EndMS)-max(start, excluded.StartMS))
		width := end - start - excludedWidth
		if width > 0 {
			if forward[left.Speaker] == nil {
				forward[left.Speaker] = make(map[string]int64)
			}
			if reverse[right.Speaker] == nil {
				reverse[right.Speaker] = make(map[string]int64)
			}
			forward[left.Speaker][right.Speaker] += width
			reverse[right.Speaker][left.Speaker] += width
		}
		if left.EndMS <= right.EndMS {
			i++
		}
		if right.EndMS <= left.EndMS {
			j++
		}
	}
	return forward, reverse
}

func strongVoiceAnchor(durations map[string]int64) string {
	var speaker string
	var best, second int64
	for label, duration := range durations {
		if duration > best {
			speaker, best, second = label, duration, best
		} else if duration > second {
			second = duration
		}
	}
	if best < MinVoicedMS || second > best/voiceAnchorDominance {
		return ""
	}
	return speaker
}

func (p VoiceProbe) hasSampleDuration() bool {
	return p.Duration() >= MinVoiceSampleMS && p.Duration() <= MaxVoiceSampleMS
}

func (s VoiceprintSegment) isSourceFor(speaker string) bool {
	return s.Speaker == speaker && s.ID != ""
}

func voiceProbeSource(segments []VoiceprintSegment, speaker string, start, end, durationMS int64) string {
	var source string
	var mostEvidence int64
	for _, segment := range segments {
		if !segment.isSourceFor(speaker) || segment.StartMS < 0 || segment.EndMS > durationMS {
			continue
		}
		width := min(end, segment.EndMS) - max(start, segment.StartMS)
		if width > mostEvidence {
			source, mostEvidence = segment.ID, width
		}
	}
	return source
}
