package recording

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type failedTranscriptEngine struct {
	runtimeengine.Engine
	status recording.Status
}

func (e failedTranscriptEngine) Get(_ context.Context, object, id string) (runtimeengine.Record, error) {
	return runtimeengine.Record{ObjectKey: object, ID: id, Fields: map[string]any{
		recording.FieldStatus: string(e.status), recording.FieldFailure: recording.CodeInferenceTimeout,
		recording.FieldAttempts: int64(1),
	}}, nil
}

func TestTranscriptExposesFailureExplanationOnlyForAFailedAttempt(t *testing.T) {
	for _, status := range []recording.Status{recording.Failed, recording.Queued} {
		t.Run(string(status), func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/recordings/rec_a/transcript", nil)
			request.SetPathValue("id", "rec_a")
			writer := httptest.NewRecorder()
			readTranscript(writer, request, failedTranscriptEngine{status: status}, "worker", nil)
			var response transcriptPage
			if err := json.Unmarshal(writer.Body.Bytes(), &response); writer.Code != http.StatusOK || err != nil {
				t.Fatalf("failed to read transcript state: %d %v", writer.Code, err)
			}
			if status == recording.Failed {
				failure := recording.PublicFailure(recording.CodeInferenceTimeout)
				if response.FailureCode != failure.Code || response.FailureMessage != failure.Message {
					t.Fatalf("failure details do not match: %#v", response)
				}
			} else if response.FailureCode != "" || response.FailureMessage != "" {
				t.Fatalf("queued attempt showed an old failure: %#v", response)
			}
		})
	}
}

type retryTranscriptEngine struct {
	runtimeengine.Engine
	request runtimeengine.ActionRequest
}

func (e *retryTranscriptEngine) InvokeAction(_ context.Context, request runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	e.request = request
	return runtimeengine.ActionResult{}, nil
}

func TestTranscriptRetryReceiptsAreScopedToTheAuthenticatedAccount(t *testing.T) {
	retry := func(tenant, user, recordingID string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/recordings/"+recordingID+"/transcript/retry", strings.NewReader(`{"expected_attempt":2}`))
		request.SetPathValue("id", recordingID)
		principal := identity.Principal{Known: true, TenantID: tenant, UserID: user}
		request = request.WithContext(identity.WithRequestIdentity(request.Context(), identity.RequestIdentity{Principal: principal}))
		writer, engine := httptest.NewRecorder(), &retryTranscriptEngine{}
		retryTranscript(writer, request, engine)
		input, typed := engine.request.Input.(recording.RetryAnalysisRequest)
		if writer.Code != http.StatusAccepted || engine.request.ActionKey != recording.RetryAnalysis || engine.request.RecordID != "" ||
			!typed || input.RecordingID != recordingID || input.ExpectedAttempt != 2 || engine.request.IdempotencyKey == "" {
			t.Fatalf("unexpected retry command or response: %d, %+v", writer.Code, engine.request)
		}
		return engine.request.IdempotencyKey
	}

	key := retry("tenant-a", "owner", "rec_a")
	if key != retry("tenant-a", "owner", "rec_a") || key == retry("tenant-a", "other", "rec_a") ||
		key == retry("tenant-b", "owner", "rec_a") || key == retry("tenant-a", "owner", "rec_b") {
		t.Fatal("retry receipts must be stable for replays and distinct across accounts and targets")
	}
}
