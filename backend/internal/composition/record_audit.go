package composition

import (
	"context"
	"errors"
	"maps"

	auditsdk "github.com/domainry/domainry-audit-sdk"
	"github.com/domainry/domainry-audit-sdk/contract"
	"github.com/domainry/domainry-audit-sdk/modulehost"
	actioncontract "github.com/domainry/domainry-foundation/action"
	"github.com/domainry/domainry-foundation/modulehttp"
	"github.com/domainry/domainry-foundation/secrets"
	monitoring "github.com/domainry/domainry-monitoring-sdk/modulehost"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type recordAuditFactory struct{ auditsdk.Factory }

type auditModuleBinding interface {
	auditsdk.Binding
	auditsdk.ApplicationHostBinder
	modulehttp.Provider
	actioncontract.Provider
	MonitoringProvider() monitoring.Provider
}

type recordAuditBinding struct{ auditModuleBinding }

func (f recordAuditFactory) OpenModule(ctx context.Context, ref auditsdk.ApplicationRef, host modulehost.Host) (auditsdk.Binding, error) {
	binding, err := f.Factory.OpenModule(ctx, ref, host)
	if err != nil {
		return nil, err
	}
	module, ok := binding.(auditModuleBinding)
	if !ok {
		return nil, errors.Join(errors.New("Audit module lacks the required application binding"), binding.Close(ctx))
	}
	return recordAuditBinding{auditModuleBinding: module}, nil
}

func (b recordAuditBinding) PreparedAppender() contract.PreparedAppender {
	return recordAuditAppender{PreparedAppender: b.auditModuleBinding.PreparedAppender()}
}

// Runtime sends canonical record snapshots through PreparedAppender for
// both standalone and transactional writes. Keep persistence and read APIs
// with the Audit module and remove private payloads from its evidence.
type recordAuditAppender struct{ contract.PreparedAppender }

func (a recordAuditAppender) AppendPrepared(ctx context.Context, event contract.Event) (contract.Event, error) {
	return a.PreparedAppender.AppendPrepared(ctx, redactRecordAudit(event))
}

func (a recordAuditAppender) AppendPreparedWithin(ctx context.Context, tx contract.Transaction, event contract.Event) (contract.Event, error) {
	return a.PreparedAppender.AppendPreparedWithin(ctx, tx, redactRecordAudit(event))
}

func redactRecordAudit(event contract.Event) contract.Event {
	if event.Family == contract.EventFamilyRuntimeSecurity {
		// The Runtime puts the caller's raw URL path in the audit event.
		// The access event already carries the route pattern and trace ID.
		event.Metadata = redactRecordFields(event.Metadata, []string{"path"})
	}
	var fields []string
	switch event.ObjectKey {
	case recording.VoiceEmbeddingObject:
		fields = []string{recording.FieldVoiceVector}
	case recording.PersonMemoryObject:
		fields = []string{recording.FieldMemoryContent}
	case recording.RecordingSummaryObject, recording.ActionItemObject:
		fields = []string{recording.FieldText}
	case recording.NoteCheckpointObject:
		fields = []string{recording.FieldNoteCheckpointPayload, recording.FieldNoteCheckpointContacts}
	case recording.ContactObject:
		fields = []string{recording.FieldName, recording.FieldNotes}
	case recording.SceneObject:
		fields = []string{recording.FieldName}
	case recording.ObjectKey:
		fields = []string{recording.FieldTitle}
	case recording.OccasionObject:
		fields = []string{recording.FieldTitle, recording.FieldLocation, recording.FieldNotes}
	case recording.TranscriptSegmentObject:
		fields = []string{recording.FieldText, recording.FieldModelText}
	default:
		return event
	}
	event.Before = redactRecordFields(event.Before, fields)
	event.After = redactRecordFields(event.After, fields)
	return event
}

func redactRecordFields(snapshot map[string]any, fields []string) map[string]any {
	var clean map[string]any
	for _, field := range fields {
		if _, exists := snapshot[field]; !exists {
			continue
		}
		if clean == nil {
			clean = maps.Clone(snapshot)
		}
		clean[field] = secrets.Redacted
	}
	if clean == nil {
		return snapshot
	}
	return clean
}
