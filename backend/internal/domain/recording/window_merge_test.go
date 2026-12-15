package recording

import (
	"slices"
	"testing"
)

func speaker(value string) *string { return &value }

func TestMergesWindowBoundariesAndOnlyLinksSpeakersWithOverlapEvidence(t *testing.T) {
	var merged TranscriptMerger
	model := ModelSnapshot{ID: "test", Revision: "1"}
	first := Transcript{Model: model, Segments: []SpeechSegment{
		{StartMS: 1000, EndMS: 1600, Text: "你好。", Speaker: speaker("0")},
		{StartMS: 299_200, EndMS: 300_600, Text: "下一项工作。", Speaker: speaker("0")},
	}}
	second := Transcript{Model: model, Segments: []SpeechSegment{
		{StartMS: 1300, EndMS: 2800, Text: "下一项工作", Speaker: speaker("7")},
		{StartMS: 3500, EndMS: 3900, Text: "先开始。", Speaker: speaker("7")},
		{StartMS: 4500, EndMS: 5800, Text: "另一位说话人。", Speaker: speaker("0")},
	}}
	if err := merged.Add(TranscriptWindow{StartMS: 0, EndMS: 300_000, ReadMS: 0, ReadUntilMS: 302_000, Speech: &first}); err != nil {
		t.Fatal(err)
	}
	if err := merged.Add(TranscriptWindow{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 602_000, Speech: &second}); err != nil {
		t.Fatal(err)
	}
	segments := merged.Transcript.Segments
	if len(segments) != 4 || segments[1].StartMS != 299_200 || segments[1].EndMS != 300_800 ||
		segments[2].StartMS != 301_500 || *segments[0].Speaker != *segments[2].Speaker ||
		*segments[2].Speaker == *segments[3].Speaker {
		t.Fatalf("unexpected merged timeline: %+v", segments)
	}
}

func TestLinksSpeakerWhenWindowsBreakTheSameSpeechAtDifferentPunctuation(t *testing.T) {
	var merged TranscriptMerger
	model := ModelSnapshot{ID: "test", Revision: "1"}
	first := Transcript{Model: model, Segments: []SpeechSegment{
		{StartMS: 4000, EndMS: 6000, Text: "让我们开始讨论。", Speaker: speaker("1")},
		{StartMS: 298_010, EndMS: 299_030, Text: "让我们，", Speaker: speaker("1")},
		{StartMS: 299_230, EndMS: 300_035, Text: "开始讨论。", Speaker: speaker("1")},
	}}
	second := Transcript{Model: model, Segments: []SpeechSegment{
		{StartMS: 30, EndMS: 1915, Text: "让我们开始讨论。", Speaker: speaker("0")},
		{StartMS: 6900, EndMS: 8900, Text: "先从第一项开始。", Speaker: speaker("0")},
	}}
	for _, window := range []TranscriptWindow{
		{StartMS: 0, EndMS: 300_100, ReadUntilMS: 302_100, Speech: &first},
		{StartMS: 300_100, EndMS: 316_000, ReadMS: 298_100, ReadUntilMS: 316_000, Speech: &second},
	} {
		if err := merged.Add(window); err != nil {
			t.Fatal(err)
		}
	}
	segments := merged.Transcript.Segments
	if len(segments) != 4 || *segments[0].Speaker != *segments[3].Speaker || segments[3].StartMS != 305_000 {
		t.Fatalf("the anchor phrase did not preserve the speaker across punctuation changes: %+v", segments)
	}
}

