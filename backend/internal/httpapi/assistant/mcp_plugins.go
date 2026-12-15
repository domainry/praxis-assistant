package assistant

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
)

const (
	mcpCallTimeout        = 15 * time.Second
	maxMCPToolResultRunes = 6000
	maxMCPServersPerUser  = 30
)

type MCPToolSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

type MCPPluginRecord struct {
	ID                  string            `json:"id"`
	EnterprisePluginKey string            `json:"enterprise_plugin_key,omitempty"`
	ApprovedEndpointURL string            `json:"approved_endpoint_url,omitempty"`
	ToolDigests         map[string]string `json:"tool_digests,omitempty"`
	TenantID            string            `json:"tenant_id"`
	UserID              string            `json:"user_id"`
	Name                string            `json:"name"`
	URL                 string            `json:"url"`
	AuthSecretRef       string            `json:"auth_secret_ref,omitempty"` // A03: business record stores only secret ref, NEVER raw token
	AuthHeader          string            `json:"-"`                         // never serialized to storage or returned to UI
	HasAuth             bool              `json:"has_auth"`
	Enabled             bool              `json:"enabled"`
	Tools               []MCPToolSchema   `json:"tools"`
	DisabledTools       []string          `json:"disabled_tools,omitempty"`
	Status              string            `json:"status"` // connected | error
	LastError           string            `json:"last_error,omitempty"`
	UpdatedAt           int64             `json:"updated_at"`
}

type mcpPluginView struct {
	ID                  string          `json:"id"`
	EnterprisePluginKey string          `json:"enterprise_plugin_key,omitempty"`
	Name                string          `json:"name"`
	URL                 string          `json:"url"`
	HasAuth             bool            `json:"has_auth"`
	Enabled             bool            `json:"enabled"`
	Tools               []MCPToolSchema `json:"tools"`
	DisabledTools       []string        `json:"disabled_tools,omitempty"`
	Status              string          `json:"status"`
	LastError           string          `json:"last_error,omitempty"`
	UpdatedAt           int64           `json:"updated_at"`
}

func toMCPPluginView(r MCPPluginRecord) mcpPluginView {
	return mcpPluginView{
		ID:                  r.ID,
		EnterprisePluginKey: r.EnterprisePluginKey,
		Name:                r.Name,
		URL:                 r.URL,
		HasAuth:             r.HasAuth || r.AuthHeader != "",
		Enabled:             r.Enabled,
		Tools:               r.Tools,
		DisabledTools:       r.DisabledTools,
		Status:              r.Status,
		LastError:           r.LastError,
		UpdatedAt:           r.UpdatedAt,
	}
}

func computeMCPToolDigest(t MCPToolSchema) string {
	raw, _ := json.Marshal(t)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func computeMCPToolDigests(tools []MCPToolSchema) map[string]string {
	out := make(map[string]string, len(tools))
	for _, t := range tools {
		out[t.Name] = computeMCPToolDigest(t)
	}
	return out
}

type mcpPluginStore struct {
	mu          sync.RWMutex
	blobs       ObjectBlobStore
	secretVault map[string]string // A03: isolated secret ref store (never serialized into business JSON)
}

func newMCPPluginStore(blobs ObjectBlobStore) *mcpPluginStore {
	if blobs == nil {
		blobs = unconfiguredBlobStore{}
	}
	return &mcpPluginStore{blobs: blobs, secretVault: make(map[string]string)}
}

func (s *mcpPluginStore) key(tenant, user string) string {
	return path.Join("plugins", sanitizePathToken(tenant), sanitizePathToken(user), "mcp_plugins.json")
}

func (s *mcpPluginStore) Load(ctx context.Context, tenant, user string) ([]MCPPluginRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw, err := s.blobs.GetObject(ctx, s.key(tenant, user))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []MCPPluginRecord{}, nil
		}
		return nil, err
	}
	var list []MCPPluginRecord
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make([]MCPPluginRecord, 0, len(list))
	st, su := sanitizePathToken(tenant), sanitizePathToken(user)
	for _, rec := range list {
		if rec.TenantID == st && rec.UserID == su {
			if rec.AuthSecretRef != "" && s.secretVault != nil {
				rec.AuthHeader = s.secretVault[rec.AuthSecretRef]
			}
			out = append(out, rec)
		}
	}
	return out, nil
}

