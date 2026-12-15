// Package todo adapts Runtime ActionExecution to personal todo application
// use cases and stages governed notification intents.
package todo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
	handlertodo "verdent.ai/verdent-recorder/backend/backend/internal/handlers/todo"
)

func Handlers() ([]runtimeext.BusinessHandler, error) {
	createHandler, err := runtimeext.NewTypedBusinessHandler(
		runtimeext.HandlerDescriptor{
			ActionKey:  domaintodo.ActionCreateTodo,
			ObjectKey:  domaintodo.ObjectTodo,
			Label:      "Create personal todo",
			Kind:       runtimeext.HandlerKindObjectOperation,
			RiskLevel:  runtimeext.HandlerRiskLow,
			AuditEvent:      domaintodo.AuditTodoCreated,
			HandlerRevision: domaintodo.HandlerRevision,
			InputType:     runtimeext.TypeIdentity[handlertodo.CreateTodoInput](),
			OutputType:    runtimeext.TypeIdentity[handlertodo.CreateTodoOutput](),
			PayloadFields: runtimeext.TypedPayloadFields[handlertodo.CreateTodoInput](),
			ObjectCapabilities: []runtimeext.ActionObjectCapability{
				{
					ObjectKey: domaintodo.ObjectTodo,
					Operations: []string{
						runtimeext.ObjectCapabilityList,
						runtimeext.ObjectCapabilityCreate,
					},
				},
				{
					ObjectKey:  domaintodo.ObjectProgressLog,
					Operations: []string{runtimeext.ObjectCapabilityCreate},
				},
			},
		},
		func(execution runtimeext.ActionExecution) (handlertodo.CreateTodoCapabilities, error) {
			return &createCapabilities{execution: execution}, nil
		},
		func(ctx context.Context, caps handlertodo.CreateTodoCapabilities, input handlertodo.CreateTodoInput) (handlertodo.CreateTodoOutput, error) {
			out, err := handlertodo.CreateTodo(ctx, caps, input)
			return out, mapError(err)
		},
	)
	if err != nil {
		return nil, err
	}

	advanceHandler, err := runtimeext.NewTypedBusinessHandler(
		runtimeext.HandlerDescriptor{
			ActionKey:  domaintodo.ActionAdvanceTodo,
			ObjectKey:  domaintodo.ObjectTodo,
			Label:      "Advance personal todo status",
			Kind:       runtimeext.HandlerKindRecordOperation,
			RiskLevel:  runtimeext.HandlerRiskLow,
			AuditEvent:      domaintodo.AuditTodoAdvanced,
			HandlerRevision: domaintodo.HandlerRevision,
			InputType:     runtimeext.TypeIdentity[handlertodo.AdvanceTodoInput](),
			OutputType:    runtimeext.TypeIdentity[handlertodo.AdvanceTodoOutput](),
			PayloadFields: runtimeext.TypedPayloadFields[handlertodo.AdvanceTodoInput](),
			ObjectCapabilities: []runtimeext.ActionObjectCapability{
				{
					ObjectKey: domaintodo.ObjectTodo,
					Operations: []string{
						runtimeext.ObjectCapabilityGetForUpdate,
						runtimeext.ObjectCapabilityUpdate,
					},
				},
				{
					ObjectKey:  domaintodo.ObjectProgressLog,
					Operations: []string{runtimeext.ObjectCapabilityCreate},
				},
			},
			NotificationEventTypes: []string{domaintodo.NotificationEventBlocked},
		},
		func(execution runtimeext.ActionExecution) (handlertodo.AdvanceTodoCapabilities, error) {
			return &advanceCapabilities{execution: execution}, nil
		},
		func(ctx context.Context, caps handlertodo.AdvanceTodoCapabilities, input handlertodo.AdvanceTodoInput) (handlertodo.AdvanceTodoOutput, error) {
			out, err := handlertodo.AdvanceTodo(ctx, caps, input)
			return out, mapError(err)
		},
	)
	if err != nil {
		return nil, err
	}

	sweepHandler, err := runtimeext.NewTypedBusinessHandler(
		runtimeext.HandlerDescriptor{
			ActionKey:  domaintodo.ActionSweepOverdue,
			ObjectKey:  domaintodo.ObjectTodo,
			Label:      "Sweep overdue personal todos",
			Kind:       runtimeext.HandlerKindObjectOperation,
			RiskLevel:  runtimeext.HandlerRiskLow,
			AuditEvent:      domaintodo.AuditOverdueSwept,
			HandlerRevision: domaintodo.HandlerRevision,
			InputType:     runtimeext.TypeIdentity[handlertodo.SweepOverdueInput](),
			OutputType:    runtimeext.TypeIdentity[handlertodo.SweepOverdueOutput](),
			PayloadFields: runtimeext.TypedPayloadFields[handlertodo.SweepOverdueInput](),
			ObjectCapabilities: []runtimeext.ActionObjectCapability{
				{
					ObjectKey:  domaintodo.ObjectTodo,
					Operations: []string{runtimeext.ObjectCapabilityList},
				},
			},
			NotificationEventTypes: []string{domaintodo.NotificationEventOverdue},
		},
		func(execution runtimeext.ActionExecution) (handlertodo.SweepOverdueCapabilities, error) {
			return &sweepCapabilities{execution: execution}, nil
		},
		func(ctx context.Context, caps handlertodo.SweepOverdueCapabilities, input handlertodo.SweepOverdueInput) (handlertodo.SweepOverdueOutput, error) {
			out, err := handlertodo.SweepOverdue(ctx, caps, input)
			return out, mapError(err)
		},
	)
	if err != nil {
		return nil, err
	}

	return []runtimeext.BusinessHandler{createHandler, advanceHandler, sweepHandler}, nil
}

