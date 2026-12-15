package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/domainry/domainry-foundation/telemetry"
	identitysdk "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestProjectRoutesPublishTemplatesToOuterInstrumentation(t *testing.T) {
	router := NewRouter(nil, nil, nil, nil, "worker-a", false, nil, nil)
	principal := identitysdk.Principal{Known: true, TenantID: "workspace-one", UserID: "user-one"}
	var observation telemetry.HTTPServerObservation
	handler := telemetry.HTTPServerMiddleware(telemetry.HTTPServerConfig{
		Observe: func(event telemetry.HTTPServerObservation) { observation = event },
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Runtime keeps observing its own copy after resolving the workspace.
		r.Pattern = r.Method + " /"
		ctx := identitysdk.WithRequestIdentity(r.Context(), identitysdk.RequestIdentity{Principal: principal})
		router.ServeHTTP(w, r.WithContext(ctx))
	}))
	for _, entry := range []struct {
		method string
		target string
		route  string
		status int
	}{
		{http.MethodGet, "/api/project/status", "/api/project/status", http.StatusOK},
		{http.MethodHead, "/api/project/status", "/api/project/status", http.StatusOK},
		{http.MethodGet, "/api/recordings/private-id/transcript?search=private-query", "/api/recordings/{id}/transcript", http.StatusForbidden},
		{http.MethodGet, "/api/private-path?search=private-query", "/", http.StatusNotFound},
		{http.MethodPut, "/api/project/status", "/", http.StatusMethodNotAllowed},
	} {
		t.Run(entry.method+" "+entry.target, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(entry.method, entry.target, nil))
			if response.Code != entry.status || observation.Status != entry.status || observation.Route != entry.route {
				t.Fatalf("HTTP status = %d, observation = %+v, want status %d and route %q", response.Code, observation, entry.status, entry.route)
			}
		})
	}
}

