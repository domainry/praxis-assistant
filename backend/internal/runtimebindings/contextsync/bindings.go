// Package contextsync adapts Runtime ActionExecution and ReadQueries to the
// contextsync application use cases.
package contextsync

import (
	"context"
	"errors"
	"fmt"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
	handlerctx "verdent.ai/verdent-recorder/backend/backend/internal/handlers/contextsync"
)

func Handlers() ([]runtimeext.BusinessHandler, error) {
	ingestHandler, err := runtimeext.NewTypedBusinessHandler(
		runtimeext.HandlerDescriptor{
			ActionKey:  domainctx.ActionIngestContext,
			ObjectKey:  domainctx.ObjectItem,
			Label:      "Ingest synced context",
			Kind:       runtimeext.HandlerKindObjectOperation,
			RiskLevel:  runtimeext.HandlerRiskLow,
			AuditEvent:      domainctx.AuditIngestContext,
			HandlerRevision: domainctx.HandlerRevision,
			InputType:     runtimeext.TypeIdentity[handlerctx.IngestContextInput](),
			OutputType:    runtimeext.TypeIdentity[handlerctx.IngestContextOutput](),
			PayloadFields: runtimeext.TypedPayloadFields[handlerctx.IngestContextInput](),
			ObjectCapabilities: []runtimeext.ActionObjectCapability{
				{
					ObjectKey: domainctx.ObjectSource,
					Operations: []string{
						runtimeext.ObjectCapabilityList,
						runtimeext.ObjectCapabilityUpdate,
					},
				},
				{
					ObjectKey: domainctx.ObjectItem,
					Operations: []string{
						runtimeext.ObjectCapabilityList,
						runtimeext.ObjectCapabilityCreate,
					},
				},
			},
		},
		func(execution runtimeext.ActionExecution) (handlerctx.IngestContextCapabilities, error) {
			return &ingestCapabilities{execution: execution}, nil
		},
		func(ctx context.Context, caps handlerctx.IngestContextCapabilities, input handlerctx.IngestContextInput) (handlerctx.IngestContextOutput, error) {
			out, err := handlerctx.IngestContext(ctx, caps, input)
			return out, mapError(err)
		},
	)
	if err != nil {
		return nil, err
	}

	statusHandler, err := runtimeext.NewTypedBusinessHandler(
		runtimeext.HandlerDescriptor{
			ActionKey:  domainctx.ActionUpdateStatus,
			ObjectKey:  domainctx.ObjectItem,
			Label:      "Update context status",
			Kind:       runtimeext.HandlerKindRecordOperation,
			RiskLevel:  runtimeext.HandlerRiskLow,
			AuditEvent:      domainctx.AuditUpdateStatus,
			HandlerRevision: domainctx.HandlerRevision,
			InputType:     runtimeext.TypeIdentity[handlerctx.UpdateContextStatusInput](),
			OutputType:    runtimeext.TypeIdentity[handlerctx.UpdateContextStatusOutput](),
			PayloadFields: runtimeext.TypedPayloadFields[handlerctx.UpdateContextStatusInput](),
			ObjectCapabilities: []runtimeext.ActionObjectCapability{
				{
					ObjectKey: domainctx.ObjectItem,
					Operations: []string{
						runtimeext.ObjectCapabilityGetForUpdate,
						runtimeext.ObjectCapabilityUpdate,
					},
				},
			},
		},
		func(execution runtimeext.ActionExecution) (handlerctx.UpdateContextStatusCapabilities, error) {
			return &statusCapabilities{execution: execution}, nil
		},
		func(ctx context.Context, caps handlerctx.UpdateContextStatusCapabilities, input handlerctx.UpdateContextStatusInput) (handlerctx.UpdateContextStatusOutput, error) {
			out, err := handlerctx.UpdateContextStatus(ctx, caps, input)
			return out, mapError(err)
		},
	)
	if err != nil {
		return nil, err
	}

	convertHandler, err := runtimeext.NewTypedBusinessHandler(
		runtimeext.HandlerDescriptor{
			ActionKey:  domainctx.ActionConvertToTodo,
			ObjectKey:  domainctx.ObjectItem,
			Label:      "Convert context to todo",
			Kind:       runtimeext.HandlerKindRecordOperation,
			RiskLevel:  runtimeext.HandlerRiskMedium,
			AuditEvent:      domainctx.AuditConvertToTodo,
			HandlerRevision: domainctx.HandlerRevision,
			InputType:     runtimeext.TypeIdentity[handlerctx.ConvertContextToTodoInput](),
			OutputType:    runtimeext.TypeIdentity[handlerctx.ConvertContextToTodoOutput](),
			PayloadFields: runtimeext.TypedPayloadFields[handlerctx.ConvertContextToTodoInput](),
			ObjectCapabilities: []runtimeext.ActionObjectCapability{
				{
					ObjectKey: domainctx.ObjectItem,
					Operations: []string{
						runtimeext.ObjectCapabilityGetForUpdate,
						runtimeext.ObjectCapabilityUpdate,
					},
				},
				{
					ObjectKey: domaintodo.ObjectTodo,
					Operations: []string{
						runtimeext.ObjectCapabilityCreate,
					},
				},
				{
					ObjectKey: domaintodo.ObjectProgressLog,
					Operations: []string{
						runtimeext.ObjectCapabilityCreate,
					},
				},
			},
		},
		func(execution runtimeext.ActionExecution) (handlerctx.ConvertContextToTodoCapabilities, error) {
			return &convertCapabilities{execution: execution}, nil
		},
		func(ctx context.Context, caps handlerctx.ConvertContextToTodoCapabilities, input handlerctx.ConvertContextToTodoInput) (handlerctx.ConvertContextToTodoOutput, error) {
			out, err := handlerctx.ConvertContextToTodo(ctx, caps, input)
			return out, mapError(err)
		},
	)
	if err != nil {
		return nil, err
	}

	return []runtimeext.BusinessHandler{ingestHandler, statusHandler, convertHandler}, nil
}

