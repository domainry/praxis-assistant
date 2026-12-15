#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CONTRACT="$PROJECT_ROOT/deploy/product.json"
ENV_FILE="${DOMAINRY_DEPLOYMENT_ENV_FILE:-}"
LOCAL_DATABASE_DRIVER="${DOMAINRY_DEPLOYMENT_LOCAL_DATABASE_DRIVER:-}"
DOCKER_NETWORK="${DOMAINRY_DEPLOYMENT_DOCKER_NETWORK:-}"

for command in git docker node; do
  command -v "$command" >/dev/null || {
    echo "$command is required for deployment verification" >&2
    exit 1
  }
done

case "$LOCAL_DATABASE_DRIVER" in
  ""|postgres) ;;
  *)
    echo "DOMAINRY_DEPLOYMENT_LOCAL_DATABASE_DRIVER only supports postgres" >&2
    exit 1
    ;;
esac

if ! REVISION="$(git -C "$PROJECT_ROOT" rev-parse --verify HEAD 2>/dev/null)"; then
  echo "deployment verification requires a committed Product Git revision" >&2
  exit 1
fi
if [[ -n "$(git -C "$PROJECT_ROOT" status --porcelain=v1 --untracked-files=all)" ]]; then
  echo "deployment verification requires a clean Product Git revision" >&2
  exit 1
fi

umask 077
VERIFY_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/domainry-deployment-verify.XXXXXX")"
IMAGE="domainry-deployment-verify:${REVISION:0:12}"
CONTAINER=""

cleanup() {
  if [[ -n "$CONTAINER" ]]; then
    docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
  fi
  rm -rf "$VERIFY_ROOT"
}
trap cleanup EXIT

source_roots="$(node - "$CONTRACT" <<'NODE'
const fs = require('node:fs');
const contract = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const expected = {
  contract_version: 'domainry-product-deployment-v1',
  deployment_type: 'fullstack',
  public_port: 8080,
  runtime_profile: 'production',
};
for (const [key, value] of Object.entries(expected)) {
  if (contract[key] !== value) throw new Error(`invalid deployment contract ${key}`);
}
const roots = ['Dockerfile', 'Dockerfile.dockerignore', 'backend', 'deploy', 'frontend', 'scripts'];
if (JSON.stringify(contract.source_roots) !== JSON.stringify(roots)) {
  throw new Error('invalid deployment source roots');
}
if (contract.database?.provider !== 'mysql' || contract.database?.migration_mode !== 'apply') {
  throw new Error('invalid production database contract');
}
if (contract.persistence?.data_path !== '/app/data' ||
    contract.persistence?.upload_path !== '/app/uploads' ||
    contract.persistence?.uid !== 10001 || contract.persistence?.gid !== 10001) {
  throw new Error('invalid persistence contract');
}
for (const root of roots) console.log(root);
NODE
)"
SOURCE_ROOTS=()
while IFS= read -r root; do
  SOURCE_ROOTS+=("$root")
done <<<"$source_roots"

if grep -Eq 'DATABASE_DRIVER[[:space:]]*=sqlite|APP_DB_PATH[[:space:]]*=' "$PROJECT_ROOT/Dockerfile"; then
  echo "the production Dockerfile contains a private SQLite smoke default" >&2
  exit 1
fi

while IFS= read -r -d '' entry; do
  metadata="${entry%%$'\t'*}"
  path="${entry#*$'\t'}"
  case "$metadata" in
    "100644 blob "*|"100755 blob "*) ;;
    *)
      echo "deployment source contains a symlink, submodule, or unsupported file mode" >&2
      exit 1
      ;;
  esac
  name="${path##*/}"
  lower="$(printf '%s' "$name" | tr '[:upper:]' '[:lower:]')"
  case "$lower" in
    .env|.env.*|*.db|*.db-shm|*.db-wal|*.sqlite|*.sqlite3|*.pem|*.key|id_rsa|id_ed25519|credentials.json|service-account.json|service_account.json|secrets.json|secrets.yaml|secrets.yml)
      echo "deployment source contains a forbidden credential or local-data path" >&2
      exit 1
      ;;
  esac
