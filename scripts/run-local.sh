#!/usr/bin/env bash
set -euo pipefail

startup_failed() {
  printf '{"level":"error","event":"recorder_local_start_failed","error_code":"%s","error_message":"%s"}\n' "$1" "$2" >&2
  exit 1
}

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ $# -gt 1 || ( $# -eq 1 && "$1" != --no-build && "$1" != --init-enterprise ) ]]; then
  printf 'usage: run-local.sh [--no-build|--init-enterprise]\n' >&2
  exit 2
fi
if [[ -f "$PROJECT_ROOT/deploy/development/runtime.env" ]]; then
  while IFS= read -r line || [[ -n "$line" ]]; do
    [[ -z "$line" || "$line" == \#* ]] && continue
    name="${line%%=*}"
    if [[ ! "$name" =~ ^[A-Z_][A-Z0-9_]*$ ]]; then
      startup_failed recorder.runtime_environment_invalid '开发环境配置文件中存在无效的变量名。'
    fi
    if [[ -z ${!name+x} ]]; then
      value="${line#*=}"
      case "$value" in
        \'*\') value="${value#\'}"; value="${value%\'}" ;;
        \"*\") value="${value#\"}"; value="${value%\"}" ;;
      esac
      export "$name=$value"
    fi
  done < "$PROJECT_ROOT/deploy/development/runtime.env"
fi

LOCAL_DSN_FILE="$PROJECT_ROOT/data/postgres/.runtime-dsn"
if [[ "${APP_ENV:-development}" != development || "${DATABASE_DRIVER:-postgres}" != postgres ||
      "${DATABASE_MIGRATION_MODE:-verify}" != verify || "${DATABASE_SCHEMA:-recorder_enterprise}" != recorder_enterprise ||
      -n "${APP_DB_PATH:-}${DATABASE_URL:-}${DATABASE_URL_FILE:-}${DATABASE_DSN:-}${DATABASE_MIGRATION_DSN:-}${DATABASE_MIGRATION_DSN_FILE:-}" ]]; then
  startup_failed recorder.local_database_invalid '本地 Runtime 仅使用现有的 PostgreSQL 开发库。'
fi
case "${DATABASE_DSN_FILE:-data/postgres/.runtime-dsn}" in
  data/postgres/.runtime-dsn|"$LOCAL_DSN_FILE") ;;
  *) startup_failed recorder.local_database_invalid '本地 PostgreSQL 连接文件固定为 data/postgres/.runtime-dsn。' ;;
esac
if [[ ! -f "$LOCAL_DSN_FILE" || ! -r "$LOCAL_DSN_FILE" || ! -s "$LOCAL_DSN_FILE" ]]; then
  startup_failed recorder.local_postgres_dsn_missing '请配置本地 PostgreSQL 连接文件 data/postgres/.runtime-dsn。'
fi
export DATABASE_DRIVER=postgres DATABASE_SCHEMA=recorder_enterprise DATABASE_DSN_FILE="$LOCAL_DSN_FILE" DATABASE_MIGRATION_MODE=verify

local_directory() {
  local value="$1" expected="$2"
  if [[ "$value" != "$expected" && "$value" != "$PROJECT_ROOT/$expected" ]]; then
    startup_failed recorder.local_storage_invalid '本地录音和上传目录固定在 data/postgres/enterprise 下。'
  fi
}
local_directory "${RECORDER_AUDIO_DIR:-data/postgres/enterprise/audio}" data/postgres/enterprise/audio
local_directory "${UPLOAD_DIR:-data/postgres/enterprise/uploads}" data/postgres/enterprise/uploads
export RECORDER_AUDIO_DIR="$PROJECT_ROOT/data/postgres/enterprise/audio"
export UPLOAD_DIR="$PROJECT_ROOT/data/postgres/enterprise/uploads"
if [[ -z "${IDENTITY_BROWSER_APPLICATION_CREDENTIAL:-}" ]]; then
  export IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE="${IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE:-$PROJECT_ROOT/data/secrets/recorder-browser}"
  if [[ "$IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE" != /* ]]; then
    export IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE="$PROJECT_ROOT/$IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE"
  fi
fi
if [[ -z "${IDENTITY_SERVICE_ACCESS_TOKEN:-}" && -f "$PROJECT_ROOT/data/secrets/recorder-service" ]]; then
  export IDENTITY_SERVICE_ACCESS_TOKEN="$(cat "$PROJECT_ROOT/data/secrets/recorder-service")"
fi
if [[ "${HTTP_PUBLIC_ADDR:-127.0.0.1:8080}" != 127.0.0.1:8080 || -n "${HTTP_MANAGEMENT_ADDR:-}${HTTP_OPS_ADDR:-}" ]]; then
  startup_failed recorder.local_listener_invalid '本地 Runtime 仅监听 127.0.0.1:8080。'
fi
if ( : </dev/tcp/127.0.0.1/8080 ) 2>/dev/null; then
  startup_failed recorder.local_listener_in_use '127.0.0.1:8080 已有服务。请使用现有服务，或先停止它再启动 Recorder。'
fi

PRODUCT_ROOT="$PROJECT_ROOT/.build/product"
if [[ "${1:-}" != --no-build ]]; then
  "$PROJECT_ROOT/scripts/build.sh"
fi
if [[ ! -x "$PRODUCT_ROOT/bin/verdent-recorder" ]]; then
  startup_failed recorder.local_build_missing '缺少本地构建产物，请运行 ./scripts/build.sh。'
fi

export APP_ENV="${APP_ENV:-development}"
export LOG_LEVEL="${LOG_LEVEL:-info}"
export LOG_ENCODING="${LOG_ENCODING:-json}"
export LOG_CONSOLE="${LOG_CONSOLE:-true}"
LOG_DIRECTORY="${LOG_DIRECTORY:-logs}"
if [[ "$LOG_DIRECTORY" != /* ]]; then
  LOG_DIRECTORY="$PROJECT_ROOT/$LOG_DIRECTORY"
fi
export LOG_DIRECTORY
export LOG_MAX_FILE_SIZE_MB="${LOG_MAX_FILE_SIZE_MB:-100}"
export LOG_MAX_TOTAL_SIZE_MB="${LOG_MAX_TOTAL_SIZE_MB:-2048}"
export LOG_RETENTION_DAYS="${LOG_RETENTION_DAYS:-30}"
export LOG_DIAGNOSTIC_ENABLED="${LOG_DIAGNOSTIC_ENABLED:-true}"
export LOG_DIAGNOSTIC_FEATURES="${LOG_DIAGNOSTIC_FEATURES:-http_server,http_client,sql,redis,object_store,smtp,mqtt,filesystem,process,scanner}"
export LOG_HTTP_CONTENT="${LOG_HTTP_CONTENT:-false}"
export LOG_SQL_STATEMENT="${LOG_SQL_STATEMENT:-false}"
export LOG_CONTENT_MAX_BYTES="${LOG_CONTENT_MAX_BYTES:-16384}"
LOG_DIAGNOSTIC_POLICY_FILE="${LOG_DIAGNOSTIC_POLICY_FILE:-$PROJECT_ROOT/deploy/diagnostic-log-policy.json}"
if [[ "$LOG_DIAGNOSTIC_POLICY_FILE" != /* ]]; then
  LOG_DIAGNOSTIC_POLICY_FILE="$PROJECT_ROOT/$LOG_DIAGNOSTIC_POLICY_FILE"
fi
export LOG_DIAGNOSTIC_POLICY_FILE
export HTTP_PUBLIC_ADDR="${HTTP_PUBLIC_ADDR:-127.0.0.1:8080}"
mkdir -p "$UPLOAD_DIR" "$RECORDER_AUDIO_DIR" "$LOG_DIRECTORY"
chmod 700 "$LOG_DIRECTORY"

cd "$PRODUCT_ROOT"
if [[ "${1:-}" == --init-enterprise ]]; then
  exec "./bin/verdent-recorder" --init-enterprise
fi
exec "./bin/verdent-recorder"
