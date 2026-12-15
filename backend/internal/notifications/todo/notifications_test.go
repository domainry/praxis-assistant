package todo

import (
	"strings"
	"testing"
)

func TestNotificationsAndReportDefinitions(t *testing.T) {
	events := EventTypes()
	rules := Rules()
	if len(events) != 2 || len(rules) != 2 {
		t.Fatalf("expected 2 notification event types and 2 rules, got %d / %d", len(events), len(rules))
	}
	for _, ev := range events {
		if strings.TrimSpace(ev.Locales["zh-CN"].Title) == "" {
			t.Fatalf("event %s missing zh-CN title", ev.Key)
		}
	}
}