done < <(git -C "$PROJECT_ROOT" ls-tree -r -z "$REVISION" -- "${SOURCE_ROOTS[@]}")

git -C "$PROJECT_ROOT" -c tar.umask=0022 archive --format=tar "$REVISION" -- "${SOURCE_ROOTS[@]}" >"$VERIFY_ROOT/source.tar"
mkdir "$VERIFY_ROOT/context"
# Keep archived file modes inside the private directory. Docker COPY carries
# these modes to the app user's entrypoint and runtime configuration.
tar -xpf "$VERIFY_ROOT/source.tar" -C "$VERIFY_ROOT/context"
IDENTITY_CHECK="$VERIFY_ROOT/context/scripts/verify-deployment-identity.mjs"
ENV_SCHEMA="$VERIFY_ROOT/context/deploy/runtime.env.schema.json"
PRIVATE_MATERIAL_PATTERN='-----BEGIN (RSA |OPENSSH )?PRIVATE KEY-----|(https?|mysql|postgres|postgresql|redis)://[^[:space:]"'"'"'<>/:]+:[^[:space:]"'"'"'<>@]+@'
if grep -aERIl -e "$PRIVATE_MATERIAL_PATTERN" "$VERIFY_ROOT/context" >/dev/null; then
  echo "deployment source contains private key or credential URL material" >&2
  exit 1
fi
if [[ -z "$ENV_FILE" || ! -f "$ENV_FILE" ]]; then
  echo "set DOMAINRY_DEPLOYMENT_ENV_FILE to a private env file to run the database, Identity, and restart checks" >&2
  exit 1
fi
SECRET_MOUNT=/run/recorder-deployment-secrets
node "$IDENTITY_CHECK" stage-environment "$ENV_SCHEMA" "$ENV_FILE" "$VERIFY_ROOT" "$SECRET_MOUNT"
if [[ "$LOCAL_DATABASE_DRIVER" == "postgres" ]]; then
  node "$IDENTITY_CHECK" local-postgres "$VERIFY_ROOT/verifier.env"
  echo "using the explicit local PostgreSQL override for Runtime, Identity, and restart checks" >&2
else
  node "$IDENTITY_CHECK" production-database "$VERIFY_ROOT/verifier.env"
fi

# BuildKit does not include secret values in the cache key. Recheck that the
# current proxy credentials can download the locked packages on every release.
BUILD_ARGS=(build --pull=false --no-cache-filter backend-dependencies --tag "$IMAGE" --file "$VERIFY_ROOT/context/Dockerfile")
if [[ -n "${DOMAINRY_DEPLOYMENT_GO_PROXY:-}" ]]; then
  BUILD_ARGS+=(--secret id=go_module_proxy,env=DOMAINRY_DEPLOYMENT_GO_PROXY)
fi
if [[ -n "${DOMAINRY_DEPLOYMENT_GO_PROXY_NETRC:-}" ]]; then
  BUILD_ARGS+=(--secret "id=go_module_netrc,src=$DOMAINRY_DEPLOYMENT_GO_PROXY_NETRC")
fi
docker "${BUILD_ARGS[@]}" "$VERIFY_ROOT/context"

if [[ "$(docker image inspect "$IMAGE" --format '{{.Config.User}}')" != "app" ]]; then
  echo "production image must run as app (UID/GID 10001)" >&2
  exit 1
fi
if [[ "$(docker image inspect "$IMAGE" --format '{{json .Config.Entrypoint}}')" != '["/app/bin/cloud-entrypoint.sh"]' ]]; then
  echo "production image has an unexpected entrypoint" >&2
  exit 1
fi
if [[ "$(docker image inspect "$IMAGE" --format '{{json .Config.ExposedPorts}}')" != *'8080/tcp'* ]]; then
  echo "production image does not expose the contract port" >&2
  exit 1
