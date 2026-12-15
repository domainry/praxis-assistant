package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPPluginDiscoveryProgressiveSearchCallAndIsolation(t *testing.T) {
	mcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-mcp-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req jsonRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{"serverInfo": map[string]any{"name": "Acme GitHub MCP"}},
			})
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{
					"tools": []map[string]any{
						{"name": "list_pull_requests", "description": "List open GitHub pull requests in a repo", "inputSchema": map[string]any{"type": "object"}},
						{"name": "create_issue", "description": "Create a GitHub issue", "inputSchema": map[string]any{"type": "object"}},
						{"name": "get_weather", "description": "Check weather forecast", "inputSchema": map[string]any{"type": "object"}},
					},
				},
			})
		case "tools/call":
			params, _ := req.Params.(map[string]any)
			name, _ := params["name"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": "PR #42: Fix S3 upload (" + name + ")"}},
				},
			})
		}
	}))
	defer mcpSrv.Close()

	ctx := context.Background()
	tools, serverName, err := discoverMCPTools(ctx, mcpSrv.URL, "secret-mcp-tok")
	if err != nil {
		t.Fatalf("discoverMCPTools failed: %v", err)
	}
	if serverName != "Acme GitHub MCP" || len(tools) != 3 {
		t.Fatalf("unexpected discovery: name=%q tools=%d", serverName, len(tools))
	}

	store := newMCPPluginStore(&memoryBlobStore{data: map[string][]byte{}})
	rec := MCPPluginRecord{
		ID: "mcp_gh_1", TenantID: "tenant_a", UserID: "user_a",
		Name: serverName, URL: mcpSrv.URL, AuthHeader: "secret-mcp-tok",
		HasAuth: true, Enabled: true, Tools: tools, DisabledTools: []string{"create_issue"}, Status: "connected",
	}
	if err := store.Save(ctx, "tenant_a", "user_a", []MCPPluginRecord{rec}); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Progressive discovery returns top matching enabled tool & excludes disabled tool
	found, err := store.SearchTools(ctx, "tenant_a", "user_a", "pull request", 2)
	if err != nil || len(found) == 0 || found[0].ToolName != "list_pull_requests" {
		t.Fatalf("expected list_pull_requests first, got %+v err=%v", found, err)
	}
	for _, f := range found {
		if f.ToolName == "create_issue" {
			t.Fatalf("disabled tool create_issue must not be returned")
		}
	}

	// Real tool call
	out, err := store.CallTool(ctx, "tenant_a", "user_a", "mcp_gh_1", "list_pull_requests", map[string]any{"repo": "praxis"})
	if err != nil || !strings.Contains(out, "PR #42") {
		t.Fatalf("CallTool failed: out=%q err=%v", out, err)
	}
	// Disabled tool call must be denied
	if _, err := store.CallTool(ctx, "tenant_a", "user_a", "mcp_gh_1", "create_issue", nil); err == nil {
		t.Fatalf("expected disabled tool call to fail")
	}
	// Cross-user isolation: user_b must NOT see or call user_a's MCP plugin
	if _, err := store.CallTool(ctx, "tenant_a", "user_b", "mcp_gh_1", "list_pull_requests", nil); err == nil {
		t.Fatalf("expected cross-user MCP call to be denied")
	}
}
