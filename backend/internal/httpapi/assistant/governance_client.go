package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
)

type governancePolicyDTO struct {
	TenantID             string `json:"tenant_id"`
	StrictAllowlist      bool   `json:"strict_allowlist"`
	AllowMemberCustomMCP bool   `json:"allow_member_custom_mcp"`
	RequireOAuthForSaaS  bool   `json:"require_oauth_for_saas"`
	DefaultToolMode      string `json:"default_tool_mode"`
}

type governanceCatalogEntryDTO struct {
	PluginKey    string   `json:"plugin_key"`
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	IconURL      string   `json:"icon_url,omitempty"`
	EndpointURL  string   `json:"endpoint_url,omitempty"`
	OAuthAppKey  string   `json:"oauth_app_key,omitempty"`
	Status       string   `json:"status"`
	RiskTier     string   `json:"risk_tier"`
	AllowedTools []string `json:"allowed_tools,omitempty"`
	DeniedTools  []string `json:"denied_tools,omitempty"`
}

type governanceApprovedCatalogResponse struct {
	TenantID string                      `json:"tenant_id"`
	Policy   governancePolicyDTO         `json:"policy"`
	Items    []governanceCatalogEntryDTO `json:"items"`
	Total    int                         `json:"total"`
}

type governanceToolEvalResponse struct {
	Allowed       bool   `json:"allowed"`
	Reason        string `json:"reason"`
	PluginKey     string `json:"plugin_key"`
	ToolName      string `json:"tool_name"`
	ActiveVersion string `json:"active_version,omitempty"`
	EndpointURL   string `json:"endpoint_url,omitempty"`
}

func governanceBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("PRAXIS_PLUGINS_URL")), "/")
}

func governanceEnterpriseMode() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_ENTERPRISE_MODE")), "true")
}

func applyGovernanceServiceHeaders(req *http.Request, tenantID, userID string) {
	if token := strings.TrimSpace(os.Getenv("PRAXIS_PLUGINS_SERVICE_TOKEN")); token != "" {
		req.Header.Set("X-Praxis-Service-Token", token)
	}
	req.Header.Set("X-Praxis-Tenant-ID", tenantID)
	if userID != "" {
		req.Header.Set("X-Praxis-User-ID", userID)
	}
	req.Header.Set("X-Praxis-Actor-Service", "praxis-recorder")
}

func fetchApprovedGovernanceCatalog(ctx context.Context, tenantID, userID string) (*governanceApprovedCatalogResponse, error) {
	base := governanceBaseURL()
	if base == "" {
		if governanceEnterpriseMode() {
			return nil, fmt.Errorf("enterprise governance service not configured (fail closed)")
		}
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/approved-catalog", nil)
	if err != nil {
		return nil, err
	}
	applyGovernanceServiceHeaders(req, tenantID, userID)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("praxis-plugins returned status %d", resp.StatusCode)
	}
	var out governanceApprovedCatalogResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func evaluateGovernanceTool(ctx context.Context, tenantID, userID, pluginKey, toolName string) governanceToolEvalResponse {
	base := governanceBaseURL()
	if base == "" {
		if governanceEnterpriseMode() {
			return governanceToolEvalResponse{Allowed: false, Reason: "governance_not_configured_fail_closed", PluginKey: pluginKey, ToolName: toolName}
		}
		return governanceToolEvalResponse{Allowed: true, Reason: "governance_not_configured", PluginKey: pluginKey, ToolName: toolName}
	}
	payload, _ := json.Marshal(map[string]string{
		"tenant_id":  tenantID,
		"plugin_key": pluginKey,
		"action":     "use",
		"tool_name":  toolName,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/evaluate/tool", bytes.NewReader(payload))
	if err != nil {
		return governanceToolEvalResponse{Allowed: false, Reason: "governance_request_error", PluginKey: pluginKey, ToolName: toolName}
	}
	req.Header.Set("Content-Type", "application/json")
	applyGovernanceServiceHeaders(req, tenantID, userID)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return governanceToolEvalResponse{Allowed: false, Reason: "governance_unavailable", PluginKey: pluginKey, ToolName: toolName}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return governanceToolEvalResponse{Allowed: false, Reason: fmt.Sprintf("governance_http_%d", resp.StatusCode), PluginKey: pluginKey, ToolName: toolName}
	}
	var out governanceToolEvalResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return governanceToolEvalResponse{Allowed: false, Reason: "governance_invalid_response", PluginKey: pluginKey, ToolName: toolName}
	}
	return out
}

func getEnterpriseApprovedPluginsHTTP(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	if governanceBaseURL() == "" && !governanceEnterpriseMode() {
		httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
			"enforced": false,
			"policy": governancePolicyDTO{
				TenantID:             tenant,
				StrictAllowlist:      false,
				AllowMemberCustomMCP: true,
				RequireOAuthForSaaS:  false,
				DefaultToolMode:      "allow_all",
			},
			"items": []governanceCatalogEntryDTO{},
			"total": 0,
		})
		return
	}
	cat, err := fetchApprovedGovernanceCatalog(r.Context(), tenant, user)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{
			Status:  http.StatusServiceUnavailable,
			Code:    "praxis.governance.unavailable",
			Message: "企业插件安全治理服务（praxis-plugins）暂不可用，已按最小权限策略拒绝未授权展示。",
			Cause:   err,
		})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{
		"enforced": true,
		"policy":   cat.Policy,
		"items":    cat.Items,
		"total":    cat.Total,
	})
}

func submitPluginAccessRequestHTTP(w http.ResponseWriter, r *http.Request) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	base := governanceBaseURL()
	if base == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "praxis.governance.not_configured", Message: "企业插件审批服务未配置"})
		return
	}
	var body struct {
		PluginKey             string   `json:"plugin_key"`
		Kind                  string   `json:"kind"`
		Name                  string   `json:"name"`
		EndpointURL           string   `json:"endpoint_url"`
		Justification         string   `json:"justification"`
		RequestedCapabilities []string `json:"requested_capabilities,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.governance.invalid_request", Message: "invalid request body"})
		return
	}
	if containsCredentialLikeText(body.Justification) || containsCredentialLikeText(body.Name) {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.governance.credential_forbidden", Message: "接入申请中禁止包含密钥、Token 或密码，请在审批通过后单独配置连接凭据"})
		return
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base+"/api/plugins-management/v1/requests", bytes.NewReader(payload))
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.governance.request_error", Message: err.Error()})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	applyGovernanceServiceHeaders(req, tenant, user)
	req.Header.Set("X-Praxis-Actor", user)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "praxis.governance.unavailable", Message: "无法连接企业插件审批服务", Cause: err})
		return
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	httpresponse.WriteJSON(w, resp.StatusCode, out)
}

func containsCredentialLikeText(input string) bool {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, marker := range []string{
		"bearer ", "sk-", "sk_live_", "sk_test_", "ghp_", "gho_", "ghs_", "github_pat_",
		"xoxb-", "xoxp-", "xoxa-", "aiza", "akia", "eyj", "-----begin ", "api_key=", "apikey=", "access_token=", "password=",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
