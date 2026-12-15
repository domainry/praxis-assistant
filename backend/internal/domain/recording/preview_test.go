package recording

import (
	"strings"
	"testing"
)

func TestPreviewCrossBlockIdentityAndTextChanges(t *testing.T) {
	speaker := "0"
	history := PreviewHistory{}
	for i := int64(0); i < 2; i++ {
		chunk := CaptureChunk{Sequence: i, Offset: i * CaptureChunkSamples, Samples: CaptureChunkSamples, SHA256: strings.Repeat("a", 64)}
		result, block, err := PreviewTranscript(chunk, Transcript{Segments: []SpeechSegment{
			{StartMS: 0, EndMS: 1200, Text: "开始", Speaker: &speaker},
			{StartMS: 1100, EndMS: 2000, Text: "交叉"},
			{StartMS: 29000, EndMS: 30000, Text: "结束", Speaker: &speaker},
		}})
		if err != nil || result.Items[0].StartMS != i*30000 || result.Items[1].TemporaryID != "" {
			t.Fatal(result, err)
		}
		history[i] = block
	}
	changes := history.Changes(29000, 31200, "合并句")
	if len(changes) != 3 || changes[0].TemporaryID != "1-1" || changes[1].TemporaryID != "2-1" || changes[2].TemporaryID != "" {
		t.Fatal(changes)
	}
	for _, change := range changes {
		if !change.TextChanged || !change.BoundsChanged {
			t.Fatal(change)
		}
	}
	exact := history.Changes(29000, 30000, "结束")
	if len(exact) != 1 || exact[0].BoundsChanged || exact[0].TextChanged {
		t.Fatal(exact)
	}
	for _, start := range []int64{29000, 29500} {
		refs := history.Changes(start, start+500, "拆分")
		if len(refs) != 1 || refs[0].TemporaryID != "1-1" || !refs[0].BoundsChanged {
			t.Fatal(refs)
		}
	}
	if len(history.Changes(2000, 29000, "没有重叠")) != 0 {
		t.Fatal("touching endpoints counted as overlap")
	}
}