type ingestCapabilities struct {
	execution runtimeext.ActionExecution
}

func (c *ingestCapabilities) FindSourceByKey(ctx context.Context, sourceKey string) (domainctx.Source, bool, error) {
	result, err := c.execution.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList,
		ObjectKey: domainctx.ObjectSource,
		Filters:   []runtimeext.Filter{{Field: domainctx.FieldSourceKey, Operator: "eq", Value: sourceKey}},
		Limit:     1,
	})
	if err != nil {
		return domainctx.Source{}, false, err
	}
	if len(result.Records) == 0 {
		return domainctx.Source{}, false, nil
	}
	return recordToSource(result.Records[0]), true, nil
}

func (c *ingestCapabilities) FindContextByIdempotencyKey(ctx context.Context, key string) (domainctx.Item, bool, error) {
	result, err := c.execution.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryList,
		ObjectKey: domainctx.ObjectItem,
		Filters:   []runtimeext.Filter{{Field: domainctx.FieldItemIdempotencyKey, Operator: "eq", Value: key}},
		Limit:     1,
	})
	if err != nil {
		return domainctx.Item{}, false, err
	}
	if len(result.Records) == 0 {
		return domainctx.Item{}, false, nil
	}
	return recordToItem(result.Records[0]), true, nil
}

