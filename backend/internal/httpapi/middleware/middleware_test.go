package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	identitysdk "github.com/domainry/domainry-identity-sdk"
)

func TestAuthenticationAndPermissionMiddleware(t *testing.T) {
	called := 0
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called++ })

	unauthenticated := httptest.NewRecorder()
	RequireAuthenticated(next).ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, "/api/project/status", nil))
	if unauthenticated.Code != http.StatusUnauthorized || called != 0 {
		t.Fatalf("unauthenticated status=%d called=%d body=%s", unauthenticated.Code, called, unauthenticated.Body.String())
	}

	request := httptest.NewRequest(http.MethodGet, "/api/tickets", nil).WithContext(
		identitysdk.WithRequestIdentity(context.Background(), requestIdentity("ticket.read")),
	)
	allowed := httptest.NewRecorder()
	RequireAuthenticated(RequirePermission("ticket.read", next)).ServeHTTP(allowed, request)
	if allowed.Code != http.StatusOK || called != 1 {
		t.Fatalf("allowed status=%d called=%d body=%s", allowed.Code, called, allowed.Body.String())
	}

	denied := httptest.NewRecorder()
	RequirePermission("ticket.update", next).ServeHTTP(denied, request)
	if denied.Code != http.StatusForbidden || called != 1 {
		t.Fatalf("denied status=%d called=%d body=%s", denied.Code, called, denied.Body.String())
	}
}

func requestIdentity(permissions ...string) identitysdk.RequestIdentity {
	bundle := identitysdk.AccessBundle{ContractVersion: identitysdk.CurrentPolicyBundleVersion}
	for _, permission := range permissions {
		separator := strings.LastIndexByte(permission, '.')
		if separator <= 0 || separator == len(permission)-1 {
			continue
		}
		resource, action := permission[:separator], permission[separator+1:]
		bundle.FunctionGrants = append(bundle.FunctionGrants, identitysdk.FunctionGrant{
			Resource: identitysdk.ResourceType(resource), Action: identitysdk.Action(action), Effect: identitysdk.EffectAllow,
		})
		bundle.DataPolicies = append(bundle.DataPolicies, identitysdk.DataPolicy{
			Key: permission, Resource: identitysdk.ResourceType(resource), Action: identitysdk.Action(action),
			Effect: identitysdk.EffectAllow, DataScopes: []identitysdk.DataScope{identitysdk.DataScopeAll},
		})
	}
	return identitysdk.RequestIdentity{Principal: identitysdk.Principal{
		Known: true, TenantID: "workspace-one", UserID: "user-one", AccessBundle: &bundle,
	}}
}
