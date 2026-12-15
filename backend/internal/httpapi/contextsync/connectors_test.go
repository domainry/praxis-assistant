package contextsync

import (
	"strings"
	"testing"
)

func TestParseRFC5322Email(t *testing.T) {
	raw := "Message-ID: <msg-2026-001@tokyo.jp>\r\n" +
		"From: Kenji Sato <kenji@tokyo.jp>\r\n" +
		"Subject: 紧急：东京企业版 99.9% SLA 报价确认\r\n" +
		"Date: Tue, 15 Dec 2026 08:00:00 +0800\r\n\r\n" +
		"请在周五前发送最终报价单与数据驻留附件。"
	parsed, err := parseRFC5322Email(raw)
	if err != nil {
		t.Fatalf("parseRFC5322Email failed: %v", err)
	}
	if parsed.MessageID != "msg-2026-001@tokyo.jp" {
		t.Fatalf("unexpected message id: %q", parsed.MessageID)
	}
	if parsed.Priority != "urgent" {
		t.Fatalf("expected urgent priority, got %q", parsed.Priority)
	}
	if !strings.Contains(parsed.Snippet, "数据驻留") {
		t.Fatalf("expected body snippet, got %q", parsed.Snippet)
	}
}

func TestParseICSEventsCreateAndCancel(t *testing.T) {
	ics := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"BEGIN:VEVENT",
		"UID:meet-tokyo-q1@praxis",
		"SEQUENCE:1",
		"DTSTART;TZID=Asia/Tokyo:20261218T100000",
		"SUMMARY:Q1 东京大客户报价复核",
		"ATTENDEE:mailto:kenji@tokyo.jp",
		"ATTENDEE:mailto:tiger@praxis.local",
		"DESCRIPTION:确认每席位 120 美元与 SLA",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:meet-cancelled@praxis",
		"SEQUENCE:2",
		"STATUS:CANCELLED",
		"SUMMARY:旧版排期同步",
		"END:VEVENT",
		"END:VCALENDAR",
	}, "\r\n")

	events := parseICSEvents(ics)
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].UID != "meet-tokyo-q1@praxis" || len(events[0].Attendees) != 2 {
		t.Fatalf("unexpected first event: %+v", events[0])
	}
	if events[1].Status != "CANCELLED" || events[1].Sequence != "2" {
		t.Fatalf("unexpected cancelled event: %+v", events[1])
	}
}

func TestTenantStreamHubReplayAndIsolation(t *testing.T) {
	hub := newTenantStreamHub()
	ev1 := hub.Publish("t1::u1", "context.ingested", map[string]any{"title": "A"})
	ev2 := hub.Publish("t1::u1", "context.ingested", map[string]any{"title": "B"})
	_ = hub.Publish("t1::u2", "context.ingested", map[string]any{"title": "OtherUser"})

	replay, _, unsub := hub.Subscribe("t1::u1", ev1.ID)
	defer unsub()
	if len(replay) != 1 || replay[0].ID != ev2.ID {
		t.Fatalf("expected exact 1 replayed event (ev2), got %+v", replay)
	}
}
