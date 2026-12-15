package recording

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/domainry/domainry-foundation/mutation"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type deletionActionProbe struct {
	runtimeengine.Engine
	requests []runtimeengine.ActionRequest
	errors   []error
}

func (engine *deletionActionProbe) InvokeAction(_ context.Context, request runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	err := engine.errors[len(engine.requests)]
	engine.requests = append(engine.requests, request)
	if err != nil {
		return runtimeengine.ActionResult{}, err
	}
	return runtimeengine.ActionResult{Output: map[string]any{recording.FieldStatus: recording.DeletionComplete}}, nil
}

type deletionSQLStateError string

func (err deletionSQLStateError) Error() string    { return "database rejected the transaction" }
func (err deletionSQLStateError) SQLState() string { return string(err) }

func TestDeletionActionRetriesOnlyKnownSerializationRollback(t *testing.T) {
	request := runtimeengine.ActionRequest{
		ActionKey: recording.DeleteContact, ObjectKey: recording.ContactObject, IdempotencyKey: "original-key",
		Input: recording.ContactDeletionRequest{ContactID: "contact-id", Confirm: true},
	}
	serialization := &runtimeengine.Error{Cause: mutation.TransactionTransient(
		recording.ContactObject, "contact-id", mutation.TransactionTransientSerializationFailure, nil,
	)}
	lockingRead := &runtimeengine.Error{Cause: deletionSQLStateError("40001")}
	commitUnknown := mutation.TransactionCommitUnknown(recording.ContactObject, "contact-id", lockingRead)
	otherError := errors.New("delete failed")
	for _, tc := range []struct {
		name     string
		errors   []error
		want     error
		canceled bool
	}{
		{name: "retry uses the receipt", errors: []error{serialization, nil}},
		{name: "retry unwraps a serialized locking read", errors: []error{lockingRead, nil}},
		{name: "more than one rollback", errors: []error{serialization, lockingRead, nil}},
		{name: "retry is bounded", errors: []error{serialization, lockingRead, serialization}, want: serialization},
		{name: "other errors are preserved", errors: []error{otherError}, want: otherError},
		{name: "unknown commit outcome is preserved", errors: []error{commitUnknown}, want: commitUnknown},
		{name: "canceled request is not retried", errors: []error{serialization}, want: serialization, canceled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			engine := &deletionActionProbe{errors: tc.errors}
			result, err := invokeDeletionAction(ctx, engine, request)
			if err != tc.want || len(engine.requests) != len(tc.errors) {
				t.Fatalf("unexpected invocation count %d or error %v", len(engine.requests), err)
			}
			for _, invoked := range engine.requests {
				if !reflect.DeepEqual(invoked, request) {
					t.Fatal("deletion request changed between invocations")
				}
			}
			if err == nil && result.Output[recording.FieldStatus] != recording.DeletionComplete {
				t.Fatal("deletion receipt was lost")
			}
		})
	}
}
