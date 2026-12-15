// Package todo registers database-aggregated Object SQL reports for personal
// todo status summaries.
package todo

import (
	_ "embed"

	querymodel "github.com/domainry/domainry-query-sdk/model"
	reportmodel "github.com/domainry/domainry-report-sdk/model"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

//go:embed status_summary.sql
var statusSummarySQL string

func All() []runtimeext.ReportDefinition {
	return []runtimeext.ReportDefinition{
		{
			Report: reportmodel.ReportSchema{
				Key:  domaintodo.ReportStatusSummary,
				Name: "Personal Todo Status Summary",
				ObjectSQLV1: &querymodel.Schema{
					SQL:           statusSummarySQL,
					SourceObjects: []string{domaintodo.ObjectTodo},
					ResultSchema: []querymodel.ResultColumn{
						{Key: "status", Type: "text"},
						{Key: "todo_count", Type: "integer"},
					},
				},
				RequiredPermissions: []string{domaintodo.PermissionTodoRead},
			},
		},
	}
}