func TestWindowDeduplicatesSpeechThatWasClippedBeforeTheSecondRecognitionStarts(t *testing.T) {
	const phrase = "核对交付清单"
	model := ModelSnapshot{ID: "test", Revision: "1"}
	for _, tc := range []struct {
		name      string
		competing bool
		link      bool
		wantCount int
	}{
		{name: "same speaker with shared speech", wantCount: 1},
		{name: "competing speaker in the overlap", competing: true, wantCount: 2},
		{name: "linked speaker with competing speech around the repeated sentence", competing: true, link: true, wantCount: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 1000, EndMS: 2100, Text: "开始记录", Speaker: speaker("0")},
				{StartMS: 298_900, EndMS: 300_900, Text: phrase, Speaker: speaker("0")},
			}}
			if tc.competing {
				left.Segments = append(left.Segments, SpeechSegment{StartMS: 300_200, EndMS: 300_400, Text: "收到", Speaker: speaker("1")})
			}
			right := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 2100, EndMS: 3200, Text: phrase, Speaker: speaker("4")},
				{StartMS: 6000, EndMS: 7200, Text: "明天发送", Speaker: speaker("4")},
			}}
			if tc.link {
				left.Segments = slices.Insert(left.Segments, 1, SpeechSegment{StartMS: 298_100, EndMS: 298_800, Text: "记下这项", Speaker: speaker("0")})
				right.Segments = slices.Insert(right.Segments, 0, SpeechSegment{StartMS: 100, EndMS: 800, Text: "记下这项", Speaker: speaker("4")})
			}
			var merged TranscriptMerger
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &left},
				{StartMS: 300_000, EndMS: 316_000, ReadMS: 298_000, ReadUntilMS: 316_000, Speech: &right},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			var phrases []SpeechSegment
			for _, row := range merged.Transcript.Segments {
				if row.Text == phrase {
					phrases = append(phrases, row)
				}
			}
			if len(phrases) != tc.wantCount {
				t.Fatalf("got %d instances of the shared text, want %d", len(phrases), tc.wantCount)
			}
			if tc.competing {
				if sameSpeakerLabel(phrases[0].Speaker, phrases[1].Speaker) != tc.link {
					t.Fatalf("unexpected speaker alignment with competing evidence: %+v", phrases)
				}
			} else if len(merged.Transcript.Segments) != 3 || phrases[0].StartMS != 298_900 || phrases[0].EndMS != 301_200 ||
				!sameSpeakerLabel(phrases[0].Speaker, merged.Transcript.Segments[2].Speaker) {
				t.Fatalf("expected the original start and the second recognition's end: %+v", phrases[0])
			}
		})
	}
}

func TestWindowBoundaryKeepsSharedSpeechWhenBothMidpointsFallOutsideTheirCore(t *testing.T) {
	const phrase = "明天核对预算"
	for _, fixture := range []struct {
		name       string
		other      []SpeechSegment
		secondText string
		wantStart  int64
		wantEnd    int64
		unassigned bool
	}{
		{name: "one shared utterance", secondText: phrase, wantStart: 299_400, wantEnd: 300_500},
		{name: "competing speaker", secondText: phrase, wantStart: 299_400, wantEnd: 300_500, unassigned: true,
			other: []SpeechSegment{{StartMS: 299_700, EndMS: 299_950, Text: "另一条声音", Speaker: speaker("1")}}},
		{name: "the previous core already supplies the words", secondText: phrase, wantStart: 299_000, wantEnd: 300_000,
			other: []SpeechSegment{{StartMS: 299_000, EndMS: 300_250, Text: phrase, Speaker: speaker("0")}}},
		{name: "different words", secondText: "开始下一项安排"},
		{name: "partial wording alone is insufficient", secondText: phrase + "和成本"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var merged TranscriptMerger
			model := ModelSnapshot{ID: "test", Revision: "1"}
			first := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 3000, EndMS: 4200, Text: "窗口前的发言", Speaker: speaker("0")},
				{StartMS: 299_400, EndMS: 300_900, Text: phrase + "。", Speaker: speaker("0")},
			}}
			first.Segments = append(first.Segments, fixture.other...)
			slices.SortStableFunc(first.Segments, func(a, b SpeechSegment) int { return int(a.StartMS - b.StartMS) })
			second := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 1200, EndMS: 2500, Text: fixture.secondText, Speaker: speaker("7")},
				{StartMS: 4100, EndMS: 5500, Text: "窗口后的发言", Speaker: speaker("7")},
			}}
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &first},
				{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 602_000, Speech: &second},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			var found []SpeechSegment
			for _, segment := range merged.Transcript.Segments {
				if textForWindowComparison(segment.Text) == phrase {
					found = append(found, segment)
				}
			}
			if fixture.wantStart == 0 {
				if len(found) != 0 {
					t.Fatalf("recovered speech without the same wording: %+v", found)
				}
				return
			}
			if len(found) != 1 || found[0].StartMS != fixture.wantStart || found[0].EndMS != fixture.wantEnd {
				t.Fatalf("expected one retained utterance at %d–%d ms, found %+v", fixture.wantStart, fixture.wantEnd, found)
			}
			segments := merged.Transcript.Segments
			if fixture.unassigned {
				if found[0].Speaker != nil || sameSpeakerLabel(segments[0].Speaker, segments[len(segments)-1].Speaker) {
					t.Fatal("competing speech incorrectly carried a speaker across the window boundary")
				}
			} else if !sameSpeakerLabel(found[0].Speaker, segments[0].Speaker) ||
				!sameSpeakerLabel(found[0].Speaker, segments[len(segments)-1].Speaker) {
				t.Fatal("the shared utterance lost its corroborated speaker")
			}
		})
	}
}

