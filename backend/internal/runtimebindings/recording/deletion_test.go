package recording

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type cleanupLogExecution struct {
	runtimeext.ActionExecution
}

type deletionReceiptProbe struct {
	runtimeext.ActionExecution
	listed, locked runtimeext.Record
	lockCount      int
}

type recordingDeletionStepProbe struct {
	runtimeext.ActionExecution
	rows      map[string]runtimeext.RecordQueryResult
	mutations []runtimeext.RecordMutation
}

func (probe *recordingDeletionStepProbe) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	return probe.rows[query.ObjectKey], nil
}

func (probe *recordingDeletionStepProbe) ApplyRecordMutation(_ context.Context, mutation runtimeext.RecordMutation) (runtimeext.RecordMutationResult, error) {
	probe.mutations = append(probe.mutations, mutation)
	return runtimeext.RecordMutationResult{}, nil
}

func TestRecordingDeletionSkipsEmptyStagesAndCommitsOneMutationStage(t *testing.T) {
	probe := &recordingDeletionStepProbe{
		rows: map[string]runtimeext.RecordQueryResult{
			recording.TranscriptSegmentObject: {Records: []runtimeext.Record{{ID: "segment"}}},
			recording.TranscriptObject:        {Records: []runtimeext.Record{{ID: "transcript"}}},
		},
	}
	binding := deletionBinding{exec: probe}
	next, complete, err := binding.CleanDeletionStep(t.Context(), recording.DeletionState{Step: 1})
	if err != nil {
		t.Fatal(err)
	}
	if complete || next != 11 || len(probe.mutations) != 1 || probe.mutations[0].ObjectKey != recording.TranscriptSegmentObject {
		t.Fatalf("expected to stop at the first mutation boundary, got next=%d complete=%t mutations=%v", next, complete, probe.mutations)
	}
	probe.mutations = nil
	next, complete, err = binding.CleanDeletionStep(t.Context(), recording.DeletionState{Step: next})
	if err != nil || complete || next != 12 || len(probe.mutations) != 1 || probe.mutations[0].ObjectKey != recording.TranscriptObject {
		t.Fatalf("expected an independent transcript deletion after the segment batch, got next=%d complete=%t mutations=%v err=%v", next, complete, probe.mutations, err)
	}
	probe.rows[recording.TranscriptSegmentObject] = runtimeext.RecordQueryResult{
		Records: []runtimeext.Record{{ID: "segment"}}, NextCursor: "more-segments",
	}
	probe.mutations = nil
	next, complete, err = binding.CleanDeletionStep(t.Context(), recording.DeletionState{Step: 10})
	if err != nil || complete || next != 10 || len(probe.mutations) != 1 || probe.mutations[0].ObjectKey != recording.TranscriptSegmentObject {
		t.Fatalf("expected another committed segment batch before advancing, got next=%d complete=%t mutations=%v err=%v", next, complete, probe.mutations, err)
	}
}

func (*deletionReceiptProbe) Principal() runtimeext.Principal {
	return runtimeext.Principal{UserID: "owner"}
}

func TestRetrySequenceCheckedBeforeAndAfterLocking(t *testing.T) {
	const target = "rec_0123456789abcdef0123456789abcdef"
	for _, contact := range []bool{false, true} {
		for _, listed := range []int64{4, 5} {
			t.Run(fmt.Sprintf("contact=%t/listed=%d", contact, listed), func(t *testing.T) {
				field := recording.FieldDeletionRecording
				if contact {
					field = recording.FieldDeletionContact
				}
				row := func(sequence int64) runtimeext.Record {
					return runtimeext.Record{ID: "receipt", UpdatedAt: time.Now().Add(-time.Hour).Format(time.RFC3339Nano),
						Fields: map[string]any{field: target, recording.FieldStatus: string(recording.Deleting), recording.FieldDeletionSequence: sequence}}
				}
				probe := &deletionReceiptProbe{listed: row(listed), locked: row(5)}
				binding := deletionBinding{exec: probe}
				var err error
				if contact {
					_, err = (contactDeletionBinding{binding}).BeginContactDeletion(t.Context(), target, 4)
				} else {
					_, err = binding.RequestDeletion(t.Context(), target, 4)
				}
				if err != nil || (probe.lockCount == 1) != (listed == 4) {
					t.Fatalf("locks=%d err=%v", probe.lockCount, err)
				}
			})
		}
	}
}