func (s *mcpPluginStore) Save(ctx context.Context, tenant, user string, list []MCPPluginRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.secretVault == nil {
		s.secretVault = make(map[string]string)
	}
	sanitized := make([]MCPPluginRecord, len(list))
	for i, rec := range list {
		if rec.AuthHeader != "" {
			if rec.AuthSecretRef == "" {
				rec.AuthSecretRef = "secret://mcp/" + sanitizePathToken(tenant) + "/" + sanitizePathToken(rec.ID)
			}
			s.secretVault[rec.AuthSecretRef] = rec.AuthHeader
			rec.HasAuth = true
		}
		sanitized[i] = rec
	}
	raw, err := json.Marshal(sanitized)
	if err != nil {
		return err
	}
	return s.blobs.PutObject(ctx, s.key(tenant, user), raw, "application/json")
}

// Streamable HTTP / JSON-RPC 2.0 MCP client

type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func callMCPJSONRPC(ctx context.Context, endpoint, authHeader, method string, params any) (json.RawMessage, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
		return nil, errors.New("无效的 MCP Server URL（需为 http/https 地址）")
	}

	payload, err := json.Marshal(jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, parsed.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if strings.TrimSpace(authHeader) != "" {
		val := strings.TrimSpace(authHeader)
		if !strings.Contains(val, " ") {
			val = "Bearer " + val
		}
		req.Header.Set("Authorization", val)
	}

	client := &http.Client{Timeout: mcpCallTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 MCP Server 失败：%w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 MCP 响应失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MCP Server 返回 HTTP %d", resp.StatusCode)
	}

	// Handle both direct application/json and Streamable HTTP text/event-stream responses
	jsonPayload := bytes.TrimSpace(bodyBytes)
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") || bytes.HasPrefix(jsonPayload, []byte("event:")) || bytes.HasPrefix(jsonPayload, []byte("data:")) {
		for _, line := range strings.Split(string(bodyBytes), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "data:") {
				candidate := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if strings.HasPrefix(candidate, "{") {
					jsonPayload = []byte(candidate)
					break
				}
			}
		}
	}

	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(jsonPayload, &rpcResp); err != nil {
		return nil, fmt.Errorf("解析 MCP JSON-RPC 响应失败：%w", err)
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("MCP 错误 (%d)：%s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

func discoverMCPTools(ctx context.Context, endpoint, authHeader string) ([]MCPToolSchema, string, error) {
	serverName := ""
	initRaw, err := callMCPJSONRPC(ctx, endpoint, authHeader, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "praxis", "version": "1.0.0"},
	})
	if err == nil && len(initRaw) > 0 {
		var initRes struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		}
		if json.Unmarshal(initRaw, &initRes) == nil && strings.TrimSpace(initRes.ServerInfo.Name) != "" {
			serverName = strings.TrimSpace(initRes.ServerInfo.Name)
		}
	}

	toolsRaw, err := callMCPJSONRPC(ctx, endpoint, authHeader, "tools/list", map[string]any{})
	if err != nil {
		return nil, serverName, err
	}
	var listRes struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(toolsRaw, &listRes); err != nil {
		return nil, serverName, fmt.Errorf("解析 MCP tools/list 失败：%w", err)
	}
	tools := make([]MCPToolSchema, 0, len(listRes.Tools))
	for _, t := range listRes.Tools {
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		tools = append(tools, MCPToolSchema{
			Name:        strings.TrimSpace(t.Name),
			Description: strings.TrimSpace(t.Description),
			InputSchema: t.InputSchema,
		})
	}
	return tools, serverName, nil
}

