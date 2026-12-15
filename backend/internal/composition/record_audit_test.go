package composition

import (
	"context"
	"testing"

	"github.com/domainry/domainry-audit-sdk/contract"
	"github.com/domainry/domainry-foundation/secrets"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type preparedAuditEcho struct{}

func (preparedAuditEcho) AppendPrepared(_ context.Context, event contract.Event) (contract.Event, error) {
	return event, nil
}

func (preparedAuditEcho) AppendPreparedWithin(_ context.Context, _ contract.Transaction, event contract.Event) (contract.Event, error) {
	return event, nil
}

func TestRuntimeSecurityAuditRedactsRawPathAndPreservesDecision(t *testing.T) {
	appender := recordAuditAppender{PreparedAppender: preparedAuditEcho{}}
	event := contract.Event{
		Family: contract.EventFamilyRuntimeSecurity, Event: "auth_tenant_denied", ObjectKey: "auth",
		ActorID: "actor", Metadata: map[string]any{
			"path": "/api/recordings/private-value", "target_tenant_id": "target",
			"method": "GET", "request_id": "request",
		},
	}
	for _, safe := range []func() (contract.Event, error){
		func() (contract.Event, error) { return appender.AppendPrepared(t.Context(), event) },
		func() (contract.Event, error) { return appender.AppendPreparedWithin(t.Context(), nil, event) },
	} {
		snapshot, err := safe()
		if err != nil || snapshot.Metadata["path"] != secrets.Redacted ||
			snapshot.Metadata["target_tenant_id"] != "target" || snapshot.Metadata["method"] != "GET" ||
			snapshot.Metadata["request_id"] != "request" || snapshot.ActorID != "actor" || snapshot.Event != event.Event {
			t.Fatalf("runtime security evidence was not sanitized: %+v, %v", snapshot, err)
		}
	}
	if event.Metadata["path"] != "/api/recordings/private-value" {
		t.Fatal("redaction mutated the original security event")
	}
}

func TestVoiceAuditRedactsCanonicalEmbeddingSnapshots(t *testing.T) {
	appender := recordAuditAppender{PreparedAppender: preparedAuditEcho{}}
	event := contract.Event{
		ObjectKey: recording.VoiceEmbeddingObject, RecordID: "embedding",
		Before: map[string]any{recording.FieldVoiceVector: "old vector"},
		After:  map[string]any{recording.FieldVoiceVector: "new vector", recording.FieldEnrollment: "enrollment"},
	}
	for _, appendEvent := range []func(context.Context, contract.Event) (contract.Event, error){
		appender.AppendPrepared,
		func(ctx context.Context, event contract.Event) (contract.Event, error) {
			return appender.AppendPreparedWithin(ctx, nil, event)
		},
	} {
		safe, err := appendEvent(t.Context(), event)
		if err != nil || safe.Before[recording.FieldVoiceVector] != secrets.Redacted ||
			safe.After[recording.FieldVoiceVector] != secrets.Redacted || safe.After[recording.FieldEnrollment] != "enrollment" {
			t.Fatalf("audit evidence was not sanitized: %v", err)
		}
	}
	if event.Before[recording.FieldVoiceVector] != "old vector" || event.After[recording.FieldVoiceVector] != "new vector" {
		t.Fatal("audit redaction mutated the original snapshot")
	}
}

func TestTranscriptAuditRedactsOriginalAndEditedText(t *testing.T) {
	event := contract.Event{
		ObjectKey: recording.TranscriptSegmentObject, RecordID: "segment",
		Before: map[string]any{recording.FieldText: "old speech", recording.FieldModelText: "model speech"},
		After:  map[string]any{recording.FieldText: "new speech", recording.FieldModelText: "model speech", recording.FieldStartMS: 1234},
	}
	safe := redactRecordAudit(event)
	for _, snapshot := range []map[string]any{safe.Before, safe.After} {
		if snapshot[recording.FieldText] != secrets.Redacted || snapshot[recording.FieldModelText] != secrets.Redacted {
			t.Fatal("audit retained transcript text")
		}
	}
	if safe.After[recording.FieldStartMS] != 1234 || event.After[recording.FieldText] != "new speech" {
		t.Fatal("redaction removed timing evidence or changed the original record")
	}
}

func TestContactAuditRedactsNameAndNotes(t *testing.T) {
	event := contract.Event{
		ObjectKey: recording.ContactObject, RecordID: "contact-fixture",
		Before: map[string]any{recording.FieldName: "联系人", recording.FieldNotes: "私人备注", recording.FieldStatus: recording.ContactActive},
		After:  map[string]any{recording.FieldName: "联系人", recording.FieldNotes: "私人备注", recording.FieldStatus: string(recording.Deleting)},
	}
	safe := redactRecordAudit(event)
	for _, snapshot := range []map[string]any{safe.Before, safe.After} {
		if snapshot[recording.FieldName] != secrets.Redacted || snapshot[recording.FieldNotes] != secrets.Redacted {
			t.Fatal("audit retained private contact data")
		}
	}
	if safe.After[recording.FieldStatus] != string(recording.Deleting) || event.After[recording.FieldName] != "联系人" {
		t.Fatal("redaction lost the status change or modified the source record")
	}
}

func TestSceneAuditRedactsNameAndPreservesRecordIdentity(t *testing.T) {
	event := contract.Event{
		ObjectKey: recording.SceneObject, RecordID: "scene-fixture", ActorID: "owner-fixture",
		Before: map[string]any{recording.FieldName: "原场景名称"},
		After:  map[string]any{recording.FieldName: "新场景名称"},
	}
	safe := redactRecordAudit(event)
	if safe.Before[recording.FieldName] != secrets.Redacted || safe.After[recording.FieldName] != secrets.Redacted {
		t.Fatal("audit retained the scene name")
	}
	if safe.RecordID != event.RecordID || safe.ActorID != event.ActorID || event.After[recording.FieldName] != "新场景名称" {
		t.Fatal("redaction changed the record evidence or original fields")
	}
}

func TestOccasionAuditRedactsDetailsAndPreservesSceneAndTime(t *testing.T) {
	details := map[string]any{
		recording.FieldTitle: "私密场合名称", recording.FieldLocation: "私密地点", recording.FieldNotes: "私密备注",
		recording.FieldScene: "scene-fixture", recording.FieldStartsAt: int64(1200),
	}
	event := contract.Event{ObjectKey: recording.OccasionObject, RecordID: "occasion-fixture", Before: details, After: details}
	safe := redactRecordAudit(event)
	for _, snapshot := range []map[string]any{safe.Before, safe.After} {
		for _, field := range []string{recording.FieldTitle, recording.FieldLocation, recording.FieldNotes} {
			if snapshot[field] != secrets.Redacted || details[field] == secrets.Redacted {
				t.Fatalf("occasion field %s was not safely redacted", field)
			}
		}
		if snapshot[recording.FieldScene] != details[recording.FieldScene] ||
			snapshot[recording.FieldStartsAt] != details[recording.FieldStartsAt] || safe.RecordID != event.RecordID {
			t.Fatal("occasion audit lost its scene, time or record reference")
		}
	}
}

func TestRecordingAuditRedactsTitleAndPreservesOccasionAndStatus(t *testing.T) {
	event := contract.Event{
		ObjectKey: recording.ObjectKey, RecordID: "recording-fixture", ActorID: "owner-fixture",
		Before: map[string]any{recording.FieldTitle: "私人录音标题", recording.FieldStatus: string(recording.Succeeded)},
		After: map[string]any{recording.FieldTitle: "私人录音标题", recording.FieldStatus: string(recording.Succeeded),
			recording.FieldOccasion: "recorded-occasion", recording.FieldLength: int64(3000)},
	}
	safe := redactRecordAudit(event)
	for _, snapshot := range []map[string]any{safe.Before, safe.After} {
		if snapshot[recording.FieldTitle] != secrets.Redacted || snapshot[recording.FieldStatus] != string(recording.Succeeded) {
			t.Fatal("recording audit exposed its title or lost its status")
		}
	}
	if safe.After[recording.FieldOccasion] != "recorded-occasion" || safe.After[recording.FieldLength] != int64(3000) ||
		safe.ActorID != event.ActorID || event.After[recording.FieldTitle] != "私人录音标题" {
		t.Fatal("recording audit lost source evidence or changed the original record")
	}
}
