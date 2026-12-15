package todo

import (
	"strings"
	"testing"
)

func TestTodoStatusSummaryReportSQL(t *testing.T) {
	reports := All()
	if len(reports) != 1 {
		t.Fatalf("expected 1 report, got %d", len(reports))
	}
	sql := strings.ToUpper(reports[0].Report.ObjectSQLV1.SQL)
	if !strings.Contains(sql, "GROUP BY") || !strings.Contains(sql, "ORDER BY") {
		t.Fatalf("report SQL must have GROUP BY and deterministic ORDER BY: %s", sql)
	}
}
