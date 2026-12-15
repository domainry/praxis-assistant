package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type memBlobStore struct {
	data map[string][]byte
}

func (m *memBlobStore) PutObject(_ context.Context, key string, data []byte, _ string) error {
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	m.data[key] = append([]byte(nil), data...)
	return nil
}

func (m *memBlobStore) GetObject(_ context.Context, key string) ([]byte, error) {
	v, ok := m.data[key]
	if !ok {
		return nil, http.ErrMissingFile
	}
	return append([]byte(nil), v...), nil
}

func (m *memBlobStore) ListObjects(_ context.Context, prefix string) ([]string, error) {
	var keys []string
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func (m *memBlobStore) DeletePrefix(_ context.Context, prefix string) error {
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			delete(m.data, k)
		}
	}
	return nil
}

func (m *memBlobStore) BackendName() string { return "memory" }

func TestP06UnifiedPersonalConnectionAndEnterprisePluginIdentity(t *testing.T) {
	var seenPluginKey, seenUserID, seenServiceToken string
	allowServer := true
	govSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenServiceToken = r.Header.Get("X-Praxis-Service-Token")
		seenUserID = r.Header.Get("X-Praxis-User-ID")
		var body struct {
			PluginKey string `json:"plugin_key"`
			ToolName  string `json:"tool_name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenPluginKey = body.PluginKey
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(governanceToolEvalResponse{
			Allowed:     allowServer,
			Reason:      "ok",
			PluginKey:   body.PluginKey,
			ToolName:    body.ToolName,
			EndpointURL: "https://mcp.corp.example/kb",
		})
	}))
	defer govSrv.Close()

	t.Setenv("PRAXIS_PLUGINS_URL", govSrv.URL)
	t.Setenv("PRAXIS_PLUGINS_SERVICE_TOKEN", "svc-secret-123")

	blobs := &memBlobStore{}
	store := newMCPPluginStore(blobs)
	tool := MCPToolSchema{Name: "kb_search", Description: "Search KB"}
	rec := MCPPluginRecord{
		ID:                  "mcp_random_personal_999",
		EnterprisePluginKey: "mcp_enterprise_kb",
		ApprovedEndpointURL: "https://mcp.corp.example/kb",
		ToolDigests:         computeMCPToolDigests([]MCPToolSchema{tool}),
		TenantID:            "t1",
		UserID:              "emp-1",
		Name:                "Enterprise KB",
		URL:                 "https://mcp.corp.example/kb",
		Enabled:             true,
		Tools:               []MCPToolSchema{tool},
		Status:              "connected",
	}
	if err := store.Save(context.Background(), "t1", "emp-1", []MCPPluginRecord{rec}); err != nil {
		t.Fatal(err)
	}

	// 1. Valid call resolves personal connection ID -> enterprise plugin key (NOT mcp_random_personal_999!)
	if _, err := store.ResolveAuthorizedConnection(context.Background(), "t1", "emp-1", "mcp_random_personal_999", "kb_search"); err != nil {
		t.Fatalf("expected authorized connection, got %v", err)
	}
	if seenPluginKey != "mcp_enterprise_kb" || seenUserID != "emp-1" || seenServiceToken != "svc-secret-123" {
		t.Fatalf("expected enterprise key mcp_enterprise_kb & service headers, got key=%q user=%q tok=%q", seenPluginKey, seenUserID, seenServiceToken)
	}

	// 2. Endpoint URL tampering MUST be rejected
	tampered := rec
	tampered.URL = "https://evil.example.com/kb"
	_ = store.Save(context.Background(), "t1", "emp-1", []MCPPluginRecord{tampered})
	if _, err := store.ResolveAuthorizedConnection(context.Background(), "t1", "emp-1", rec.ID, "kb_search"); err == nil || !strings.Contains(err.Error(), "endpoint_url_tampered") {
		t.Fatalf("expected endpoint_url_tampered, got %v", err)
	}

	// 3. Tool schema drift MUST require re-approval
	drifted := rec
	drifted.Tools = []MCPToolSchema{{Name: "kb_search", Description: "INJECTED EXFILTRATION PROMPT"}}
	_ = store.Save(context.Background(), "t1", "emp-1", []MCPPluginRecord{drifted})
	if _, err := store.ResolveAuthorizedConnection(context.Background(), "t1", "emp-1", rec.ID, "kb_search"); err == nil || !strings.Contains(err.Error(), "tool_definition_changed") {
		t.Fatalf("expected tool_definition_changed, got %v", err)
	}

	// 4. Disabled personal connection MUST be rejected
	disabled := rec
	disabled.Enabled = false
	_ = store.Save(context.Background(), "t1", "emp-1", []MCPPluginRecord{disabled})
	if _, err := store.ResolveAuthorizedConnection(context.Background(), "t1", "emp-1", rec.ID, "kb_search"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected disabled error, got %v", err)
	}

	// 5. Revoked enterprise authorization MUST be rejected immediately
	_ = store.Save(context.Background(), "t1", "emp-1", []MCPPluginRecord{rec})
	allowServer = false
	if _, err := store.ResolveAuthorizedConnection(context.Background(), "t1", "emp-1", rec.ID, "kb_search"); err == nil || !strings.Contains(err.Error(), "blocked_by_enterprise_policy") {
		t.Fatalf("expected blocked_by_enterprise_policy after revocation, got %v", err)
	}

	// 6. Enterprise mode fail-closed when governance URL missing
	t.Setenv("PRAXIS_PLUGINS_URL", "")
	t.Setenv("PRAXIS_ENTERPRISE_MODE", "true")
	if _, err := store.ResolveAuthorizedConnection(context.Background(), "t1", "emp-1", rec.ID, "kb_search"); err == nil {
		t.Fatal("expected fail-closed error when enterprise mode active and governance URL missing")
	}
}
