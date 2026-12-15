package composition

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	actioncontract "github.com/domainry/domainry-foundation/action"
	"github.com/domainry/domainry-foundation/httpresponse"
	"github.com/domainry/domainry-foundation/modulehttp"
)

const browserIdentityPath = "/recorder/browser-sso"

func (config enterpriseIdentityConfig) validate() error {
	if strings.TrimSpace(config.remote.Endpoint) == "" {
		return fmt.Errorf("IDENTITY_ENDPOINT is required")
	}
	if strings.TrimSpace(config.remote.Issuer) == "" {
		return fmt.Errorf("IDENTITY_ISSUER is required")
	}
	if strings.TrimSpace(config.remote.Audience) != "verdent-recorder" {
		return fmt.Errorf("IDENTITY_AUDIENCE must be %q", "verdent-recorder")
	}
	if strings.TrimSpace(config.remote.BrowserApplicationCredential) == "" && strings.TrimSpace(config.remote.BrowserApplicationCredentialFile) == "" {
		return fmt.Errorf("IDENTITY_BROWSER_APPLICATION_CREDENTIAL or IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE is required")
	}
	return nil
}

type browserIdentityAdapter struct {
	enterpriseOrigin string
	localMode        bool
}

func newBrowserIdentityAdapter(origin string, localMode bool) *browserIdentityAdapter {
	return &browserIdentityAdapter{enterpriseOrigin: strings.TrimSpace(origin), localMode: localMode}
}

func (*browserIdentityAdapter) ContractVersion() string       { return modulehttp.ContractVersion }
func (*browserIdentityAdapter) Owner() string                 { return "recorder" }
func (*browserIdentityAdapter) Name() string                  { return "browser-sso-config" }
func (adapter *browserIdentityAdapter) Handler() http.Handler { return adapter }
func (*browserIdentityAdapter) Routes() []modulehttp.Route {
	return []modulehttp.Route{{Action: actioncontract.ActionDefinition{
		Key: "verdent_recorder.browser_sso.read", Owner: "module:recorder", SourceKind: "module_http",
		CapabilityKey: "verdent_recorder.browser_sso", CapabilityLabel: "Verdent Recorder browser SSO",
		OperationKey: "read", OperationLabel: "Read browser SSO configuration", Label: "Read browser SSO configuration",
		Exposures:     []actioncontract.Exposure{actioncontract.ExposurePublic},
		Authorization: actioncontract.Authorization{Strategy: actioncontract.AuthorizationAnonymous},
		HTTP:          &actioncontract.HTTPBinding{Method: http.MethodGet, RouteTemplate: browserIdentityPath},
		EffectClass:   actioncontract.EffectRead, RiskLevel: actioncontract.RiskLow,
		IdempotencyDecision: "not_applicable", AuditClass: "browser_sso_config_read",
		LifecycleStatus: actioncontract.LifecycleActive,
	}}}
}

func (adapter *browserIdentityAdapter) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet || request.URL.Path != browserIdentityPath {
		httpresponse.WriteError(writer, request, httpresponse.Failure{
			Status: http.StatusNotFound, Code: "recorder.route_not_found", Message: "Route not found",
		})
		return
	}
	if adapter.localMode {
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		httpresponse.WriteJSON(writer, http.StatusOK, map[string]string{"mode": "local"})
		return
	}
	origin, ok := normalizedBrowserOrigin(adapter.enterpriseOrigin)
	if !ok {
		httpresponse.WriteError(writer, request, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "recorder.browser_sso_unavailable", Message: "Enterprise SSO is not configured"})
		return
	}
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("X-Content-Type-Options", "nosniff")
	httpresponse.WriteJSON(writer, http.StatusOK, map[string]string{"enterprise_identity_origin": origin})
}

func normalizedBrowserOrigin(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return parsed.Scheme + "://" + parsed.Host, true
}

var _ modulehttp.Adapter = (*browserIdentityAdapter)(nil)