func TestWindowBoundaryJoinsDifferentPunctuationOfTheSameUtterance(t *testing.T) {
	const (
		firstText = "然后可以通过一些那个促销商品。"
		nextText  = "通过一些那个促销商品促销商品，"
		joined    = "然后可以通过一些那个促销商品促销商品，"
	)
	for _, competing := range []bool{false, true} {
		name := "one continuous speaker"
		if competing {
			name = "overlapping second speaker"
		}
		t.Run(name, func(t *testing.T) {
			model := ModelSnapshot{ID: "test", Revision: "1"}
			first := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 295_000, EndMS: 301_875, Text: firstText, Speaker: speaker("3")},
			}}
			if competing {
				first.Segments = append(first.Segments, SpeechSegment{
					StartMS: 299_100, EndMS: 299_240, Text: "好的", Speaker: speaker("5"),
				})
			}
			second := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 70, EndMS: 4_610, Text: nextText, Speaker: speaker("9")},
				{StartMS: 5_100, EndMS: 6_200, Text: "开始下一项工作", Speaker: speaker("9")},
			}}
			var merged TranscriptMerger
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &first},
				{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 602_000, Speech: &second},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			rows := merged.Transcript.Segments
			if competing {
				if len(rows) != 4 || rows[0].Text != firstText || rows[2].Text != nextText || sameSpeakerLabel(rows[0].Speaker, rows[2].Speaker) {
					t.Fatalf("overlapping speakers should remain separate: %+v", rows)
				}
				return
			}
			if len(rows) != 2 || rows[0].Text != joined || rows[0].StartMS != 295_000 || rows[0].EndMS != 302_610 ||
				!sameSpeakerLabel(rows[0].Speaker, rows[1].Speaker) {
				t.Fatalf("shared words should appear once while the genuine repeated term remains: %+v", rows)
			}
		})
	}
}

func TestShortOrCompetingBoundarySpeechKeepsLabelsAndTranscriptsSeparate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prior   SpeechSegment
		overlap *SpeechSegment
	}{
		{name: "short shared audio", prior: SpeechSegment{StartMS: 299_100, EndMS: 300_100, Text: "发言有重叠。", Speaker: speaker("0")}},
		{name: "competing labeled speech", prior: SpeechSegment{StartMS: 299_000, EndMS: 300_600, Text: "发言有重叠。", Speaker: speaker("0")},
			overlap: &SpeechSegment{StartMS: 299_800, EndMS: 300_150, Text: "另一条声音。", Speaker: speaker("1")}},
		{name: "competing unlabeled speech", prior: SpeechSegment{StartMS: 299_000, EndMS: 300_600, Text: "发言有重叠。", Speaker: speaker("0")},
			overlap: &SpeechSegment{StartMS: 299_800, EndMS: 300_150, Text: "另一条声音。"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var merged TranscriptMerger
			model := ModelSnapshot{ID: "test", Revision: "1"}
			first := Transcript{Model: model, Segments: []SpeechSegment{tc.prior}}
			if tc.overlap != nil {
				first.Segments = append(first.Segments, *tc.overlap)
			}
			second := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 1550, EndMS: 2700, Text: "发言有重叠。", Speaker: speaker("0")},
				{StartMS: 3800, EndMS: 4400, Text: "窗口后的发言。", Speaker: speaker("0")},
			}}
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &first},
				{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 602_000, Speech: &second},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			segments := merged.Transcript.Segments
			if len(segments) != len(first.Segments)+2 || segments[0].EndMS != 300_000 ||
				*segments[0].Speaker == *segments[len(segments)-1].Speaker || segments[len(segments)-2].StartMS != 300_000 {
				t.Fatalf("separate evidence was incorrectly linked or discarded: %+v", segments)
			}
		})
	}
}