func invokeMCPTool(ctx context.Context, rec MCPPluginRecord, toolName string, arguments map[string]any) (string, error) {
	resRaw, err := callMCPJSONRPC(ctx, rec.URL, rec.AuthHeader, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": arguments,
	})
	if err != nil {
		return "", err
	}
	var callRes struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resRaw, &callRes); err == nil && len(callRes.Content) > 0 {
		var sb strings.Builder
		for _, c := range callRes.Content {
			if strings.TrimSpace(c.Text) != "" {
				if sb.Len() > 0 {
					sb.WriteByte('\n')
				}
				sb.WriteString(strings.TrimSpace(c.Text))
			}
		}
		text := sb.String()
		runes := []rune(text)
		if len(runes) > maxMCPToolResultRunes {
			text = string(runes[:maxMCPToolResultRunes]) + "\n...(外部 MCP 返回过长，已自动截断保护上下文)"
		}
		if callRes.IsError {
			return "", errors.New(text)
		}
		return text, nil
	}
	rawStr := string(resRaw)
	if len([]rune(rawStr)) > maxMCPToolResultRunes {
		rawStr = string([]rune(rawStr)[:maxMCPToolResultRunes]) + "...(已截断)"
	}
	return rawStr, nil
}

// Progressive Tool Discovery helpers (Meta-Tool Router)

