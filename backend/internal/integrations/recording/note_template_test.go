package recording

import (
	"strings"
	"testing"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestPrepareNoteRequestPreservesTemplateGuidanceOnRegularAndRetryF02(t *testing.T) {
	model := &NoteModel{model: "test-model"}
	chunk := []recording.NoteSourceLine{
		{
			Evidence: recording.NoteEvidence{
				SegmentID: "seg-1",
				StartMS:   0,
				EndMS:     5000,
			},
			Text: "本周五前需要把东京大客户的正式报价单和 SLA 附件发送给法务复核。",
		},
	}
	refs := map[string]int{"seg-1": 1}

	for _, tmpl := range []string{"general", "memo", "conversation", "lecture", "minutes", "sales", "one_on_one", "interview"} {
		guidance := recording.NoteTemplateGuidance(tmpl)
		if guidance == "" {
			t.Fatalf("expected non-empty guidance for template %q", tmpl)
		}
		regular, err := model.prepareNoteRequest(chunk, nil, refs, false, tmpl)
		if err != nil {
			t.Fatalf("regular prepare(%s): %v", tmpl, err)
		}
		if !strings.Contains(string(regular.body), guidance) {
			t.Fatalf("regular request for %s missing template guidance", tmpl)
		}
		retry, err := model.prepareNoteRequest(chunk, nil, refs, true, tmpl)
		if err != nil {
			t.Fatalf("retry prepare(%s): %v", tmpl, err)
		}
		if len(retry.body) == 0 {
			t.Fatalf("expected non-empty retry request body for %s", tmpl)
		}
		if !strings.Contains(string(retry.body), guidance) {
			t.Fatalf("retryEvidence request for %s lost template guidance", tmpl)
		}
	}
}