func TestConflictingSpeakerPairsDoNotCarryIdentityAcrossWindows(t *testing.T) {
	for _, tc := range []struct{ name, prior, next string }{
		{name: "prior label splits", prior: "0", next: "9"},
		{name: "next label merges", prior: "1", next: "7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var merged TranscriptMerger
			model := ModelSnapshot{ID: "test", Revision: "1"}
			first := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 298_400, EndMS: 299_300, Text: "第一段话", Speaker: speaker("0")},
				{StartMS: 299_400, EndMS: 300_200, Text: "第二段话", Speaker: speaker(tc.prior)},
			}}
			second := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 400, EndMS: 1300, Text: "第一段话", Speaker: speaker("7")},
				{StartMS: 1400, EndMS: 2200, Text: "第二段话", Speaker: speaker(tc.next)},
				{StartMS: 2600, EndMS: 3100, Text: "第三段话", Speaker: speaker(tc.next)},
			}}
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &first},
				{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 602_000, Speech: &second},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			segments := merged.Transcript.Segments
			if len(segments) != 3 || *segments[2].Speaker == *segments[0].Speaker || *segments[2].Speaker == *segments[1].Speaker {
				t.Fatalf("ambiguous speaker mapping: %+v", segments)
			}
		})
	}
}

func TestSilentWindowPreventsMatchingUnrelatedLocalSpeakerIDs(t *testing.T) {
	var merged TranscriptMerger
	model := ModelSnapshot{ID: "test", Revision: "1"}
	speech := Transcript{Model: model, Segments: []SpeechSegment{{StartMS: 1000, EndMS: 2000, Text: "同样的句子", Speaker: speaker("0")}}}
	for _, window := range []TranscriptWindow{
		{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &speech},
		{StartMS: 300_000, EndMS: 600_000},
		{StartMS: 600_000, EndMS: 900_000, ReadMS: 600_000, ReadUntilMS: 900_000, Speech: &speech},
	} {
		if err := merged.Add(window); err != nil {
			t.Fatal(err)
		}
	}
	segments := merged.Transcript.Segments
	if len(segments) != 2 || segments[1].StartMS != 601_000 || *segments[0].Speaker == *segments[1].Speaker {
		t.Fatalf("unexpected silent-window alignment: %+v", segments)
	}
}

func TestWindowBoundaryKeepsSpeechRecognizedByOnlyOneWindow(t *testing.T) {
	const wanted = "切点附近的单边发言"
	model := ModelSnapshot{ID: "test", Revision: "1"}
	config := TranscriptConfiguration{VAD: model, Punctuation: model, Speaker: model,
		SpeakerClustering: "test", BatchSeconds: 60, SentenceTimestamp: true, ReturnSpeaker: true}
	for _, tc := range []struct {
		name               string
		left, right        []SpeechSegment
		wantStart, wantEnd int64
		startsAfter        bool
	}{
		{
			name: "left context with silent right window",
			left: []SpeechSegment{{StartMS: 4000, EndMS: 5200, Text: "前窗的正文", Speaker: speaker("0")},
				{StartMS: 299_850, EndMS: 300_920, Text: wanted, Speaker: speaker("0")}},
			wantStart: 299_850, wantEnd: 300_920,
		},
		{
			name: "right context with silent left window",
			right: []SpeechSegment{{StartMS: 1100, EndMS: 2110, Text: wanted, Speaker: speaker("0")},
				{StartMS: 9_300, EndMS: 10_400, Text: "后窗的正文", Speaker: speaker("0")}},
			wantStart: 299_100, wantEnd: 300_110, startsAfter: true,
		},
		{
			name: "two spoken windows without shared speaker evidence",
			left: []SpeechSegment{{StartMS: 4000, EndMS: 5200, Text: "前窗的正文", Speaker: speaker("0")},
				{StartMS: 299_850, EndMS: 300_920, Text: wanted, Speaker: speaker("0")}},
			right:     []SpeechSegment{{StartMS: 9_300, EndMS: 10_400, Text: "后窗的正文", Speaker: speaker("0")}},
			wantStart: 299_850, wantEnd: 300_920,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := TranscriptWindow{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000}
			second := TranscriptWindow{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 600_000}
			if len(tc.left) > 0 {
				first.Speech = &Transcript{Model: model, Configuration: config, Segments: tc.left}
			}
			if len(tc.right) > 0 {
				second.Speech = &Transcript{Model: model, Configuration: config, Segments: tc.right}
			}
			var merged TranscriptMerger
			for _, window := range []TranscriptWindow{first, second} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			if err := merged.Transcript.Prepare(second.EndMS); err != nil {
				t.Fatal(err)
			}
			segments := merged.Transcript.Segments
			if len(segments) != len(tc.left)+len(tc.right) {
				t.Fatalf("one-sided speech was omitted or duplicated: %+v", segments)
			}
			ownCore, recovered := segments[0], segments[1]
			if tc.startsAfter {
				recovered, ownCore = segments[0], segments[1]
			}
			if recovered.Text != wanted || recovered.StartMS != tc.wantStart || recovered.EndMS != tc.wantEnd ||
				recovered.Speaker == nil || !sameSpeakerLabel(recovered.Speaker, ownCore.Speaker) {
				t.Fatalf("speech should keep its source time and local speaker: %+v", recovered)
			}
			if len(segments) == 3 && sameSpeakerLabel(recovered.Speaker, segments[2].Speaker) {
				t.Fatal("recovered speech carried a speaker to another window without shared evidence")
			}
		})
	}
}

