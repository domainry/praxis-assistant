package recording

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	identity "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

type uploadProbe struct {
	runtimeengine.Engine
	request runtimeengine.ActionRequest
}

func (p *uploadProbe) InvokeAction(_ context.Context, request runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	p.request = request
	return runtimeengine.ActionResult{Output: map[string]any{recording.RecordingID: "recording-a", recording.FieldSavedAt: int64(1796942400000)}}, nil
}

type mediaProbe struct{ captured string }

func (*mediaProbe) SourceLimit() int64 { return 32 }
func (*mediaProbe) FileUploadProgress(context.Context, string, string, string) (recording.FileUploadProgress, error) {
	return recording.FileUploadProgress{}, nil
}
func (*mediaProbe) ReviewFileUploadDiscard(context.Context, string, string, string) (recording.FileUploadDiscardVersion, error) {
	return recording.FileUploadDiscardVersion{}, nil
}
func (*mediaProbe) DiscardFileUpload(context.Context, string, string, string, string) error {
	return nil
}
func (m *mediaProbe) PutFileUploadChunk(_ context.Context, tenant, owner, _ string, _ recording.FileUploadChunk, audio io.Reader) error {
	content, err := io.ReadAll(audio)
	m.captured = tenant + "/" + owner + "/" + string(content)
	return err
}
func (*mediaProbe) PrepareFileUpload(context.Context, string, string, string, recording.CompleteFileUpload) (recording.PreparedFileUpload, error) {
	return recording.PreparedFileUpload{Audio: recording.Audio{DurationMS: 1000}}, nil
}
func (*mediaProbe) ClearFileUpload(string, string, string) error { return nil }

func TestCommandStagesAudioOnlyForPermittedOwnerAndUsesTypedAction(t *testing.T) {
	engine, media := &uploadProbe{}, &mediaProbe{}
	router := http.NewServeMux()
	MountFileUpload(router, engine, media)
	const path = "/api/recording-uploads/test-recording-a-001"
	newRequest := func(method, path, body string, permitted bool) *http.Request {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		principal := identity.Principal{Known: true, TenantID: "tenant-a", UserID: "owner-a"}
		if permitted {
			operation := identity.Action("save_audio")
			principal.AccessBundle = &identity.AccessBundle{ContractVersion: identity.CurrentPolicyBundleVersion,
				FunctionGrants: []identity.FunctionGrant{{Resource: recording.ObjectKey, Action: operation, Effect: identity.EffectAllow}},
				DataPolicies: []identity.DataPolicy{{Key: recording.SaveAudio, Resource: recording.ObjectKey, Action: operation, Effect: identity.EffectAllow,
					DataScopes: []identity.DataScope{identity.DataScopeOwner}}},
			}
		}
		return request.WithContext(identity.WithRequestIdentity(request.Context(), identity.RequestIdentity{Principal: principal}))
	}
	newChunk := func(body, size string, permitted bool) *http.Request {
		request := newRequest(http.MethodPut, path+"/chunks/0", body, permitted)
		request.Header.Set("Content-Type", "application/octet-stream")
		request.Header.Set("X-Audio-File-Bytes", size)
		request.Header.Set("X-Audio-SHA256", strings.Repeat("a", 64))
		return request
	}
	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, newChunk("incoming", "8", false))
	if denied.Code != http.StatusForbidden || media.captured != "" {
		t.Fatalf("denied upload reached staging or returned %d", denied.Code)
	}
	oversized := httptest.NewRecorder()
	router.ServeHTTP(oversized, newChunk(strings.Repeat("x", 33), "33", true))
	if oversized.Code != http.StatusRequestEntityTooLarge || media.captured != "" {
		t.Fatalf("oversized upload reached staging or returned %d", oversized.Code)
	}
	accepted := httptest.NewRecorder()
	router.ServeHTTP(accepted, newChunk("incoming", "8", true))
	if accepted.Code != http.StatusOK || media.captured != "tenant-a/owner-a/incoming" || engine.request.ActionKey != "" {
		t.Fatalf("status %d, staged %q, response %s", accepted.Code, media.captured, accepted.Body.String())
	}
	completed := httptest.NewRecorder()
	router.ServeHTTP(completed, newRequest(http.MethodPost, path+"/complete", `{"title":"Demo","file_bytes":8}`, true))
	if completed.Code != http.StatusCreated {
		t.Fatalf("complete status %d: %s", completed.Code, completed.Body.String())
	}
	input, typed := engine.request.Input.(recording.NewRecording)
	if !typed || input.Title != "Demo" || input.Source != recording.SourceFile || engine.request.ActionKey != recording.SaveAudio ||
		!strings.HasPrefix(engine.request.IdempotencyKey, "recorder-") {
		t.Fatalf("unexpected Action invocation: %+v", engine.request)
	}
}
