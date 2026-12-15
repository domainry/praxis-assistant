// Package todo registers Notification event types, templates, and rules for
// blocked and overdue personal todos.
package todo

import (
	notificationcontract "github.com/domainry/domainry-notification-sdk/contract"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

const (
	templateBlockedKey = "praxis_work.todo.blocked.in_app"
	templateOverdueKey = "praxis_work.todo.overdue.in_app"
)

func Templates() []notificationcontract.NotificationTemplate {
	return nil
}

func EventTypes() []notificationcontract.NotificationEventType {
	return []notificationcontract.NotificationEventType{
		{
			Key:             domaintodo.NotificationEventBlocked,
			Source:          "project_action",
			Category:        "todo_progression",
			DefaultSeverity: "warning",
			MandatoryInApp:  true,
			TemplateKey:     templateBlockedKey,
			DefaultLocale:   "zh-CN",
			Version:         1,
			Status:          "published",
			Variables: []notificationcontract.NotificationTemplateVariable{
				{Key: "todo_title", Type: "string", Required: true},
				{Key: "blocker_reason", Type: "string", Required: true},
			},
			Locales: map[string]notificationcontract.NotificationInboxEventTypeContent{
				"zh-CN": {
					Title: "Todo 已阻塞：{{todo_title}}",
					Body:  "阻塞原因：{{blocker_reason}}",
				},
				"en-US": {
					Title: "Todo Blocked: {{todo_title}}",
					Body:  "Blocker: {{blocker_reason}}",
				},
			},
		},
		{
			Key:             domaintodo.NotificationEventOverdue,
			Source:          "project_action",
			Category:        "todo_progression",
			DefaultSeverity: "warning",
			MandatoryInApp:  true,
			TemplateKey:     templateOverdueKey,
			DefaultLocale:   "zh-CN",
			Version:         1,
			Status:          "published",
			Variables: []notificationcontract.NotificationTemplateVariable{
				{Key: "todo_title", Type: "string", Required: true},
			},
			Locales: map[string]notificationcontract.NotificationInboxEventTypeContent{
				"zh-CN": {
					Title: "Todo 已逾期：{{todo_title}}",
					Body:  "该项个人 Todo 已超过截止时间，请及时处理。",
				},
				"en-US": {
					Title: "Todo Overdue: {{todo_title}}",
					Body:  "This personal todo is past due and needs attention.",
				},
			},
		},
	}
}

func Rules() []notificationcontract.NotificationRule {
	return []notificationcontract.NotificationRule{
		{
			EventTypeKey:        domaintodo.NotificationEventBlocked,
			Enabled:             true,
			MandatoryInApp:      true,
			MinimumSeverity:     "warning",
			DedupeWindowSeconds: 300,
			UserMutable:         true,
		},
		{
			EventTypeKey:        domaintodo.NotificationEventOverdue,
			Enabled:             true,
			MandatoryInApp:      true,
			MinimumSeverity:     "warning",
			DedupeWindowSeconds: 3600,
			UserMutable:         true,
		},
	}
}