func (c *ingestCapabilities) CreateContext(ctx context.Context, item domainctx.Item) (domainctx.Item, error) {
	fields := map[string]any{
		domainctx.FieldItemSource:         item.SourceID,
		domainctx.FieldItemIdempotencyKey: item.IdempotencyKey,
		domainctx.FieldItemTitle:          item.Title,
		domainctx.FieldItemSummary:        item.Summary,
		domainctx.FieldItemKind:           item.Kind,
		domainctx.FieldItemTopic:          item.Topic,
		domainctx.FieldItemPriority:       item.Priority,
		domainctx.FieldItemStatus:         item.Status,
		domainctx.FieldItemSyncedAt:       item.SyncedAt,
	}
	if item.ExpiresAt > 0 {
		fields[domainctx.FieldItemExpiresAt] = item.ExpiresAt
	}
	result, err := c.execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationCreate,
		ObjectKey: domainctx.ObjectItem,
		Fields:    fields,
	})
	if err != nil {
		return domainctx.Item{}, err
	}
	return recordToItem(result.Record), nil
}

func (c *ingestCapabilities) TouchSourceSyncedAt(ctx context.Context, source domainctx.Source) error {
	_, err := c.execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate,
		ObjectKey: domainctx.ObjectSource,
		RecordID:  source.ID,
		Fields: map[string]any{
			domainctx.FieldLastSyncedAt: source.LastSyncedAt,
		},
	})
	return err
}

type statusCapabilities struct {
	execution runtimeext.ActionExecution
}

func (c *statusCapabilities) GetContextForUpdate(ctx context.Context, id string) (domainctx.Item, bool, error) {
	return getContextForUpdate(ctx, c.execution, id)
}

func (c *statusCapabilities) SaveContext(ctx context.Context, item domainctx.Item) (domainctx.Item, error) {
	return saveContext(ctx, c.execution, item)
}

type convertCapabilities struct {
	execution runtimeext.ActionExecution
}

func (c *convertCapabilities) GetContextForUpdate(ctx context.Context, id string) (domainctx.Item, bool, error) {
	return getContextForUpdate(ctx, c.execution, id)
}