fi
if [[ "$(docker run --rm --entrypoint /usr/bin/id "$IMAGE" -u)" != "10001" ]] ||
   [[ "$(docker run --rm --entrypoint /usr/bin/id "$IMAGE" -g)" != "10001" ]]; then
  echo "production image runtime UID/GID does not match the deployment contract" >&2
  exit 1
fi
if ! docker run --rm --entrypoint /bin/sh "$IMAGE" -c \
  'test -w /app/data && test -w /app/uploads && test -w /app/logs && ! test -w /app/bin && ! test -w /app/frontend && ! test -w /app/model.json'; then
  echo "production image writable paths do not match the deployment contract" >&2
  exit 1
fi

if docker run --rm --env TELEMETRY_EXPORTER= "$IMAGE" >"$VERIFY_ROOT/missing-database.log" 2>&1; then
  echo "production image started without DATABASE_URL or DATABASE_DSN" >&2
  exit 1
fi
if ! node "$IDENTITY_CHECK" startup-error "$VERIFY_ROOT/missing-database.log" recorder.production_database_required; then
  echo "production image did not fail with the expected database contract error" >&2
  exit 1
fi

IMAGE_CONTAINER="$(docker create "$IMAGE")"
docker export "$IMAGE_CONTAINER" -o "$VERIFY_ROOT/image.tar"
docker rm "$IMAGE_CONTAINER" >/dev/null
tar -tf "$VERIFY_ROOT/image.tar" >"$VERIFY_ROOT/image-files.txt"
mkdir "$VERIFY_ROOT/image-root"
tar -xf "$VERIFY_ROOT/image.tar" -C "$VERIFY_ROOT/image-root" app
if ! cmp -s "$VERIFY_ROOT/context/deploy/production/runtime.env" "$VERIFY_ROOT/image-root/app/runtime.env"; then
  echo "production image runtime.env differs from the source-owned production baseline" >&2
  exit 1
fi
if grep '^app/' "$VERIFY_ROOT/image-files.txt" |
  grep -Fvx 'app/runtime.env' |
  grep -E '(^|/)(\.env($|\.)|[^/]*\.env$|[^/]*\.(db|sqlite|sqlite3|pem|key)$|credentials\.json$|credential\.json$|secrets\.(json|ya?ml)$)' >/dev/null; then
  echo "production image contains a credential or local-data file under /app" >&2
  exit 1
fi
if grep -aERIl -e "$PRIVATE_MATERIAL_PATTERN" "$VERIFY_ROOT/image-root/app" >/dev/null; then
  echo "production image contains private key or credential URL material" >&2
  exit 1
fi
for required in app/bin/product-runtime app/bin/product-gateway app/bin/cloud-entrypoint.sh app/model.json app/frontend/source-owned-app.tar app/data app/uploads; do
  if ! grep -Fqx "$required" "$VERIFY_ROOT/image-files.txt" && ! grep -Fqx "$required/" "$VERIFY_ROOT/image-files.txt"; then
    echo "production image is missing required runtime path $required" >&2
    exit 1
  fi
done

(cd "$VERIFY_ROOT/context/frontend" && npm ci --no-audit --no-fund)
mkdir "$VERIFY_ROOT/data" "$VERIFY_ROOT/uploads"
docker run --rm --user 0:0 --entrypoint /bin/sh \
  -v "$VERIFY_ROOT/data:/app/data" \
  -v "$VERIFY_ROOT/uploads:/app/uploads" \
  "$IMAGE" -c 'chown -R 10001:10001 /app/data /app/uploads && chmod 0700 /app/data /app/uploads'
PORT="${DOMAINRY_DEPLOYMENT_HOST_PORT:-8080}"
if [[ ! "$PORT" =~ ^[1-9][0-9]{0,4}$ ]] || (( PORT > 65535 )); then
  echo "DOMAINRY_DEPLOYMENT_HOST_PORT must be a port between 1 and 65535" >&2
  exit 1
