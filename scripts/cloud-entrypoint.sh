#!/bin/sh
set -eu

startup_failed() {
  printf '{"level":"error","event":"recorder_deployment_start_failed","error_code":"%s","error_message":"%s"}\n' "$1" "$2" >&2
  exit 1
}

RUNTIME_ENV_FILE="${RUNTIME_ENV_FILE:-/app/runtime.env}"
if [ ! -f "$RUNTIME_ENV_FILE" ] || [ ! -r "$RUNTIME_ENV_FILE" ]; then
  startup_failed recorder.runtime_environment_unreadable '无法读取 Runtime 环境配置文件，请检查 RUNTIME_ENV_FILE。'
fi
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in ''|'#'*) continue ;; esac
  name=${line%%=*}
  case "$name" in
    ''|[0-9]*|*[!A-Z0-9_]*)
      startup_failed recorder.runtime_environment_invalid 'Runtime 环境配置文件中存在无效的变量名。'
      ;;
  esac
  eval "runtime_env_is_set=\${$name+x}"
  if [ "$runtime_env_is_set" = x ]; then
    continue
  fi
  value=${line#*=}
  case "$value" in
    \'*\') value=${value#\'}; value=${value%\'} ;;
    \"*\") value=${value#\"}; value=${value%\"} ;;
  esac
  export "$name=$value"
done < "$RUNTIME_ENV_FILE"

# Verdent and other container hosts set PORT at runtime. Bind only the public
# listener; the management and operations listeners must not be internet-facing.
export HTTP_PUBLIC_ADDR="${HTTP_PUBLIC_ADDR:-:${PORT:-8080}}"
export LOG_ENCODING="${LOG_ENCODING:-json}"
export LOG_CONSOLE="${LOG_CONSOLE:-true}"
export LOG_DIRECTORY="${LOG_DIRECTORY:-/app/logs}"
export LOG_MAX_FILE_SIZE_MB="${LOG_MAX_FILE_SIZE_MB:-100}"
export LOG_MAX_TOTAL_SIZE_MB="${LOG_MAX_TOTAL_SIZE_MB:-2048}"
export LOG_RETENTION_DAYS="${LOG_RETENTION_DAYS:-30}"
export LOG_DIAGNOSTIC_ENABLED="${LOG_DIAGNOSTIC_ENABLED:-true}"
export LOG_DIAGNOSTIC_FEATURES="${LOG_DIAGNOSTIC_FEATURES:-http_server,http_client,sql,redis,object_store,smtp,mqtt,filesystem,process,scanner}"
export LOG_HTTP_CONTENT="${LOG_HTTP_CONTENT:-false}"
export LOG_SQL_STATEMENT="${LOG_SQL_STATEMENT:-false}"
export LOG_CONTENT_MAX_BYTES="${LOG_CONTENT_MAX_BYTES:-16384}"
export LOG_DIAGNOSTIC_POLICY_FILE="${LOG_DIAGNOSTIC_POLICY_FILE:-/app/diagnostic-log-policy.json}"

# This image owns only global process configuration. Kubernetes may inject a
# value directly or, for Runtime-declared secrets, mount it and set *_FILE.
# Tenant connections and tenant credentials remain owner-table data resolved by
# the owning module; they are never projected into process environment here.
export APP_ENV="${APP_ENV:-production}"

case "${TELEMETRY_EXPORTER:-}" in
  otlp-http)
    if [ -z "${TELEMETRY_ENDPOINT:-}" ]; then
      startup_failed recorder.telemetry_endpoint_required '使用 otlp-http 时，请配置 TELEMETRY_ENDPOINT。'
    fi
    if [ -z "${TELEMETRY_HEADERS:-}" ] && [ -z "${TELEMETRY_HEADERS_FILE:-}" ]; then
      startup_failed recorder.telemetry_credentials_required '请通过 TELEMETRY_HEADERS 或 TELEMETRY_HEADERS_FILE 配置 OTLP 认证。'
    fi
    ;;
esac

database_url_configured=false
if [ -n "${DATABASE_URL:-}" ] && [ -n "${DATABASE_URL_FILE:-}" ]; then
  startup_failed recorder.database_url_conflict 'DATABASE_URL 和 DATABASE_URL_FILE 只能配置一项。'
fi
if [ -n "${DATABASE_URL:-}" ] || [ -n "${DATABASE_URL_FILE:-}" ]; then
  database_url_configured=true
fi
database_dsn_configured=false
if [ -n "${DATABASE_DSN:-}" ] && [ -n "${DATABASE_DSN_FILE:-}" ]; then
  startup_failed recorder.database_dsn_conflict 'DATABASE_DSN 和 DATABASE_DSN_FILE 只能配置一项。'
fi
if [ -n "${DATABASE_DSN:-}" ] || [ -n "${DATABASE_DSN_FILE:-}" ]; then
  database_dsn_configured=true
fi
if [ "$database_url_configured" = true ] && [ "$database_dsn_configured" = true ]; then
  startup_failed recorder.database_sources_conflict '请在 URL 和 DSN 两种数据库配置来源中选择一种。'
fi

case "$APP_ENV" in
  prod|production)
    export APP_ENV=production
    if [ "$database_url_configured" = false ] && [ "$database_dsn_configured" = false ]; then
      startup_failed recorder.production_database_required '生产环境需要配置 DATABASE_URL 或 DATABASE_DSN。'
    fi
    if [ -n "${APP_DB_PATH:-}" ]; then
      startup_failed recorder.production_database_path_invalid '生产环境需要连接数据库服务，请移除本地 APP_DB_PATH。'
    fi
    if [ "$database_url_configured" = true ]; then
      if [ -n "${DATABASE_DRIVER:-}" ] && [ "$DATABASE_DRIVER" != "mysql" ]; then
        startup_failed recorder.production_database_driver_invalid '生产环境的 DATABASE_URL 需要 MySQL 驱动。'
      fi
      export DATABASE_DRIVER=mysql
    else
      case "${DATABASE_DRIVER:-}" in
        postgres|mysql) ;;
        *) startup_failed recorder.production_database_driver_invalid '生产环境的 DATABASE_DSN 需要 PostgreSQL 或 MySQL 驱动。' ;;
      esac
    fi
    ;;
  *)
    startup_failed recorder.production_environment_invalid '云端镜像需要 APP_ENV=production。'
    ;;
esac

export IDENTITY_AUDIENCE=verdent-recorder
if [ -z "${IDENTITY_ENDPOINT:-}" ] || [ -z "${IDENTITY_ISSUER:-}" ] || [ -z "${IDENTITY_TENANT_ID:-}" ] || [ -z "${IDENTITY_REDIRECT_URLS:-}" ]; then
  startup_failed recorder.sso_missing '请配置 Recorder 的企业登录服务参数。'
fi
if [ -n "${IDENTITY_BROWSER_APPLICATION_CREDENTIAL:-}" ] && [ -n "${IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE:-}" ]; then
  startup_failed recorder.sso_credential_conflict 'IDENTITY_BROWSER_APPLICATION_CREDENTIAL 和 IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE 只能配置一项。'
fi
if [ -z "${IDENTITY_BROWSER_APPLICATION_CREDENTIAL:-}" ] && [ -z "${IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE:-}" ]; then
  startup_failed recorder.sso_missing '请配置 Recorder 的企业登录凭据。'
fi

exec /app/bin/product-gateway
