// Package todo registers recurring schedules for personal todo progression
// sweeps.
package todo

import (
	"time"

	schedulersdk "github.com/domainry/domainry-scheduler-sdk"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

const (
	ScheduleDailyOverdueSweep = "praxis_work.todo.daily_overdue_sweep"
)

func All() []schedulersdk.Definition {
	return []schedulersdk.Definition{
		{
			Key:         ScheduleDailyOverdueSweep,
			Name:        "Daily Overdue Personal Todo Sweep",
			Description: "Checks active personal todos past their due time and stages overdue inbox reminders.",
			Status:      schedulersdk.ScheduledPlanStatusEnabled,
			Revision:    "v1",
			Schedule: schedulersdk.Schedule{
				Type:       "cron",
				Expression: "0 9 * * *",
				Timezone:   "Asia/Shanghai",
			},
			Target: schedulersdk.TargetRef{
				Type:      "runtime_operation",
				Owner:     "business_action",
				Operation: domaintodo.ActionSweepOverdue,
				ObjectKey: domaintodo.ObjectTodo,
				RunAsRole: "todo_scheduler_service",
			},
			Policy: schedulersdk.Policy{
				Overlap:           "skip",
				Misfire:           schedulersdk.ScheduledPlanMisfireCatchOne,
				MisfireGrace:      15 * time.Minute,
				MaxCatchupWindows: 1,
				Timeout:           30 * time.Second,
				MaxAttempts:       3,
				RetryInitial:      5 * time.Second,
				RetryMax:          1 * time.Minute,
			},
		},
	}
}