type DiscoveredPluginTool struct {
	PluginID    string         `json:"plugin_id"`
	PluginName  string         `json:"plugin_name"`
	ToolName    string         `json:"tool_name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

func (s *mcpPluginStore) BuildCompactDirectory(ctx context.Context, tenant, user string) string {
	plugins, err := s.Load(ctx, tenant, user)
	if err != nil || len(plugins) == 0 {
		return ""
	}
	var lines []string
	for _, p := range plugins {
		if !p.Enabled {
			continue
		}
		disabled := map[string]bool{}
		for _, dt := range p.DisabledTools {
			disabled[dt] = true
		}
		activeCount := 0
		var sampleNames []string
		for _, t := range p.Tools {
			if disabled[t.Name] {
				continue
			}
			// P06: Enforce enterprise governance & tool digest integrity on search as well
			if governanceBaseURL() != "" || governanceEnterpriseMode() {
				evalKey := strings.TrimSpace(p.EnterprisePluginKey)
				if evalKey == "" {
					continue
				}
				if p.ApprovedEndpointURL != "" && strings.TrimRight(strings.TrimSpace(p.URL), "/") != strings.TrimRight(strings.TrimSpace(p.ApprovedEndpointURL), "/") {
					continue
				}
				if len(p.ToolDigests) > 0 && p.ToolDigests[t.Name] != "" && p.ToolDigests[t.Name] != computeMCPToolDigest(t) {
					continue
				}
				evalRes := evaluateGovernanceTool(ctx, tenant, user, evalKey, t.Name)
				if !evalRes.Allowed {
					continue
				}
			}
			activeCount++
			if len(sampleNames) < 4 {
				sampleNames = append(sampleNames, t.Name)
			}
		}
		if activeCount == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("- plugin_id=%s | %s（%d 个工具，如：%s）", p.ID, p.Name, activeCount, strings.Join(sampleNames, ", ")))
	}
	return strings.Join(lines, "\n")
}

func (s *mcpPluginStore) SearchTools(ctx context.Context, tenant, user, query string, limit int) ([]DiscoveredPluginTool, error) {
	if limit <= 0 || limit > 8 {
		limit = 5
	}
	plugins, err := s.Load(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	tokens := extractQuestionTokens(query)
	lowerQ := strings.ToLower(strings.TrimSpace(query))

	type scoredTool struct {
		item  DiscoveredPluginTool
		score int
	}
	var scored []scoredTool
	for _, p := range plugins {
		if !p.Enabled {
			continue
		}
		disabled := map[string]bool{}
		for _, dt := range p.DisabledTools {
			disabled[dt] = true
		}
		for _, t := range p.Tools {
			if disabled[t.Name] {
				continue
			}
			// P06: Enforce enterprise governance & tool digest integrity on search as well
			if governanceBaseURL() != "" || governanceEnterpriseMode() {
				evalKey := strings.TrimSpace(p.EnterprisePluginKey)
				if evalKey == "" {
					continue
				}
				if p.ApprovedEndpointURL != "" && strings.TrimRight(strings.TrimSpace(p.URL), "/") != strings.TrimRight(strings.TrimSpace(p.ApprovedEndpointURL), "/") {
					continue
				}
				if len(p.ToolDigests) > 0 && p.ToolDigests[t.Name] != "" && p.ToolDigests[t.Name] != computeMCPToolDigest(t) {
					continue
				}
				evalRes := evaluateGovernanceTool(ctx, tenant, user, evalKey, t.Name)
				if !evalRes.Allowed {
					continue
				}
			}
			haystack := strings.ToLower(p.Name + " " + p.ID + " " + t.Name + " " + t.Description)
			score := 1 // baseline so broad queries still return top tools
			if lowerQ != "" && strings.Contains(haystack, lowerQ) {
				score += 10
			}
			for _, tok := range tokens {
				if strings.Contains(strings.ToLower(t.Name), tok) {
					score += 5
				} else if strings.Contains(haystack, tok) {
					score += 2
				}
			}
			scored = append(scored, scoredTool{
				item: DiscoveredPluginTool{
					PluginID:    p.ID,
					PluginName:  p.Name,
					ToolName:    t.Name,
					Description: t.Description,
					InputSchema: t.InputSchema,
				},
				score: score,
			})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]DiscoveredPluginTool, len(scored))
	for i, sc := range scored {
		out[i] = sc.item
	}
	return out, nil
}

// ResolveAuthorizedConnection resolves a personal connection ID to its enterprise plugin identity and verifies P06 invariants.
func (s *mcpPluginStore) ResolveAuthorizedConnection(ctx context.Context, tenant, user, connectionID, toolName string) (MCPPluginRecord, error) {
	plugins, err := s.Load(ctx, tenant, user)
	if err != nil {
		return MCPPluginRecord{}, err
	}
	var target *MCPPluginRecord
	for i := range plugins {
		if plugins[i].ID == connectionID {
			target = &plugins[i]
			break
		}
	}
	if target == nil {
		return MCPPluginRecord{}, fmt.Errorf("plugin_connection_not_found")
	}
	if !target.Enabled {
		return MCPPluginRecord{}, fmt.Errorf("plugin_connection_disabled")
	}
	for _, dt := range target.DisabledTools {
		if dt == toolName {
			return MCPPluginRecord{}, fmt.Errorf("tool_disabled_by_user")
		}
	}
	if governanceBaseURL() != "" || governanceEnterpriseMode() {
		evalKey := strings.TrimSpace(target.EnterprisePluginKey)
		if evalKey == "" {
			return MCPPluginRecord{}, fmt.Errorf("unmapped_enterprise_plugin_identity")
		}
		if target.ApprovedEndpointURL != "" && strings.TrimRight(strings.TrimSpace(target.URL), "/") != strings.TrimRight(strings.TrimSpace(target.ApprovedEndpointURL), "/") {
			return MCPPluginRecord{}, fmt.Errorf("endpoint_url_tampered")
		}
		// Verify tool exists and its definition digest has not drifted since connection approval
		var foundTool *MCPToolSchema
		for i := range target.Tools {
			if target.Tools[i].Name == toolName {
				foundTool = &target.Tools[i]
				break
			}
		}
		if foundTool == nil {
			return MCPPluginRecord{}, fmt.Errorf("tool_not_registered_on_connection")
		}
		if len(target.ToolDigests) > 0 {
			expectedDigest, ok := target.ToolDigests[toolName]
			if !ok || expectedDigest != computeMCPToolDigest(*foundTool) {
				return MCPPluginRecord{}, fmt.Errorf("tool_definition_changed_requires_reapproval")
			}
		}
		evalRes := evaluateGovernanceTool(ctx, tenant, user, evalKey, toolName)
		if !evalRes.Allowed {
			return MCPPluginRecord{}, fmt.Errorf("blocked_by_enterprise_policy:%s", evalRes.Reason)
		}
		if evalRes.EndpointURL != "" && strings.TrimRight(strings.TrimSpace(evalRes.EndpointURL), "/") != strings.TrimRight(strings.TrimSpace(target.URL), "/") {
			return MCPPluginRecord{}, fmt.Errorf("endpoint_url_mismatch_with_enterprise_catalog")
		}
	}
	return *target, nil
}

func (s *mcpPluginStore) CallTool(ctx context.Context, tenant, user, pluginID, toolName string, arguments map[string]any) (string, error) {
	plugins, err := s.Load(ctx, tenant, user)
	if err != nil {
		return "", err
	}
	for _, p := range plugins {
		if p.ID != pluginID {
			continue
		}
		if !p.Enabled {
			return "", errors.New("该插件已暂停，请先在插件中心启用")
		}
		for _, dt := range p.DisabledTools {
			if dt == toolName {
				return "", errors.New("该工具已在插件中心被禁用")
			}
		}
		return invokeMCPTool(ctx, p, toolName, arguments)
	}
	return "", fmt.Errorf("未找到已安装的插件 %s", pluginID)
}

// HTTP handlers for 1-click External MCP Plugin management

func listMCPPluginsHTTP(w http.ResponseWriter, r *http.Request, store *mcpPluginStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	list, err := store.Load(r.Context(), tenant, user)
	if err != nil {
		if errors.Is(err, errS3Required) {
			httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": []mcpPluginView{}, "total": 0})
			return
		}
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.plugins.load_failed", Message: err.Error()})
		return
	}
	views := make([]mcpPluginView, 0, len(list))
	for _, rec := range list {
		views = append(views, toMCPPluginView(rec))
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"items": views, "total": len(views)})
}

func connectMCPPluginHTTP(w http.ResponseWriter, r *http.Request, store *mcpPluginStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	var req struct {
		PluginKey  string `json:"plugin_key,omitempty"`
		URL        string `json:"url"`
		Name       string `json:"name,omitempty"`
		AuthHeader string `json:"auth_header,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.URL) == "" {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.plugins.url_required", Message: "请填写有效的 MCP Server URL"})
		return
	}
	matchedPluginKey := strings.TrimSpace(req.PluginKey)
	approvedEndpointURL := ""
	if governanceBaseURL() != "" || governanceEnterpriseMode() {
		cat, gErr := fetchApprovedGovernanceCatalog(r.Context(), tenant, user)
		if gErr != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "praxis.governance.unavailable", Message: "企业插件安全治理服务暂不可用，已拒绝接入未知插件", Cause: gErr})
			return
		}
		targetURL := strings.TrimRight(strings.TrimSpace(req.URL), "/")
		var matched *governanceCatalogEntryDTO
		for i := range cat.Items {
			item := &cat.Items[i]
			if item.Status != "approved" {
				continue
			}
			if matchedPluginKey != "" && item.PluginKey == matchedPluginKey {
				if item.EndpointURL != "" && strings.TrimRight(strings.TrimSpace(item.EndpointURL), "/") != targetURL {
					continue
				}
				matched = item
				break
			}
			if item.EndpointURL != "" && strings.TrimRight(strings.TrimSpace(item.EndpointURL), "/") == targetURL {
				matched = item
				break
			}
		}
		if matched != nil {
			matchedPluginKey = matched.PluginKey
			approvedEndpointURL = strings.TrimRight(strings.TrimSpace(matched.EndpointURL), "/")
		} else if !cat.Policy.AllowMemberCustomMCP {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusForbidden,
				Code:    "praxis.governance.custom_plugin_forbidden",
				Message: "企业安全策略禁止直接接入未授权外部插件，请提交管理员审批后再使用。",
			})
			return
		}
	}
	tools, discoveredName, err := discoverMCPTools(r.Context(), req.URL, req.AuthHeader)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnprocessableEntity, Code: "praxis.plugins.connect_failed", Message: err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = discoveredName
	}
	if name == "" {
		if parsed, perr := url.Parse(strings.TrimSpace(req.URL)); perr == nil && parsed.Hostname() != "" {
			name = parsed.Hostname()
		} else {
			name = "External MCP"
		}
	}

	existing, err := store.Load(r.Context(), tenant, user)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "praxis.plugins.storage_unavailable", Message: err.Error()})
		return
	}
	if len(existing) >= maxMCPServersPerUser {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusConflict, Code: "praxis.plugins.limit_reached", Message: "最多可连接 30 个外部 MCP 插件"})
		return
	}

	rec := MCPPluginRecord{
		ID:                  randomJobID("mcp"),
		EnterprisePluginKey: matchedPluginKey,
		ApprovedEndpointURL: approvedEndpointURL,
		ToolDigests:         computeMCPToolDigests(tools),
		TenantID:            sanitizePathToken(tenant),
		UserID:              sanitizePathToken(user),
		Name:                name,
		URL:                 strings.TrimSpace(req.URL),
		AuthHeader:          strings.TrimSpace(req.AuthHeader),
		HasAuth:             strings.TrimSpace(req.AuthHeader) != "",
		Enabled:             true,
		Tools:               tools,
		Status:              "connected",
		UpdatedAt:           time.Now().UTC().UnixMilli(),
	}
	existing = append([]MCPPluginRecord{rec}, existing...)
	if err := store.Save(r.Context(), tenant, user, existing); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "praxis.plugins.save_failed", Message: err.Error()})
		return
	}
	httpresponse.WriteJSON(w, http.StatusCreated, toMCPPluginView(rec))
}

