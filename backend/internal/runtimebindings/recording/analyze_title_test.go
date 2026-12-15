package recording

import (
	"context"
	"testing"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type titleExecution struct {
	runtimeext.ActionExecution
	source    string
	mutations []runtimeext.RecordMutation
}

func (e *titleExecution) Identity() runtimeext.ExecutionIdentity {
	return runtimeext.ExecutionIdentity{RecordID: "recording"}
}

func (e *titleExecution) QueryRecords(_ context.Context, q runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	if q.ObjectKey == recording.OccasionRangeObject {
		return runtimeext.RecordQueryResult{}, nil
	}
	row := runtimeext.Record{ID: q.RecordID, Fields: map[string]any{
		recording.FieldStatus: string(recording.Running), recording.FieldAttempts: int64(1),
		recording.FieldRecording: "recording", recording.FieldSource: e.source,
	}}
	return runtimeext.RecordQueryResult{Records: []runtimeext.Record{row}}, nil
}

func (e *titleExecution) ApplyRecordMutation(_ context.Context, m runtimeext.RecordMutation) (runtimeext.RecordMutationResult, error) {
	e.mutations = append(e.mutations, m)
	return runtimeext.RecordMutationResult{Record: runtimeext.Record{ID: "saved"}, Applied: true}, nil
}

func TestTitlePublishedWithTranscription(t *testing.T) {
	for _, test := range []struct {
		name, source, speech string
		want                 any
	}{
		{"microphone", recording.SourceMicrophone, "大家好，今天我们讨论一下客户续签计划。", "客户续签计划"},
		{"silence", recording.SourceMicrophone, "", nil},
		{"file", recording.SourceFile, "客户续签计划", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			exec := &titleExecution{source: test.source}
			b := analyzeBinding{exec: exec}
			transcript := &recording.Transcript{}
			if test.speech != "" {
				transcript.Segments = []recording.SpeechSegment{{Text: test.speech, EndMS: 1000}}
			}
			req := recording.AnalysisRequest{JobID: "job", Attempt: 1}
			_, err := b.FinishAnalysis(t.Context(), req, recording.AnalysisOutcome{Status: recording.Succeeded}, recording.AnalysisStep{Transcript: transcript})
			if err != nil {
				t.Fatal(err)
			}
			var published bool
			for _, m := range exec.mutations {
				if m.ObjectKey == recording.ObjectKey {
					published = m.Fields[recording.FieldStatus] == string(recording.Succeeded)
					if got := m.Fields[recording.FieldTitle]; got != test.want {
						t.Fatalf("title = %v, want %v", got, test.want)
					}
				} else if _, ok := m.Fields[recording.FieldTitle]; ok {
					t.Fatalf("title published to %s", m.ObjectKey)
				}
			}
			if !published {
				t.Fatal("analysis status not published")
			}
		})
	}
}
