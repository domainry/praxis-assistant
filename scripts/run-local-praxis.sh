#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PRODUCT_DIR="${ROOT_DIR}/.build/product"
LISTEN_HOST="${PRAXIS_HOST:-127.0.0.1}"
LISTEN_PORT="${RUNTIME_PORT:-8080}"
INFERENCE_PORT="${RECORDER_INFERENCE_PORT:-${INFERENCE_PORT:-18081}}"
export PRAXIS_PLUGINS_URL="${PRAXIS_PLUGINS_URL:-http://127.0.0.1:31950}"

if ( : </dev/tcp/"${LISTEN_HOST}"/"${LISTEN_PORT}" ) 2>/dev/null; then
  printf 'Praxis Runtime 已在 http://%s:%s 运行，复用现有实例。\n' "${LISTEN_HOST}" "${LISTEN_PORT}" >&2
  exit 0
fi

if [[ ! -x "${PRODUCT_DIR}/bin/verdent-recorder" || ! -f "${PRODUCT_DIR}/frontend/source-owned-app.tar" ]]; then
  echo "Building Praxis product bundle first..."
  "${ROOT_DIR}/scripts/build.sh"
fi

mkdir -p "${ROOT_DIR}/data/local-audio" "${ROOT_DIR}/data/local-uploads"
if [[ ! -f "${ROOT_DIR}/data/local-voiceprint.key" ]]; then
  openssl rand -hex 32 > "${ROOT_DIR}/data/local-voiceprint.key"
fi

if [[ -z "${RECORDER_NOTE_MODEL_TOKEN:-}" && -f "${ROOT_DIR}/data/secrets/meeting-model-token" ]]; then
  export RECORDER_NOTE_MODEL_ENDPOINT="${RECORDER_NOTE_MODEL_ENDPOINT:-https://api.verdent.ai/v1/chat/completions}"
  export RECORDER_NOTE_MODEL="${RECORDER_NOTE_MODEL:-deepseek-v4.1-flash}"
  export RECORDER_NOTE_MODEL_TOKEN="$(cat "${ROOT_DIR}/data/secrets/meeting-model-token")"
fi

if [[ -z "${PRAXIS_S3_BUCKET:-}" && -f "${ROOT_DIR}/data/secrets/s3.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "${ROOT_DIR}/data/secrets/s3.env"
  set +a
fi

printf '▶ Praxis Runtime listening on http://%s:%s (db=%s inference=http://127.0.0.1:%s note_model=%s s3=%s)\n' \
  "${LISTEN_HOST}" "${LISTEN_PORT}" \
  "${APP_DB_PATH:-${ROOT_DIR}/data/praxis-local.db}" \
  "${INFERENCE_PORT}" \
  "${RECORDER_NOTE_MODEL:-unconfigured}" \
  "${PRAXIS_S3_BUCKET:-unconfigured}" >&2

cd "${PRODUCT_DIR}"
exec env \
  APP_ENV="${APP_ENV:-development}" \
  PRAXIS_LOCAL_IDENTITY="${PRAXIS_LOCAL_IDENTITY:-true}" \
  DATABASE_DRIVER="${DATABASE_DRIVER:-sqlite}" \
  DATABASE_MIGRATION_MODE="${DATABASE_MIGRATION_MODE:-apply}" \
  APP_DB_PATH="${APP_DB_PATH:-${ROOT_DIR}/data/praxis-local.db}" \
  RECORDER_AUDIO_DIR="${RECORDER_AUDIO_DIR:-${ROOT_DIR}/data/local-audio}" \
  UPLOAD_DIR="${UPLOAD_DIR:-${ROOT_DIR}/data/local-uploads}" \
  RECORDER_VOICEPRINT_KEY_FILE="${RECORDER_VOICEPRINT_KEY_FILE:-${ROOT_DIR}/data/local-voiceprint.key}" \
  RECORDER_INFERENCE_URL="${RECORDER_INFERENCE_URL:-http://127.0.0.1:${INFERENCE_PORT}}" \
  INITIAL_TENANT_CODE="${INITIAL_TENANT_CODE:-main}" \
  INITIAL_TENANT_NAME="${INITIAL_TENANT_NAME:-Praxis}" \
  INITIAL_TENANT_ADMIN_LOGIN_ID="${INITIAL_TENANT_ADMIN_LOGIN_ID:-admin@example.com}" \
  INITIAL_TENANT_ADMIN_NAME="${INITIAL_TENANT_ADMIN_NAME:-Tiger}" \
  AUTH_DEFAULT_PASSWORD="${AUTH_DEFAULT_PASSWORD:-Domainry!123}" \
  AUTH_INITIAL_CREDENTIAL_ROTATION_REQUIRED="${AUTH_INITIAL_CREDENTIAL_ROTATION_REQUIRED:-false}" \
  INITIAL_WORKSPACE_CREDENTIAL_FILE="${INITIAL_WORKSPACE_CREDENTIAL_FILE:-${ROOT_DIR}/data/local-initial-credential.json}" \
  INITIAL_TENANT_CREDENTIAL_FILE="${INITIAL_TENANT_CREDENTIAL_FILE:-${ROOT_DIR}/data/local-initial-credential.json}" \
  LOG_DIAGNOSTIC_POLICY_FILE="${LOG_DIAGNOSTIC_POLICY_FILE:-${ROOT_DIR}/deploy/diagnostic-log-policy.json}" \
  HTTP_PUBLIC_ADDR="${LISTEN_HOST}:${LISTEN_PORT}" \
  HTTP_PUBLIC_ORIGINS="${HTTP_PUBLIC_ORIGINS:-http://${LISTEN_HOST}:${LISTEN_PORT}}" \
  CORS_ALLOWED_ORIGINS="${CORS_ALLOWED_ORIGINS:-http://${LISTEN_HOST}:${LISTEN_PORT}}" \
  ./bin/verdent-recorder