func updateMCPPluginHTTP(w http.ResponseWriter, r *http.Request, store *mcpPluginStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Enabled       *bool    `json:"enabled,omitempty"`
		DisabledTools []string `json:"disabled_tools,omitempty"`
		Name          *string  `json:"name,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusBadRequest, Code: "praxis.plugins.invalid_patch", Message: "invalid payload"})
		return
	}
	list, err := store.Load(r.Context(), tenant, user)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.plugins.load_failed", Message: err.Error()})
		return
	}
	for i := range list {
		if list[i].ID != id {
			continue
		}
		if req.Enabled != nil {
			list[i].Enabled = *req.Enabled
		}
		if req.DisabledTools != nil {
			list[i].DisabledTools = req.DisabledTools
		}
		if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
			list[i].Name = strings.TrimSpace(*req.Name)
		}
		list[i].UpdatedAt = time.Now().UTC().UnixMilli()
		if err := store.Save(r.Context(), tenant, user, list); err != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.plugins.save_failed", Message: err.Error()})
			return
		}
		httpresponse.WriteJSON(w, http.StatusOK, toMCPPluginView(list[i]))
		return
	}
	httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusNotFound, Code: "praxis.plugins.not_found", Message: "插件不存在"})
}

func refreshMCPPluginHTTP(w http.ResponseWriter, r *http.Request, store *mcpPluginStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	list, err := store.Load(r.Context(), tenant, user)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.plugins.load_failed", Message: err.Error()})
		return
	}
	for i := range list {
		if list[i].ID != id {
			continue
		}
		// P06: Re-verify enterprise authorization & enabled state BEFORE contacting external MCP server!
		if _, authErr := store.ResolveAuthorizedConnection(r.Context(), tenant, user, id, ""); authErr != nil {
			httpresponse.WriteError(w, r, httpresponse.Failure{
				Status:  http.StatusForbidden,
				Code:    "praxis.plugins.refresh_forbidden",
				Message: authErr.Error(),
			})
			return
		}
		tools, _, derr := discoverMCPTools(r.Context(), list[i].URL, list[i].AuthHeader)
		if derr != nil {
			list[i].Status = "error"
			list[i].LastError = derr.Error()
		} else {
			list[i].Tools = tools
			list[i].Status = "connected"
			list[i].LastError = ""
		}
		list[i].UpdatedAt = time.Now().UTC().UnixMilli()
		_ = store.Save(r.Context(), tenant, user, list)
		httpresponse.WriteJSON(w, http.StatusOK, toMCPPluginView(list[i]))
		return
	}
	httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusNotFound, Code: "praxis.plugins.not_found", Message: "插件不存在"})
}

func deleteMCPPluginHTTP(w http.ResponseWriter, r *http.Request, store *mcpPluginStore) {
	tenant, user, ok := callerScope(r.Context())
	if !ok {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required", Message: "unauthorized"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	list, err := store.Load(r.Context(), tenant, user)
	if err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.plugins.load_failed", Message: err.Error()})
		return
	}
	next := make([]MCPPluginRecord, 0, len(list))
	found := false
	for _, rec := range list {
		if rec.ID == id {
			found = true
			continue
		}
		next = append(next, rec)
	}
	if !found {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusNotFound, Code: "praxis.plugins.not_found", Message: "插件不存在"})
		return
	}
	if err := store.Save(r.Context(), tenant, user, next); err != nil {
		httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusInternalServerError, Code: "praxis.plugins.save_failed", Message: err.Error()})
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, map[string]any{"deleted": id})
}