fi

start_runtime() {
  local container_args=(
    run -d
    --env-file "$VERIFY_ROOT/runtime.env"
    -e PORT=8080
    -e LOG_DIRECTORY=/app/logs
    -p "127.0.0.1:$PORT:8080"
    -v "$VERIFY_ROOT/data:/app/data"
    -v "$VERIFY_ROOT/uploads:/app/uploads"
  )
  if [[ "$LOCAL_DATABASE_DRIVER" == "postgres" ]]; then
    container_args+=(
      --entrypoint /app/bin/product-runtime
    )
  else
    # The test deletes its fixture through the same multi-stage product job.
    # Poll at the supported production minimum within the gate's deadline.
    container_args+=(-e RECORD_TIMER_POLL_INTERVAL=1s)
  fi
  if [[ -n "$DOCKER_NETWORK" ]]; then
    container_args+=(--network "$DOCKER_NETWORK")
  fi
  if [[ -s "$VERIFY_ROOT/container-secrets.env" ]]; then
    container_args+=(--env-file "$VERIFY_ROOT/container-secrets.env" -v "$VERIFY_ROOT/secret-files:$SECRET_MOUNT:ro")
  fi
  CONTAINER="$(docker "${container_args[@]}" "$IMAGE")" || return 1
  node --input-type=module - "$PORT" "$CONTAINER" <<'NODE'
import { execFileSync } from 'node:child_process';

const port = process.argv[2];
const container = process.argv[3];
const deadline = Date.now() + 120_000;
async function check(path) {
  const response = await fetch(`http://127.0.0.1:${port}${path}`, {cache: 'no-store'});
  if (!response.ok) return false;
  const body = await response.json();
  return body.status === 'ok';
}
while (Date.now() < deadline) {
  try {
    if (await check('/live') && await check('/ready')) process.exit(0);
  } catch {}
  try {
    if (execFileSync('docker', ['inspect', '--format', '{{.State.Running}}', container], {encoding: 'utf8'}).trim() !== 'true') {
      process.exit(1);
    }
  } catch {
    process.exit(1);
  }
  await new Promise(resolve => setTimeout(resolve, 500));
}
process.exit(1);
NODE
}

start_runtime || {
  docker logs "$CONTAINER" >"$VERIFY_ROOT/runtime.log" 2>&1 || true
  echo "production Runtime did not pass /live and /ready" >&2
  exit 1
}
RUNTIME_ORIGIN="http://127.0.0.1:$PORT"
verify_voiceprint_health() {
  # Allow the same CPU cold start as the inference Compose health check.
  local deadline=$((SECONDS + 90))
  while (( SECONDS < deadline )); do
    if docker exec "$CONTAINER" /bin/sh -c \
      'origin="${RECORDER_INFERENCE_URL:-http://127.0.0.1:8000}"; wget -q -Y off -T 3 -O - "${origin%/}/healthz"' \
      >"$VERIFY_ROOT/inference-health.json" 2>/dev/null; then
      node "$IDENTITY_CHECK" voiceprint-health "$VERIFY_ROOT/inference-health.json"
      return
    fi
    sleep 1
  done
  echo "The deployment inference service could not be reached from the Runtime container" >&2
  return 1
}

capture_logs() {
  local directory="$1"
  mkdir -p "$directory/files"
  docker logs "$CONTAINER" >"$directory/container.log" 2>&1
  docker cp "$CONTAINER:/app/logs/." "$directory/files/"
}

