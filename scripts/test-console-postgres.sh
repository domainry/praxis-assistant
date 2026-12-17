#!/usr/bin/env bash
# Run against a dedicated test database in the existing Compose network.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd)
network=${PRAXIS_TEST_NETWORK:-praxis-v014_default}
postgres=${PRAXIS_TEST_POSTGRES_CONTAINER:-praxis-v014-postgres-1}
db=${PRAXIS_TEST_POSTGRES_DB:-praxis_store_test}
user=${PRAXIS_TEST_POSTGRES_USER:-praxis_store_test}
envfile=${1:?Supply a protected env file containing PRAXIS_TEST_POSTGRES_DSN for the test database}
if ! grep -Eq '^PRAXIS_TEST_POSTGRES_DSN=postgres(ql)?://.+' "$envfile"; then
  echo "Missing PostgreSQL test URL" >&2
  exit 2
fi
tmp=$(mktemp -d)
schema=
sql() {
  docker exec "$postgres" psql -X -v ON_ERROR_STOP=1 -U "$user" -d "$db" -c "$1" >/dev/null
}
cleanup() {
  rm -rf "$tmp"
  if [[ -n "$schema" ]]; then sql "DROP SCHEMA $schema CASCADE"; fi
}
trap cleanup EXIT
arch=$(docker version --format '{{.Server.Arch}}')
docker build -q -t praxis-tests:pg-git - <<'BUILD'
FROM alpine:3.23
RUN apk add --no-cache git git-daemon && test -x "$(git --exec-path)/git-http-backend"
BUILD

for svc in control identity secret llm-usage llm-gateway git-broker plugins monitoring; do
  filter='^TestExternalDatabase.*/^postgres$|^TestPostgres.*'
  case "$svc" in
    control) pkg=runtimebindings/runtimecontrol ;;
    identity) pkg=composition; filter="$filter|^TestDeveloperRepositoryProxyIsOwnerScoped$|^TestInitialTenantBootstrapCreatesUsableLeastScopedDevelopmentAdministrator$" ;;
    secret) pkg=runtimebindings/secretvault; filter="$filter|^TestControlWorkspaceRepositoryResolution$" ;;
    llm-usage) pkg=runtimebindings/usageledger ;;
    llm-gateway) pkg=runtimebindings/modelgateway ;;
    git-broker) pkg=runtimebindings/gitbroker; filter="^Test(PrivateFetchThroughBroker|ControlResolutionJSON)$" ;;
    plugins) pkg=governance; filter='.' ;;
    monitoring) pkg=operations; filter='.' ;;
  esac
  echo "Testing $svc"
  (cd "$root/praxis-$svc/backend" && GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go test -c -o "$tmp/check" "./internal/$pkg")
  key=PRAXIS_$(echo "$svc" | tr 'a-z-' 'A-Z_')_TEST_POSTGRES
  candidate=verify_$(openssl rand -hex 10)
  sql "CREATE SCHEMA $candidate"
  schema=$candidate
  awk -v key="$key" -v schema="$schema" '/^PRAXIS_TEST_POSTGRES_DSN=/ {
    sub(/^[^=]+=/, "")
    if (/search_path=/) exit 2
    url=$0 (index($0, "?") ? "&" : "?") "search_path=" schema
    print "PRAXIS_TEST_POSTGRES_DSN=" url
    print key "_DSN=" url
    print key "_SCHEMA=" schema
  }' "$envfile" >"$tmp/env"
  docker run --rm --network "$network" --env-file "$tmp/env" -v "$tmp/check:/check:ro" \
    praxis-tests:pg-git /check -test.v -test.skip "^TestLocalModelPublication$" -test.timeout=120s -test.run "$filter" | tee "$tmp/results"
  grep -q '^--- PASS:' "$tmp/results"
  if grep -q -- '--- SKIP:' "$tmp/results"; then exit 1; fi
  sql "SET client_min_messages = warning; DROP SCHEMA $schema CASCADE"
  schema=
done

# HTTP contract checks use local in-process test servers and no database.
check_http_contract() {
  local svc=$1 pkg=$2 filter=$3
  echo "Testing $svc/$pkg"
  (cd "$root/praxis-$svc/backend" && GOWORK=off go test -count=1 -v "./internal/$pkg" -run "$filter") | tee "$tmp/results"
  grep -q '^--- PASS:' "$tmp/results"
  if grep -q -- '--- SKIP:' "$tmp/results"; then exit 1; fi
}
check_http_contract control httpapi/runtimecontrol '^TestRuntimeActionTargetsOnlyAuthenticatedOwner$'
check_http_contract secret httpapi/secretvault '^Test(GitHubExchange|ManagementCreateDerivesOwnerFromPrincipalAndNeverReturnsSecret)$'
check_http_contract console composition '^TestSSOProbe$'
check_http_contract monitoring runtimebindings/monitoring/aidiagnosis '^Test'

# A Linux Rust test executable can be supplied when cross-compiling on macOS.
if [[ -n "${PRAXIS_GUARD_TEST_BINARY:-}" ]]; then
  sed -n 's/^PRAXIS_TEST_POSTGRES_DSN=/PRAXIS_GUARD_TEST_POSTGRES_DSN=/p' "$envfile" >"$tmp/guard-env"
  docker run --rm --network "$network" --env-file "$tmp/guard-env" \
    -v "$PRAXIS_GUARD_TEST_BINARY:/check:ro" praxis-tests:pg-git \
    /check 'service::tests::' 'store::pg_tests::' --test-threads=1 | tee "$tmp/guard-results"
  grep -q 'enterprise_protection_release_lifecycle ... ok' "$tmp/guard-results"
else
  echo "Go suites only. Set PRAXIS_GUARD_TEST_BINARY to include the Rust Guard tests."
fi