func (c *convertCapabilities) CreateTodo(ctx context.Context, item domaintodo.Todo) (domaintodo.Todo, error) {
	fields := map[string]any{
		domaintodo.FieldTitle:         item.Title,
		domaintodo.FieldObjective:     item.Objective,
		domaintodo.FieldStatus:        item.Status,
		domaintodo.FieldPriority:      item.Priority,
		domaintodo.FieldSourceContext: item.SourceContextID,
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

func (c *convertCapabilities) AppendProgressLog(ctx context.Context, entry domaintodo.ProgressLog) error {
	_, err := c.execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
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
	return err
}

func (c *convertCapabilities) SaveContext(ctx context.Context, item domainctx.Item) (domainctx.Item, error) {
	return saveContext(ctx, c.execution, item)
}

func getContextForUpdate(ctx context.Context, execution runtimeext.ActionExecution, id string) (domainctx.Item, bool, error) {
	result, err := execution.QueryRecords(ctx, runtimeext.RecordQuery{
		Operation: runtimeext.QueryGetForUpdate,
		ObjectKey: domainctx.ObjectItem,
		RecordID:  id,
	})
	if err != nil {
		var busErr *runtimeext.BusinessError
		if errors.As(err, &busErr) && busErr.Class == runtimeext.BusinessErrorNotFound {
			return domainctx.Item{}, false, nil
		}
		return domainctx.Item{}, false, err
	}
	if len(result.Records) == 0 {
		return domainctx.Item{}, false, nil
	}
	return recordToItem(result.Records[0]), true, nil
}

func saveContext(ctx context.Context, execution runtimeext.ActionExecution, item domainctx.Item) (domainctx.Item, error) {
	fields := map[string]any{
		domainctx.FieldItemStatus: item.Status,
	}
	if item.LinkedTodoID != "" {
		fields[domainctx.FieldItemLinkedTodo] = item.LinkedTodoID
	}
	result, err := execution.ApplyRecordMutation(ctx, runtimeext.RecordMutation{
		Operation: runtimeext.MutationUpdate,
		ObjectKey: domainctx.ObjectItem,
		RecordID:  item.ID,
		Fields:    fields,
	})
	if err != nil {
		return domainctx.Item{}, err
	}
	return recordToItem(result.Record), nil
}

func recordToSource(record runtimeext.Record) domainctx.Source {
	return domainctx.Source{
		ID:           record.ID,
		SourceKey:    asString(record.Fields[domainctx.FieldSourceKey]),
		Name:         asString(record.Fields[domainctx.FieldSourceName]),
		Kind:         asString(record.Fields[domainctx.FieldSourceKind]),
		Status:       asString(record.Fields[domainctx.FieldSourceStatus]),
		Description:  asString(record.Fields[domainctx.FieldSourceDesc]),
		LastSyncedAt: asInt64(record.Fields[domainctx.FieldLastSyncedAt]),
	}
}

func recordToItem(record runtimeext.Record) domainctx.Item {
	return domainctx.Item{
		ID:             record.ID,
		SourceID:       asString(record.Fields[domainctx.FieldItemSource]),
		IdempotencyKey: asString(record.Fields[domainctx.FieldItemIdempotencyKey]),
		Title:          asString(record.Fields[domainctx.FieldItemTitle]),
		Summary:        asString(record.Fields[domainctx.FieldItemSummary]),
		Kind:           asString(record.Fields[domainctx.FieldItemKind]),
		Topic:          asString(record.Fields[domainctx.FieldItemTopic]),
		Priority:       asString(record.Fields[domainctx.FieldItemPriority]),
		Status:         asString(record.Fields[domainctx.FieldItemStatus]),
		LinkedTodoID:   asString(record.Fields[domainctx.FieldItemLinkedTodo]),
		ExpiresAt:      asInt64(record.Fields[domainctx.FieldItemExpiresAt]),
		SyncedAt:       asInt64(record.Fields[domainctx.FieldItemSyncedAt]),
	}
}

func recordToTodo(record runtimeext.Record) domaintodo.Todo {
	return domaintodo.Todo{
		ID:                record.ID,
		Title:             asString(record.Fields[domaintodo.FieldTitle]),
		Objective:         asString(record.Fields[domaintodo.FieldObjective]),
		Status:            asString(record.Fields[domaintodo.FieldStatus]),
		Priority:          asString(record.Fields[domaintodo.FieldPriority]),
		ParentTodoID:      asString(record.Fields[domaintodo.FieldParentTodo]),
		SourceContextID:   asString(record.Fields[domaintodo.FieldSourceContext]),
		BlockerReason:     asString(record.Fields[domaintodo.FieldBlockerReason]),
		DueAt:             asInt64(record.Fields[domaintodo.FieldDueAt]),
		CompletedAt:       asInt64(record.Fields[domaintodo.FieldCompletedAt]),
		CompletionSummary: asString(record.Fields[domaintodo.FieldCompletionSummary]),
	}
}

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
	case errors.Is(err, domainctx.ErrSourceNotFound):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorNotFound, Code: domainctx.ErrCodeSourceNotFound, Message: err.Error(), Cause: err}
	case errors.Is(err, domainctx.ErrSourceInactive):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: domainctx.ErrCodeSourceInactive, Message: err.Error(), Cause: err}
	case errors.Is(err, domainctx.ErrContextNotFound):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorNotFound, Code: domainctx.ErrCodeContextNotFound, Message: err.Error(), Cause: err}
	case errors.Is(err, domainctx.ErrIdempotencyConflict):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: domainctx.ErrCodeIdempotencyConflict, Message: err.Error(), Cause: err}
	case errors.Is(err, domainctx.ErrTransitionIllegal):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorConflict, Code: domainctx.ErrCodeTransitionIllegal, Message: err.Error(), Cause: err}
	case errors.Is(err, domainctx.ErrContextInvalid), errors.Is(err, domaintodo.ErrTodoInvalid):
		return &runtimeext.BusinessError{Class: runtimeext.BusinessErrorBadRequest, Code: domainctx.ErrCodeContextInvalid, Message: err.Error(), Cause: err}
	default:
		return err
	}
}
