package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/domainry/domainry-runtime/pkg/runtimehost"
	"github.com/jackc/pgx/v5"
	"verdent.ai/verdent-recorder/backend/backend/internal/composition"
)

const localSchema = "recorder_enterprise"

var runtimeVersion = "development"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(arguments []string) int {
	// The Runtime flag parser also treats a lone -- as a server start.
	initialize := len(arguments) == 1 && arguments[0] == "--init-enterprise"
	if !initialize && len(arguments) != 0 && !(len(arguments) == 1 && arguments[0] == "--") {
		return runtimehost.RunCommand(arguments, os.Stdout, os.Stderr, composition.Options(runtimeVersion))
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if !configuredDatabase(os.Getenv) {
		logger.Error("recorder_runtime_start_failed",
			"error_code", "recorder.runtime_database_required",
			"error_message", "本地 Recorder 仅使用 PostgreSQL praxis_recorder。请使用 ./scripts/run-local.sh 启动，部署环境请检查数据库连接配置。")
		return 1
	}
	if initialize && !prepareFirstInstallation() {
		logger.Error("recorder_runtime_start_failed",
			"error_code", "recorder.initialization_unavailable",
			"error_message", "仅可在本机 praxis_recorder 尚无 recorder_enterprise schema 时初始化一次。请检查数据库连接或使用普通启动命令。")
		return 1
	}
	cleanup, err := composition.ProtectDiagnosticLogs()
	if err != nil {
		logger.Error("recorder_runtime_start_failed",
			"error_code", "recorder.diagnostic_policy_invalid",
			"error_message", "无法初始化 Recorder 日志策略，请检查 LOG_DIAGNOSTIC_POLICY_FILE。")
		return 1
	}
	defer cleanup()
	if err := runtimehost.Run(composition.Options(runtimeVersion)); err != nil {
		logger.Error("recorder_runtime_failed",
			"error_code", "recorder.runtime_failed",
			"error_detail", err.Error(),
			"error_message", "Recorder Runtime 退出，请检查启动配置和 Runtime 进程日志。")
		return 1
	}
	return 0
}

func configuredDatabase(getenv func(string) string) bool {
	configured := func(name string) bool { return strings.TrimSpace(getenv(name)) != "" }

	driver := strings.ToLower(strings.TrimSpace(getenv("DATABASE_DRIVER")))
	if strings.EqualFold(strings.TrimSpace(getenv("APP_ENV")), "development") &&
		strings.EqualFold(strings.TrimSpace(getenv("PRAXIS_LOCAL_IDENTITY")), "true") &&
		driver == "sqlite" && configured("APP_DB_PATH") {
		return true
	}
	if configured("APP_DB_PATH") {
		return false
	}
	if configured("DATABASE_DSN") && configured("DATABASE_DSN_FILE") {
		return false
	}
	if configured("DATABASE_URL") && configured("DATABASE_URL_FILE") {
		return false
	}
	hasDSN := configured("DATABASE_DSN") || configured("DATABASE_DSN_FILE")
	hasURL := configured("DATABASE_URL") || configured("DATABASE_URL_FILE")
	switch strings.ToLower(strings.TrimSpace(getenv("APP_ENV"))) {
	case "", "development":
		if driver != "postgres" || hasURL || getenv("DATABASE_MIGRATION_MODE") != "verify" {
			return false
		}
		for _, key := range []string{"DATABASE_DSN", "DATABASE_MIGRATION_DSN", "DATABASE_MIGRATION_DSN_FILE"} {
			if configured(key) {
				return false
			}
		}
		return getenv("DATABASE_SCHEMA") == localSchema && localRecorderDatabase(getenv("DATABASE_DSN_FILE")) != nil
	case "prod", "production":
		if driver == "postgres" {
			return hasDSN && !hasURL
		}
		return hasDSN != hasURL && (driver == "mysql" || (driver == "" && hasURL))
	default:
		return false
	}
}

func localRecorderDatabase(path string) *pgx.ConnConfig {
	raw, err := os.ReadFile(path)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	cfg, err := pgx.ParseConfig(strings.TrimSpace(string(raw)))
	if err != nil || cfg.Database != "praxis_recorder" {
		return nil
	}
	if !localHost(cfg.Host) || cfg.RuntimeParams["search_path"] != "" || cfg.RuntimeParams["options"] != "" {
		return nil
	}
	for _, fallback := range cfg.Fallbacks {
		if !localHost(fallback.Host) {
			return nil
		}
	}
	return cfg
}

func localHost(host string) bool {
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// Initialization uses Runtime's schema installer only for a new local namespace.
// Refuse to apply changes to an existing installation, including a partial one.
func prepareFirstInstallation() bool {
	if os.Getenv("APP_ENV") != "development" || os.Getenv("DATABASE_SCHEMA") != localSchema {
		return false
	}
	if strings.TrimSpace(os.Getenv("IDENTITY_TENANT_ID")) == "" {
		return false
	}
	cfg := localRecorderDatabase(os.Getenv("DATABASE_DSN_FILE"))
	if cfg == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return false
	}
	defer conn.Close(ctx)
	var fresh bool
	if err := conn.QueryRow(ctx, "SELECT current_database() = 'praxis_recorder' AND to_regnamespace($1) IS NULL", localSchema).Scan(&fresh); err != nil || !fresh {
		return false
	}
	return os.Setenv("DATABASE_MIGRATION_MODE", "apply") == nil
}
