package contextsync

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	identitysdk "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
)

type fakeEngine struct {
	lastQuery  string
	lastAction runtimeengine.ActionRequest
}

func (f *fakeEngine) List(context.Context, string, runtimeengine.Query) (runtimeengine.Page, error) {
	return runtimeengine.Page{}, nil
}
func (f *fakeEngine) ExecuteReadQuery(_ context.Context, key string, _ runtimeengine.ReadQueryRequest) (runtimeengine.ReadQueryResult, error) {
	f.lastQuery = key
	return runtimeengine.ReadQueryResult{
		Rows: []map[string]any{{
			"id":              "ctx-1",
			"source_id":       "src-1",
			"source_name":     "External Agent",
			"idempotency_key": "idem-1",
			"title":           "Review Q4 milestones",
			"summary":         "External agent summarized open items",
			"kind":            domainctx.KindLead,
			"priority":        domainctx.PriorityHigh,
			"status":          domainctx.StatusActive,
			"synced_at":       int64(1765710000000),
		}},
	}, nil
}
func (f *fakeEngine) Get(context.Context, string, string) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (f *fakeEngine) Create(context.Context, string, any) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (f *fakeEngine) Update(context.Context, string, string, any) (runtimeengine.Record, error) {
	return runtimeengine.Record{}, nil
}
func (f *fakeEngine) Delete(context.Context, string, string) error { return nil }
func (f *fakeEngine) InvokeAction(_ context.Context, req runtimeengine.ActionRequest) (runtimeengine.ActionResult, error) {
	f.lastAction = req
	return runtimeengine.ActionResult{
		Status: "completed",
		Output: map[string]any{
			"item": map[string]any{
				"ID":             "ctx-1",
				"SourceID":       "src-1",
				"IdempotencyKey": "idem-1",
				"Title":          "Review Q4 milestones",
				"Summary":        "External agent summarized open items",
				"Kind":           domainctx.KindLead,
				"Priority":       domainctx.PriorityHigh,
				"Status":         domainctx.StatusActive,
				"SyncedAt":       int64(1765710000000),
			},
		},
	}, nil
}

func TestContextSyncRoutesUseReadQueryAndActionPermission(t *testing.T) {
	engine := &fakeEngine{}
	mux := http.NewServeMux()
	Mount(mux, engine)

	deniedReq := httptest.NewRequest(http.MethodPost, "/api/contexts/ingest", bytes.NewBufferString(`{}`)).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), identityWithPermissions(domainctx.PermissionItemRead)),
	)
	deniedRes := httptest.NewRecorder()
	mux.ServeHTTP(deniedRes, deniedReq)
	if deniedRes.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without context_item.ingest, got %d", deniedRes.Code)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/contexts?status=active", nil).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), identityWithPermissions(domainctx.PermissionItemRead)),
	)
	listRes := httptest.NewRecorder()
	mux.ServeHTTP(listRes, listReq)
	if listRes.Code != http.StatusOK || engine.lastQuery != domainctx.ReadQueryListContexts || !strings.Contains(listRes.Body.String(), "External Agent") {
		t.Fatalf("expected ReadQuery %s to return joined row, got status=%d query=%s body=%s", domainctx.ReadQueryListContexts, listRes.Code, engine.lastQuery, listRes.Body.String())
	}

	ingestReq := httptest.NewRequest(http.MethodPost, "/api/contexts/ingest", bytes.NewBufferString(`{"source_key":"agent-1","idempotency_key":"idem-1","title":"Review Q4 milestones","summary":"Summary"}`)).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), identityWithPermissions(domainctx.ActionIngestContext)),
	)
	ingestRes := httptest.NewRecorder()
	mux.ServeHTTP(ingestRes, ingestReq)
	if ingestRes.Code != http.StatusOK || engine.lastAction.ActionKey != domainctx.ActionIngestContext {
		t.Fatalf("expected 200 and action %s, got %d action=%s", domainctx.ActionIngestContext, ingestRes.Code, engine.lastAction.ActionKey)
	}
}

func identityWithPermissions(permissions ...string) identitysdk.RequestIdentity {
	bundle := identitysdk.AccessBundle{ContractVersion: identitysdk.CurrentPolicyBundleVersion}
	for _, permission := range permissions {
		sep := strings.LastIndexByte(permission, '.')
		if sep <= 0 || sep == len(permission)-1 {
			continue
		}
		res, act := permission[:sep], permission[sep+1:]
		bundle.FunctionGrants = append(bundle.FunctionGrants, identitysdk.FunctionGrant{
			Resource: identitysdk.ResourceType(res), Action: identitysdk.Action(act), Effect: identitysdk.EffectAllow,
		})
		bundle.DataPolicies = append(bundle.DataPolicies, identitysdk.DataPolicy{
			Key: permission, Resource: identitysdk.ResourceType(res), Action: identitysdk.Action(act),
			Effect: identitysdk.EffectAllow, DataScopes: []identitysdk.DataScope{identitysdk.DataScopeAll},
		})
	}
	return identitysdk.RequestIdentity{
		Principal: identitysdk.Principal{Known: true, TenantID: "tenant-1", UserID: "user-1", AccessBundle: &bundle},
	}
}