func TestWindowBoundaryRecoversCorroboratedFragmentFromDiscardedSentence(t *testing.T) {
	const fragment = "请明天送过去"
	for _, tc := range []struct {
		name      string
		remaining string
		restore   bool
	}{
		{name: "the missing words and the displayed remainder agree", remaining: "交给前台登记入库", restore: true},
		{name: "the displayed speech has different wording", remaining: "联系各部门负责人"},
		{name: "the published transcript already names the fragment", remaining: "交给前台登记入库请明天送过去"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := ModelSnapshot{ID: "test", Revision: "1"}
			first := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 298_090, EndMS: 301_960, Text: fragment + "交给前台登记入库。", Speaker: speaker("0")},
			}}
			second := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 650, EndMS: 2050, Text: fragment + "，", Speaker: speaker("1")},
				{StartMS: 2050, EndMS: 6490, Text: tc.remaining, Speaker: speaker("1")},
			}}
			var merged TranscriptMerger
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &first},
				{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 600_000, Speech: &second},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			want := 1
			if tc.restore {
				want++
			}
			segments := merged.Transcript.Segments
			if len(segments) != want || segments[0].Text != tc.remaining {
				t.Fatalf("unexpected transcript: %+v", segments)
			}
			if tc.restore {
				recovered := segments[1]
				if recovered.StartMS != 298_650 || recovered.EndMS != 300_050 || recovered.Text != fragment+"，" ||
					!sameSpeakerLabel(recovered.Speaker, segments[0].Speaker) {
					t.Fatalf("the recovered fragment should retain the recognized speech and source time: %+v", recovered)
				}
			}
		})
	}
}

func TestWindowSpeakerAlignmentCountsFragmentedCompetingSpeech(t *testing.T) {
	for _, tc := range []struct {
		name      string
		secondEnd int64
		duplicate bool
		linked    bool
	}{
		{name: "combined speech reaches threshold", secondEnd: 299_600},
		{name: "combined speech stays below threshold", secondEnd: 299_599, linked: true},
		{name: "duplicated interval counts once", secondEnd: 299_560, duplicate: true, linked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := ModelSnapshot{ID: "test", Revision: "1"}
			first := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 1000, EndMS: 1600, Text: "上一段发言", Speaker: speaker("0")},
				{StartMS: 299_200, EndMS: 300_800, Text: "窗口交界这句话", Speaker: speaker("0")},
				{StartMS: 299_500, EndMS: 299_560, Text: "是", Speaker: speaker("1")},
			}}
			secondStart := int64(299_560)
			if tc.duplicate {
				secondStart = 299_500
			}
			first.Segments = append(first.Segments, SpeechSegment{StartMS: secondStart, EndMS: tc.secondEnd, Text: "嗯", Speaker: speaker("1")})
			second := Transcript{Model: model, Segments: []SpeechSegment{
				{StartMS: 1200, EndMS: 2800, Text: "窗口交界这句话", Speaker: speaker("7")},
				{StartMS: 3500, EndMS: 4400, Text: "下一段发言", Speaker: speaker("7")},
			}}
			var merged TranscriptMerger
			for _, window := range []TranscriptWindow{
				{StartMS: 0, EndMS: 300_000, ReadUntilMS: 302_000, Speech: &first},
				{StartMS: 300_000, EndMS: 600_000, ReadMS: 298_000, ReadUntilMS: 600_000, Speech: &second},
			} {
				if err := merged.Add(window); err != nil {
					t.Fatal(err)
				}
			}
			segments := merged.Transcript.Segments
			before, after := segments[0], segments[len(segments)-1]
			if before.Text != "上一段发言" || after.Text != "下一段发言" || after.StartMS != 301_500 ||
				sameSpeakerLabel(before.Speaker, after.Speaker) != tc.linked {
				t.Fatalf("unexpected cross-window link or timeline: %+v %+v", before, after)
			}
		})
	}
}