type createCapabilities struct {
	execution runtimeext.ActionExecution
}

func (c *createCapabilities) FindTodoBySourceActionItem(ctx context.Context, actionItemID string) (domaintodo.Todo, bool, error) {
	result, err := c.execution.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList,
		ObjectKey: domaintodo.ObjectTodo,
		Filters:   []runtimeext.Filter{{Field: domaintodo.FieldSourceActionItem, Operator: "eq", Value: actionItemID}},
		Limit:     1,
	})
	if err != nil {
		return domaintodo.Todo{}, false, err
	}
	if len(result.Records) == 0 {
		return domaintodo.Todo{}, false, nil
	}
	return recordToTodo(result.Records[0]), true, nil
}

func (c *createCapabilities) CreateTodo(ctx context.Context, item domaintodo.Todo) (domaintodo.Todo, error) {
	fields := map[string]any{
		domaintodo.FieldTitle:     item.Title,
		domaintodo.FieldObjective: item.Objective,
		domaintodo.FieldStatus:    item.Status,
		domaintodo.FieldPriority:  item.Priority,
	}
	if item.ParentTodoID != "" {
		fields[domaintodo.FieldParentTodo] = item.ParentTodoID
	}
	if item.SourceContextID != "" {
		fields[domaintodo.FieldSourceContext] = item.SourceContextID
	}
	if item.SourceRecordingID != "" {
		fields[domaintodo.FieldSourceRecording] = item.SourceRecordingID
	}
	if item.SourceActionItemID != "" {
		fields[domaintodo.FieldSourceActionItem] = item.SourceActionItemID
	}
	if item.DueAt > 0 {
		fields[domaintodo.FieldDueAt] = item.DueAt
	}
	result, err := c.execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate,
		ObjectKey: domaintodo.ObjectTodo,
		Fields:    fields,
	})
	if err != nil {
		return domaintodo.Todo{}, err
	}
	return recordToTodo(result.Record), nil
}

func (c *createCapabilities) AppendProgressLog(ctx context.Context, entry domaintodo.ProgressLog) error {
	_, err := appendProgressLog(ctx, c.execution, entry)
	return err
}

type advanceCapabilities struct {
	execution runtimeext.ActionExecution
}