func TestProjectStatusRequiresWorkspaceSession(t *testing.T) {
	router := NewRouter(nil, nil, nil, nil, "worker-a", false, nil, nil)
	for _, current := range []struct {
		name      string
		principal *identitysdk.Principal
		status    int
		body      string
	}{
		{"anonymous", nil, http.StatusUnauthorized, `"code":"auth.token_required"`},
		{"no user", &identitysdk.Principal{Known: true, TenantID: "workspace-one"}, http.StatusUnauthorized, `"code":"auth.token_required"`},
		{"no workspace", &identitysdk.Principal{Known: true, UserID: "user-one"}, http.StatusForbidden, `"code":"backend.tenant_scope_required"`},
		{"temporary password", &identitysdk.Principal{Known: true, TenantID: "workspace-one", UserID: "user-one", MustChangePassword: true}, http.StatusForbidden, `"code":"auth.password_change_required"`},
		{"workspace member", &identitysdk.Principal{Known: true, TenantID: "workspace-one", UserID: "user-one"}, http.StatusOK, `"project_key":"verdent_recorder"`},
	} {
		t.Run(current.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/project/status", nil)
			if current.principal != nil {
				request = request.WithContext(identitysdk.WithRequestIdentity(request.Context(), identitysdk.RequestIdentity{Principal: *current.principal}))
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != current.status || !strings.Contains(response.Body.String(), current.body) {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

func TestOverlapReviewRequiresRecordingReadAndAPlaybackPosition(t *testing.T) {
	router := NewRouter(nil, nil, func(context.Context, string, recording.AnalysisInput, int64) (recording.OverlapReview, error) {
		t.Error("invalid or unauthorized request reached inference")
		return recording.OverlapReview{}, nil
	}, nil, "worker-a", false, nil, nil)
	for _, trial := range []struct {
		name      string
		principal *identitysdk.Principal
		body      string
		status    int
	}{
		{"anonymous", nil, `{"at_ms":0}`, http.StatusUnauthorized},
		{"missing recording permission", &identitysdk.Principal{Known: true, TenantID: "tenant-one", UserID: "one"}, `{"at_ms":0}`, http.StatusForbidden},
		{"missing position", permittedRecorder(), `{}`, http.StatusBadRequest},
		{"negative position", permittedRecorder(), `{"at_ms":-1}`, http.StatusBadRequest},
		{"client-selected audio owner", permittedRecorder(), `{"at_ms":0,"owner":"another"}`, http.StatusBadRequest},
	} {
		t.Run(trial.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/recordings/recording-one/overlap-review", strings.NewReader(trial.body))
			if trial.principal != nil {
				request = request.WithContext(identitysdk.WithRequestIdentity(request.Context(), identitysdk.RequestIdentity{Principal: *trial.principal}))
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != trial.status {
				t.Fatalf("status=%d, want %d, body=%s", response.Code, trial.status, response.Body.String())
			}
		})
	}
}

type recordingListProbe struct {
	runtimeengine.Engine
	query  runtimeengine.Query
	object string
	calls  int
}

func (e *recordingListProbe) List(_ context.Context, object string, query runtimeengine.Query) (runtimeengine.Page, error) {
	e.object, e.query = object, query
	e.calls++
	var pagination runtimeengine.PageInfo
	if err := json.Unmarshal([]byte(`{"offset":{"page":76,"page_size":20,"total":1540,"has_next":true}}`), &pagination); err != nil {
		return runtimeengine.Page{}, err
	}
	return runtimeengine.Page{
		Items: []runtimeengine.Record{{ID: "recording-1500", Fields: map[string]any{
			recording.FieldTitle: "复盘会议", recording.FieldSource: "file", recording.FieldStatus: string(recording.Queued),
			recording.FieldLength: int64(3200), recording.FieldSavedAt: "2026-12-11T01:20:00Z",
		}}},
		PageInfo: pagination,
	}, nil
}

func TestRecordingListUsesScopedRuntimePagination(t *testing.T) {
	engine := &recordingListProbe{}
	router := NewRouter(engine, nil, nil, nil, "worker-a", false, nil, nil)
	for _, current := range []struct {
		name      string
		principal *identitysdk.Principal
		url       string
		want      int
	}{
		{name: "anonymous", url: "/api/recordings", want: http.StatusUnauthorized},
		{name: "without feature grant", principal: &identitysdk.Principal{Known: true, TenantID: "tenant-one", UserID: "one"}, url: "/api/recordings", want: http.StatusForbidden},
		{name: "deep page", principal: permittedRecorder(), url: "/api/recordings?page=76", want: http.StatusOK},
		{name: "bad page", principal: permittedRecorder(), url: "/api/recordings?page=-1", want: http.StatusBadRequest},
	} {
		t.Run(current.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, current.url, nil)
			if current.principal != nil {
				req = req.WithContext(identitysdk.WithRequestIdentity(req.Context(), identitysdk.RequestIdentity{Principal: *current.principal}))
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != current.want {
				t.Fatalf("status = %d, want %d; %s", response.Code, current.want, response.Body.String())
			}
			if current.want == http.StatusOK {
				var selected struct {
					Items   []struct{ ID string }
					Page    int
					Total   int
					HasNext bool `json:"has_next"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &selected); err != nil || selected.Page != 76 || selected.Total != 1540 || !selected.HasNext || len(selected.Items) != 1 || selected.Items[0].ID != "recording-1500" {
					t.Fatalf("unexpected deep page: %s", response.Body.String())
				}
			}
		})
	}
	if engine.calls != 1 || engine.object != recording.ObjectKey || engine.query.Pagination.Offset == nil || engine.query.Pagination.Offset.Page != 76 || engine.query.Pagination.Offset.PageSize != 20 {
		t.Fatalf("unexpected Runtime delegation: calls=%d object=%q query=%+v", engine.calls, engine.object, engine.query)
	}
}

func TestRecordingReadGrantCannotWriteRecordingOrVoiceprint(t *testing.T) {
	router := NewRouter(nil, nil, nil, nil, "worker-a", false, nil, nil)
	for _, current := range []struct{ method, path string }{
		{http.MethodPut, "/api/recordings/recording-a/transcript/text"},
		{http.MethodPut, "/api/recordings/recording-a/occasion-ranges"},
		{http.MethodPut, "/api/recordings/recording-a/speaker-label"},
		{http.MethodPost, "/api/recordings/recording-a/transcript/retry"},
		{http.MethodDelete, "/api/recordings/recording-a"},
		{http.MethodDelete, "/api/contacts/contact-a"},
		{http.MethodPut, "/api/contacts/contact-a/voice-consent/revoke"},
		{http.MethodPut, "/api/contacts/contact-a/voiceprints/purge"},
	} {
		t.Run(current.method+" "+current.path, func(t *testing.T) {
			request := httptest.NewRequest(current.method, current.path, strings.NewReader(`{}`))
			request = request.WithContext(identitysdk.WithRequestIdentity(request.Context(), identitysdk.RequestIdentity{Principal: *permittedRecorder()}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden {
				t.Fatalf("read grant reached a write route: %d %s", response.Code, response.Body.String())
			}
		})
	}
}

func permittedRecorder() *identitysdk.Principal {
	return &identitysdk.Principal{Known: true, TenantID: "tenant-one", UserID: "one", AccessBundle: &identitysdk.AccessBundle{
		ContractVersion: identitysdk.CurrentPolicyBundleVersion,
		FunctionGrants:  []identitysdk.FunctionGrant{{Resource: identitysdk.ResourceType(recording.ObjectKey), Action: "read", Effect: identitysdk.EffectAllow}},
		DataPolicies: []identitysdk.DataPolicy{{Key: recording.Read, Resource: identitysdk.ResourceType(recording.ObjectKey), Action: "read", Effect: identitysdk.EffectAllow,
			DataScopes: []identitysdk.DataScope{identitysdk.DataScopeOwner}}},
	}}
}
