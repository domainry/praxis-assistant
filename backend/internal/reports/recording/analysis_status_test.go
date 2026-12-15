package recording

import (
	"testing"

	queryengine "github.com/domainry/domainry-query-sdk/query"
	"github.com/domainry/domainry-query-sdk/query/objectsql"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestAnalysisStatusCountsPersistedStatesAndUniqueTranscripts(t *testing.T) {
	plan, err := objectsql.Compile(*AnalysisStatus().Report.ObjectSQLV1, map[string]queryengine.Object{
		recording.ObjectKey: {Key: recording.ObjectKey, Fields: []queryengine.Field{
			{Key: recording.FieldStatus, Type: "select"},
		}},
		recording.TranscriptObject: {Key: recording.TranscriptObject, Fields: []queryengine.Field{
			{Key: recording.FieldRecording, Type: "relation", Unique: true, RelationTarget: recording.ObjectKey},
			{Key: recording.FieldInferenceMS, Type: "integer"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.GroupBy) != 1 || plan.GroupBy[0].FieldKey != recording.FieldStatus || !plan.ExplicitOrderBy || len(plan.OrderBy) != 1 || plan.OrderBy[0].Expression.FieldKey != recording.FieldStatus {
		t.Fatalf("expected grouping and stable ordering by recording status, got group=%+v order=%+v", plan.GroupBy, plan.OrderBy)
	}
	if len(plan.Projections) != 4 || plan.Projections[1].Expression.Name != "count" || plan.Projections[2].Expression.Name != "count" || plan.Projections[3].Expression.Name != "sum" {
		t.Fatalf("expected database-level recording and duration measures, got %+v", plan.Projections)
	}
}