func (probe *deletionReceiptProbe) QueryRecords(_ context.Context, query runtimeext.RecordQuery) (runtimeext.RecordQueryResult, error) {
	switch query.Operation {
	case runtimeext.QueryList:
		return runtimeext.RecordQueryResult{Records: []runtimeext.Record{probe.listed}}, nil
	case runtimeext.QueryGetForUpdate:
		probe.lockCount++
		return runtimeext.RecordQueryResult{Records: []runtimeext.Record{probe.locked}}, nil
	default:
		return runtimeext.RecordQueryResult{}, fmt.Errorf("unexpected deletion query %s", query.Operation)
	}
}

func TestExistingDeletionReceiptLocksOnlyToRecheckStalledWork(t *testing.T) {
	const target = "rec_0123456789abcdef0123456789abcdef"
	for _, contact := range []bool{true, false} {
		for _, tc := range []struct {
			name, status, expected string
			age                    time.Duration
			locks                  int
		}{
			{name: "active", status: string(recording.Deleting), expected: string(recording.Deleting)},
			{name: "complete", status: recording.DeletionComplete, expected: recording.DeletionComplete, age: time.Hour},
			{name: "stalled then completed", status: string(recording.Deleting), expected: recording.DeletionComplete, age: time.Hour, locks: 1},
		} {
			t.Run(fmt.Sprintf("contact=%t/%s", contact, tc.name), func(t *testing.T) {
				targetField := recording.FieldDeletionRecording
				if contact {
					targetField = recording.FieldDeletionContact
				}
				probe := &deletionReceiptProbe{
					listed: runtimeext.Record{ID: "receipt", UpdatedAt: time.Now().Add(-tc.age).Format(time.RFC3339Nano),
						Fields: map[string]any{targetField: target, recording.FieldStatus: tc.status}},
					locked: runtimeext.Record{ID: "receipt",
						Fields: map[string]any{targetField: target, recording.FieldStatus: recording.DeletionComplete}},
				}
				binding := deletionBinding{exec: probe}
				var id, status string
				var err error
				if contact {
					var receipt recording.ContactDeletionReceipt
					receipt, err = (contactDeletionBinding{binding}).BeginContactDeletion(t.Context(), target, 0)
					id, status = receipt.ContactID, receipt.Status
				} else {
					var receipt recording.DeletionReceipt
					receipt, err = binding.RequestDeletion(t.Context(), target, 0)
					id, status = receipt.RecordingID, receipt.Status
				}
				if err != nil || id != target || status != tc.expected || probe.lockCount != tc.locks {
					t.Fatalf("unexpected receipt (%q, %q), lock count %d, error: %v", id, status, probe.lockCount, err)
				}
			})
		}
	}
}

func (cleanupLogExecution) Identity() runtimeext.ExecutionIdentity {
	return runtimeext.ExecutionIdentity{ActionKey: recording.AdvanceRecordingDeletion, ExecutionID: "op-example", RecordID: "deletion-example"}
}

func TestCleanupFailureLogRetainsCodeAndOmitsPrivateCause(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	t.Cleanup(zap.ReplaceGlobals(zap.New(core)))
	const message = "暂时无法清理录音文件。"
	err := fmt.Errorf("private operation detail: %w", &runtimeext.BusinessError{
		Class: runtimeext.BusinessErrorUnavailable, Code: recording.CodeAudioStorage,
		Message: message, Cause: errors.New("private source path"),
	})
	logCleanupFailure(t.Context(), cleanupLogExecution{}, "audio_file", message, err, zap.Int64("sequence", 16))
	logCleanupFailure(t.Context(), cleanupLogExecution{}, "audio_file", message, nil)

	entries := logs.FilterMessage("recorder_cleanup_failed").All()
	if len(entries) != 1 {
		t.Fatalf("expected one cleanup failure, got %d", len(entries))
	}
	fields := entries[0].ContextMap()
	if fields["error_code"] != recording.CodeAudioStorage || fields["error_message"] != message ||
		fields["action_execution_id"] != "op-example" || fields["stage"] != "audio_file" || fields["sequence"] != int64(16) {
		t.Fatalf("cleanup log lost evidence: %+v", fields)
	}
	for _, value := range fields {
		if value == "private operation detail" || value == "private source path" {
			t.Fatal("private error detail was written to the log")
		}
	}
}
