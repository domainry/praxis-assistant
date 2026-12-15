package recording

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	identity "github.com/domainry/domainry-identity-sdk"
	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

func TestPreviewRequiresBothGrantsAndAValidBlock(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	MountCapture(mux, nil, nil, nil, func(_ context.Context, tenant, owner, id string, block int64) (recording.PreviewResult, error) {
		if tenant != "workspace" || owner != "one" || id != "recording-preview-example" || block != 0 {
			t.Fatal("incorrect preview scope")
		}
		calls++
		return recording.PreviewResult{Items: []recording.PreviewLine{}}, nil
	})
	for _, trial := range []struct {
		read, save bool
		body       string
		status     int
	}{
		{false, true, `{"block":0}`, 403}, {true, false, `{"block":0}`, 403},
		{true, true, `{"block":-1}`, 400}, {true, true, `{"block":960}`, 400},
		{true, true, `{"block":0,"tenant":"other"}`, 400}, {true, true, `{}`, 400}, {true, true, `{"block":0}`, 200},
	} {
		bundle := &identity.AccessBundle{ContractVersion: identity.CurrentPolicyBundleVersion}
		grant := func(action identity.Action, key string) {
			bundle.FunctionGrants = append(bundle.FunctionGrants, identity.FunctionGrant{Resource: recording.ObjectKey, Action: action, Effect: identity.EffectAllow})
			bundle.DataPolicies = append(bundle.DataPolicies, identity.DataPolicy{Key: key, Resource: recording.ObjectKey, Action: action, Effect: identity.EffectAllow, DataScopes: []identity.DataScope{identity.DataScopeOwner}})
		}
		if trial.save {
			grant("save_audio", recording.SaveAudio)
		}
		if trial.read {
			grant("read", recording.Read)
		}
		req := httptest.NewRequest("POST", "/api/recording-captures/recording-preview-example/preview", strings.NewReader(trial.body))
		principal := identity.Principal{Known: true, TenantID: "workspace", UserID: "one", AccessBundle: bundle}
		req = req.WithContext(identity.WithRequestIdentity(req.Context(), identity.RequestIdentity{Principal: principal}))
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		if response.Code != trial.status {
			t.Fatalf("%+v: %d %s", trial, response.Code, response.Body)
		}
	}
	if calls != 1 {
		t.Fatal("unauthorized preview")
	}
}
