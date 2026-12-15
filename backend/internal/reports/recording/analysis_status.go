package recording

import (
	_ "embed"

	querymodel "github.com/domainry/domainry-query-sdk/model"
	reportmodel "github.com/domainry/domainry-report-sdk/model"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

//go:embed analysis_status.sql
var analysisStatusSQL string

// AnalysisStatus summarizes the current state of each visible recording and
// uses one succeeded transcript per recording as the inference duration sample.
func AnalysisStatus() runtimeext.ReportDefinition {
	return runtimeext.ReportDefinition{Report: reportmodel.ReportSchema{
		Key: "recording_analysis_status", Name: "录音分析状态",
		RequiredPermissions: []string{recording.Read},
		ObjectSQLV1: &querymodel.Schema{
			SQL:           analysisStatusSQL,
			SourceObjects: []string{recording.ObjectKey, recording.TranscriptObject},
			ResultSchema: []querymodel.ResultColumn{
				{Key: "status", Type: "text", Kind: "dimension"},
				{Key: "recordings", Type: "integer", Kind: "measure"},
				{Key: "measured_transcripts", Type: "integer", Kind: "measure"},
				{Key: "inference_ms_total", Type: "integer", Kind: "measure"},
			},
		},
	}}
}