CREDENTIAL="${DOMAINRY_RUNTIME_CREDENTIAL:?Set the absolute path to the Enterprise verification account file}"
RECORDING_EVIDENCE="$VERIFY_ROOT/recording-evidence.json"
mkdir "$VERIFY_ROOT/verifier-logs"
(cd "$VERIFY_ROOT/context/frontend" &&
  DOMAINRY_RUNTIME_ORIGIN="$RUNTIME_ORIGIN" \
    DOMAINRY_RUNTIME_CREDENTIAL="$CREDENTIAL" \
    RECORDER_RUNTIME_TRANSCRIPT_TITLE= \
    npm run test:runtime:identity) >"$VERIFY_ROOT/verifier-logs/identity.log" 2>&1 || {
    echo "the deployment Enterprise SSO journey failed" >&2
    exit 1
  }

if [[ -n "${DOMAINRY_DEPLOYMENT_SPEECH_WAV:-}" ]]; then
  verify_voiceprint_health
fi
node "$IDENTITY_CHECK" prepare-recording "$RUNTIME_ORIGIN" "$CREDENTIAL" "$RECORDING_EVIDENCE" "${DOMAINRY_DEPLOYMENT_SPEECH_WAV:-}"
CAPTURE_STORAGE_KEY="$(node "$IDENTITY_CHECK" capture-key "$RECORDING_EVIDENCE")"

capture_first_chunk_time() {
  local receipt_path="$1"
  docker exec "$CONTAINER" /bin/sh -c \
    'find "${RECORDER_AUDIO_DIR:-/app/data/audio}" -type f -path "*/$1/capture.json" -exec cat {} \;' \
    receipt "$CAPTURE_STORAGE_KEY" > "$receipt_path"
  node "$IDENTITY_CHECK" capture-receipt "$RECORDING_EVIDENCE" "$receipt_path"
}

FIRST_CHUNK_RECEIVED_AT="$(capture_first_chunk_time "$VERIFY_ROOT/first-boot-capture.json")"

VOLUME_MARKER="$(node -e 'console.log(require("node:crypto").randomUUID())')"
docker exec "$CONTAINER" /bin/sh -c \
  'umask 077; printf "%s\n" "$1" > /app/data/.deployment-check && cp /app/data/.deployment-check /app/uploads/.deployment-check' \
  marker "$VOLUME_MARKER"
docker stop "$CONTAINER" >/dev/null
capture_logs "$VERIFY_ROOT/first-boot-logs"
docker rm "$CONTAINER" >/dev/null
CONTAINER=""

start_runtime || {
  docker logs "$CONTAINER" >"$VERIFY_ROOT/restart.log" 2>&1 || true
  echo "production Runtime did not recover after restart" >&2
  exit 1
}
docker exec "$CONTAINER" /bin/sh -c \
  'test "$(cat /app/data/.deployment-check)" = "$1" && test "$(cat /app/uploads/.deployment-check)" = "$1"' \
  marker "$VOLUME_MARKER"
if [[ "$(capture_first_chunk_time "$VERIFY_ROOT/restarted-capture.json")" != "$FIRST_CHUNK_RECEIVED_AT" ]]; then
  echo "The deployment first chunk timestamp changed after restart" >&2
  exit 1
fi
echo "Deployment first chunk receipt matched after restart"
node "$IDENTITY_CHECK" restart "$RUNTIME_ORIGIN" "$CREDENTIAL" "$RECORDING_EVIDENCE"
if [[ -n "${DOMAINRY_DEPLOYMENT_SPEECH_WAV:-}" ]]; then
  verify_voiceprint_health
fi
docker stop "$CONTAINER" >/dev/null
capture_logs "$VERIFY_ROOT/restart-logs"
node "$IDENTITY_CHECK" scan-logs "$ENV_SCHEMA" "$VERIFY_ROOT/verifier.env" \
  "$CREDENTIAL" "$VERIFY_ROOT/first-boot-logs" "$VERIFY_ROOT/restart-logs" "$VERIFY_ROOT/verifier-logs"

if [[ "$LOCAL_DATABASE_DRIVER" == "postgres" ]]; then
  echo "deployment contract and local PostgreSQL Runtime lifecycle verified for Git revision $REVISION"
else
  echo "deployment contract verified for Git revision $REVISION"
fi
