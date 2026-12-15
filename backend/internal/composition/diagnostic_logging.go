package composition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/logging"
	"github.com/domainry/domainry-foundation/telemetry"
	"go.uber.org/zap"
)

const diagnosticPolicyEnvironment = "LOG_DIAGNOSTIC_POLICY_FILE"

// ProtectDiagnosticLogs runs before Foundation configures HTTP and SQL
// observers. Runtime watches a private policy snapshot so later edits to the
// deployment file cannot enable payload capture in this Recorder process.
func ProtectDiagnosticLogs() (func(), error) {
	if err := os.Setenv("LOG_HTTP_CONTENT", "false"); err != nil {
		return nil, err
	}
	if err := os.Setenv("LOG_SQL_STATEMENT", "false"); err != nil {
		return nil, err
	}
	path := strings.TrimSpace(os.Getenv(diagnosticPolicyEnvironment))
	if path == "" {
		return func() {}, nil
	}
	initial, err := recorderDiagnosticPolicy(path)
	if err != nil {
		return nil, err
	}
	directory, err := os.MkdirTemp("", "recorder-diagnostics-")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(directory) }
	snapshot := filepath.Join(directory, "policy.json")
	if err := replaceDiagnosticSnapshot(snapshot, initial); err != nil {
		cleanup()
		return nil, err
	}
	if err := os.Setenv(diagnosticPolicyEnvironment, snapshot); err != nil {
		cleanup()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		refreshDiagnosticSnapshot(ctx, path, snapshot, initial)
	}()
	return func() {
		cancel()
		<-done
		cleanup()
	}, nil
}

func recorderDiagnosticPolicy(path string) ([]byte, error) {
	policy, err := telemetry.LoadDiagnosticLogPolicyFile(path)
	if err != nil {
		return nil, err
	}
	policy.HTTPContent = false
	policy.SQLStatement = false
	return json.Marshal(policy)
}

func refreshDiagnosticSnapshot(ctx context.Context, source, snapshot string, previous []byte) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			next, err := recorderDiagnosticPolicy(source)
			if err == nil && !bytes.Equal(previous, next) {
				err = replaceDiagnosticSnapshot(snapshot, next)
				if err == nil {
					previous = next
				}
			}
			if err != nil && !failed {
				logging.FromContext(ctx).Warn("recording_diagnostic_policy_rejected",
					zap.String("error_code", "recorder.diagnostic_policy_invalid"),
					zap.String("error_message", "日志策略更新无效，继续使用最后一份有效配置。"))
			}
			failed = err != nil
		}
	}
}

func replaceDiagnosticSnapshot(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), "next-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
