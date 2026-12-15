package composition

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/domainry/domainry-foundation/telemetry"
)

func TestRecorderDiagnosticContentDisabledWithoutPolicyFile(t *testing.T) {
	t.Setenv(diagnosticPolicyEnvironment, "")
	t.Setenv("LOG_HTTP_CONTENT", "true")
	t.Setenv("LOG_SQL_STATEMENT", "true")
	cleanup, err := ProtectDiagnosticLogs()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	policy, err := telemetry.DiagnosticLogPolicyFromEnvironment()
	if err != nil || policy.HTTPContent || policy.SQLStatement {
		t.Fatalf("unsafe diagnostic environment: %v, %v", policy, err)
	}
}

func TestRecorderDiagnosticPolicySnapshotCannotReloadPayloadFromOriginal(t *testing.T) {
	source := filepath.Join(t.TempDir(), "diagnostics.json")
	original := []byte(`{"enabled":true,"features":["sql","http_server"],"http_content":false,"sql_statement":true,"max_content_bytes":512}`)
	if err := os.WriteFile(source, original, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(diagnosticPolicyEnvironment, source)
	t.Setenv("LOG_HTTP_CONTENT", "true")
	t.Setenv("LOG_SQL_STATEMENT", "true")
	cleanup, err := ProtectDiagnosticLogs()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	snapshot := os.Getenv(diagnosticPolicyEnvironment)
	if snapshot == source {
		t.Fatal("Runtime would watch the deployment file")
	}
	afterStart := []byte(`{"enabled":true,"features":["sql"],"http_content":true,"sql_statement":true,"max_content_bytes":1024}`)
	if err := os.WriteFile(source, afterStart, 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		policy, err := telemetry.LoadDiagnosticLogPolicyFile(snapshot)
		if err != nil || policy.HTTPContent || policy.SQLStatement || !policy.Enabled {
			t.Fatalf("unsafe diagnostic snapshot: %v, %v", policy, err)
		}
		if policy.MaxContentBytes == 1024 && len(policy.Features) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("safe diagnostic settings did not reload")
		}
		time.Sleep(25 * time.Millisecond)
	}
	cleanup()
	if _, err := os.Stat(snapshot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("diagnostic snapshot still exists: %v", err)
	}
}