func (c *advanceCapabilities) GetTodoForUpdate(ctx context.Context, id string) (domaintodo.Todo, bool, error) {
	result, err := c.execution.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryGetForUpdate,
		ObjectKey: domaintodo.ObjectTodo,
		RecordID:  id,
	})
	if err != nil {
		var busErr *runtimeext.BusinessError
		if errors.As(err, &busErr) && busErr.Class == runtimeext.BusinessErrorNotFound {
			return domaintodo.Todo{}, false, nil
		}
		return domaintodo.Todo{}, false, err
	}
	if len(result.Records) == 0 {
		return domaintodo.Todo{}, false, nil
	}
	return recordToTodo(result.Records[0]), true, nil
}

func (c *advanceCapabilities) SaveTodo(ctx context.Context, item domaintodo.Todo) (domaintodo.Todo, error) {
	fields := map[string]any{
		domaintodo.FieldStatus:            item.Status,
		domaintodo.FieldBlockerReason:     item.BlockerReason,
		domaintodo.FieldCompletionSummary: item.CompletionSummary,
	}
	if item.CompletedAt > 0 {
		fields[domaintodo.FieldCompletedAt] = item.CompletedAt
	}
	result, err := c.execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate,
		ObjectKey: domaintodo.ObjectTodo,
		RecordID:  item.ID,
		Fields:    fields,
	})
	if err != nil {
		return domaintodo.Todo{}, err
	}
	return recordToTodo(result.Record), nil
}

func (c *advanceCapabilities) AppendProgressLog(ctx context.Context, entry domaintodo.ProgressLog) (domaintodo.ProgressLog, error) {
	return appendProgressLog(ctx, c.execution, entry)
}

func (c *advanceCapabilities) EmitBlockedNotification(ctx context.Context, item domaintodo.Todo) error {
	userID := c.execution.Principal().UserID
	if userID == "" {
		return nil
	}
	_, err := runtimeext.StageNotification(ctx, c.execution, runtimeext.NotificationIntent{
		EventType:        domaintodo.NotificationEventBlocked,
		SourceEventID:    fmt.Sprintf("todo-blocked-%s-%d", item.ID, time.Now().UTC().UnixMilli()),
		RecipientUserIDs: []string{userID},
		SubjectObjectKey: domaintodo.ObjectTodo,
		SubjectRecordID:  item.ID,
		SubjectVersion:   fmt.Sprintf("v-%d", time.Now().UTC().UnixMilli()),
		DedupeKey:        fmt.Sprintf("todo-blocked-%s", item.ID),
		GroupKey:         item.ID,
		OccurredAt:       time.Now().UTC(),
		Variables: []runtimeext.NotificationVariable{
			{Key: "todo_title", StringValue: stringPtr(item.Title)},
			{Key: "blocker_reason", StringValue: stringPtr(item.BlockerReason)},
		},
	})
	return err
}

type sweepCapabilities struct {
	execution runtimeext.ActionExecution
}

func (c *sweepCapabilities) ListActiveOverdueTodos(ctx context.Context, asOfMs int64) ([]domaintodo.Todo, error) {
	const pageSize = 100
	overdue := make([]domaintodo.Todo, 0, pageSize)
	cursor := ""
	for page := 0; page < 20; page++ {
		result, err := c.execution.QueryRecords(ctx, runtimeext.RecordQuery{
			Operation: runtimeext.QueryList,
			ObjectKey: domaintodo.ObjectTodo,
			Filters: []runtimeext.Filter{
				{Field: domaintodo.FieldDueAt, Operator: "gt", Value: int64(0)},
				{Field: domaintodo.FieldDueAt, Operator: "lte", Value: asOfMs},
			},
			Limit:  pageSize,
			Cursor: cursor,
		})
		if err != nil {
			return nil, err
		}
		for _, rec := range result.Records {
			item := recordToTodo(rec)
			if !item.IsTerminal() {
				overdue = append(overdue, item)
			}
		}
		if strings.TrimSpace(result.NextCursor) == "" || len(result.Records) < pageSize {
			break
		}
		cursor = result.NextCursor
	}
	return overdue, nil
}

