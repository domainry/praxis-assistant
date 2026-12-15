package composition

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/domainry/domainry-foundation/httpresponse"
	identityremote "github.com/domainry/domainry-identity-sdk/remote"
)

func TestEnterpriseIdentityRequiresDevEnterpriseBrowserCredential(t *testing.T) {
	config := enterpriseIdentityConfig{remote: identityremote.Config{
		Endpoint: "https://dev-enterprise.verdent.ai",
		Issuer:   "https://dev-enterprise.verdent.ai",
		Audience: "verdent-recorder",
	}}
	if err := config.validate(); err == nil {
		t.Fatal("expected missing browser application credential to fail")
	}
	config.remote.BrowserApplicationCredential = "test-only"
	if err := config.validate(); err != nil {
		t.Fatalf("validate configured SSO: %v", err)
	}
}

func TestBrowserIdentityAdapterPublishesOnlyNormalizedIssuerOrigin(t *testing.T) {
	adapter := newBrowserIdentityAdapter("https://dev-enterprise.verdent.ai/", false)
	response := httptest.NewRecorder()
	adapter.ServeHTTP(response, httptest.NewRequest(http.MethodGet, browserIdentityPath, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["enterprise_identity_origin"] != "https://dev-enterprise.verdent.ai" {
		t.Fatalf("origin = %q", payload["enterprise_identity_origin"])
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("browser SSO config must not be cached")
	}
}

func TestBrowserIdentityAdapterRejectsPathBearingIssuer(t *testing.T) {
	response := httptest.NewRecorder()
	newBrowserIdentityAdapter("https://dev-enterprise.verdent.ai/identity", false).ServeHTTP(
		response,
		httptest.NewRequest(http.MethodGet, browserIdentityPath, nil),
	)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestBrowserIdentityAdapterReturnsStructuredNotFound(t *testing.T) {
	adapter := newBrowserIdentityAdapter("https://identity.invalid", false)
	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodPost, browserIdentityPath, nil),
		httptest.NewRequest(http.MethodGet, browserIdentityPath+"/extra", nil),
	} {
		response := httptest.NewRecorder()
		adapter.ServeHTTP(response, request)
		var problem httpresponse.ErrorResponse
		if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusNotFound || problem.Code != "recorder.route_not_found" {
			t.Fatalf("status %d, error %q", response.Code, problem.Code)
		}
	}
}
