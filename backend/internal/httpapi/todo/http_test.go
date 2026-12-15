package todo

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	identitysdk "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-runtime/pkg/runtimeengine"
	domaintodo "verdent.ai/verdent-recorder/backend/backend/internal/domain/todo"
)

type fakeEngine struct {
	lastAction runtimeengine.ActionRequest
}

func (f *fakeEngine) List(_ context.Context, _ string, _ runtimeengine.Query) (runtimeengine.Page, error) {
	return runtimeengine.Page{
		Items: []runtimeengine.Record{{
			ID:        "todo-1",
			ObjectKey: domaintodo.ObjectTodo,
			Fields: map[string]any{
				domaintodo.FieldTitle:    "Prepare quarterly priorities",
				domaintodo.FieldStatus:   domaintodo.StatusPlanned,
				domaintodo.FieldPriority: domaintodo.PriorityHigh,
			},
		}},
	}, nil
}
func (f *fakeEngine) ExecuteReadQuery(context.Context, string, runtimeengine.ReadQueryRequest) (runtimeengine.ReadQueryResult, error) {
	return runtimeengine.ReadQueryResult{}, nil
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
			"todo": map[string]any{
				"ID":       "todo-1",
				"Title":    "Prepare quarterly priorities",
				"Status":   domaintodo.StatusInProgress,
				"Priority": domaintodo.PriorityHigh,
			},
			"log": map[string]any{
				"ID":         "log-1",
				"TodoID":     "todo-1",
				"ActorKind":  domaintodo.ActorUser,
				"FromStatus": domaintodo.StatusPlanned,
				"ToStatus":   domaintodo.StatusInProgress,
				"Summary":    "Started",
				"RecordedAt": int64(1765710000000),
			},
		},
	}, nil
}

func TestTodoRoutesEnforcePermissionsAndInvokeActions(t *testing.T) {
	engine := &fakeEngine{}
	mux := http.NewServeMux()
	Mount(mux, engine)

	// Denied when missing permission
	deniedReq := httptest.NewRequest(http.MethodGet, "/api/todos", nil).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), identityWithPermissions()),
	)
	deniedRes := httptest.NewRecorder()
	mux.ServeHTTP(deniedRes, deniedReq)
	if deniedRes.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without todo_item.read, got %d", deniedRes.Code)
	}

	// Allowed list
	listReq := httptest.NewRequest(http.MethodGet, "/api/todos", nil).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), identityWithPermissions(domaintodo.PermissionTodoRead)),
	)
	listRes := httptest.NewRecorder()
	mux.ServeHTTP(listRes, listReq)
	if listRes.Code != http.StatusOK || !strings.Contains(listRes.Body.String(), "Prepare quarterly priorities") {
		t.Fatalf("expected 200 with todo item, got %d body=%s", listRes.Code, listRes.Body.String())
	}

	// Allowed advance invokes typed action
	advReq := httptest.NewRequest(http.MethodPost, "/api/todos/todo-1/advance", bytes.NewBufferString(`{"to_status":"in_progress","summary":"Started"}`)).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), identityWithPermissions(domaintodo.ActionAdvanceTodo)),
	)
	advRes := httptest.NewRecorder()
	mux.ServeHTTP(advRes, advReq)
	if advRes.Code != http.StatusOK || engine.lastAction.ActionKey != domaintodo.ActionAdvanceTodo {
		t.Fatalf("expected 200 and action %s, got %d action=%s body=%s", domaintodo.ActionAdvanceTodo, advRes.Code, engine.lastAction.ActionKey, advRes.Body.String())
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