func (c *sweepCapabilities) EmitOverdueNotification(ctx context.Context, item domaintodo.Todo) error {
	userID := strings.TrimSpace(item.OwnerID)
	if userID == "" {
		userID = strings.TrimSpace(c.execution.Principal().UserID)
	}
	if userID == "" {
		return fmt.Errorf("missing recipient owner for overdue todo %s", item.ID)
	}
	dayKey := time.Now().UTC().Format("2006-01-02")
	_, err := runtimeext.StageNotification(ctx, c.execution, runtimeext.NotificationIntent{
		EventType:        domaintodo.NotificationEventOverdue,
		SourceEventID:    fmt.Sprintf("todo-overdue-%s-%s-%s", userID, item.ID, dayKey),
		RecipientUserIDs: []string{userID},
		SubjectObjectKey: domaintodo.ObjectTodo,
		SubjectRecordID:  item.ID,
		SubjectVersion:   fmt.Sprintf("v-%s", dayKey),
		DedupeKey:        fmt.Sprintf("todo-overdue-%s-%s-%s", userID, item.ID, dayKey),
		GroupKey:         item.ID,
		OccurredAt:       time.Now().UTC(),
		Variables: []runtimeext.NotificationVariable{
			{Key: "todo_title", StringValue: stringPtr(item.Title)},
		},
	})
	return err
}

func appendProgressLog(ctx context.Context, execution runtimeext.ActionExecution, entry domaintodo.ProgressLog) (domaintodo.ProgressLog, error) {
	result, err := execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate,
		ObjectKey: domaintodo.ObjectProgressLog,
		Fields: map[string]any{
			domaintodo.FieldLogTodo:       entry.TodoID,
			domaintodo.FieldLogActorKind:  entry.ActorKind,
			domaintodo.FieldLogFromStatus: entry.FromStatus,
			domaintodo.FieldLogToStatus:   entry.ToStatus,
			domaintodo.FieldLogSummary:    entry.Summary,
			domaintodo.FieldLogRecordedAt: entry.RecordedAt,
		},
	})
	if err != nil {
		return domaintodo.ProgressLog{}, err
	}
	entry.ID = result.Record.ID
	return entry, nil
}

func recordToTodo(record runtimeext.Record) domaintodo.Todo {
	ownerID := asString(record.Fields["owner_id"])
	if ownerID == "" {
		ownerID = asString(record.Fields["created_by"])
	}
	return domaintodo.Todo{
		ID:                record.ID,
		OwnerID:           ownerID,
		Title:             asString(record.Fields[domaintodo.FieldTitle]),
		Objective:         asString(record.Fields[domaintodo.FieldObjective]),
		Status:            asString(record.Fields[domaintodo.FieldStatus]),
		Priority:          asString(record.Fields[domaintodo.FieldPriority]),
		ParentTodoID:       asString(record.Fields[domaintodo.FieldParentTodo]),
		SourceContextID:    asString(record.Fields[domaintodo.FieldSourceContext]),
		SourceRecordingID:  asString(record.Fields[domaintodo.FieldSourceRecording]),
		SourceActionItemID: asString(record.Fields[domaintodo.FieldSourceActionItem]),
		BlockerReason:      asString(record.Fields[domaintodo.FieldBlockerReason]),
		DueAt:             asInt64(record.Fields[domaintodo.FieldDueAt]),
		CompletedAt:       asInt64(record.Fields[domaintodo.FieldCompletedAt]),
		CompletionSummary: asString(record.Fields[domaintodo.FieldCompletionSummary]),
	}
}

func stringPtr(v string) *string { return &v }

func asString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func asInt64(value any) int64 {
	switch number := value.(type) {
	case int64:
		return number
	case int:
		return int64(number)
	case float64:
		return int64(number)
	default:
		return 0
	}
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, domaintodo.ErrTodoNotFound):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorNotFound, Code: domaintodo.ErrCodeTodoNotFound, Message: err.Error(), Cause: err}
	case errors.Is(err, domaintodo.ErrBlockerRequired):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: domaintodo.ErrCodeBlockerRequired, Message: err.Error(), Cause: err}
	case errors.Is(err, domaintodo.ErrTransitionIllegal):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: domaintodo.ErrCodeTransitionIllegal, Message: err.Error(), Cause: err}
	case errors.Is(err, domaintodo.ErrTodoInvalid):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: domaintodo.ErrCodeTodoInvalid, Message: err.Error(), Cause: err}
	default:
		return err
	}
}
