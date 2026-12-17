#!/usr/bin/env bash
# Isolated test issuer, Gateway HTTP handler and test consumers share the
# local alert model's network namespace. No credentials go to the model.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd)
envfile=${1:-$root/praxis-deploy/.local/console-acceptance/praxis_store_test.env}
monitor=${PRAXIS_MODEL_TEST_CONTAINER:-praxis-v014-monitoring-1}
grep -Eq '^PRAXIS_TEST_POSTGRES_DSN=postgres(ql)?://[^/]+/praxis_store_test(\?|$)' "$envfile"
tmp=$(mktemp -d)
cleanup() {
  for name in gateway plugins monitoring results; do
    if [[ -f "$tmp/$name" ]]; then rm "$tmp/$name"; fi
  done
  rmdir "$tmp"
}
trap cleanup EXIT
arch=$(docker version --format '{{.Server.Arch}}')
export GOWORK=off GOOS=linux GOARCH=$arch CGO_ENABLED=0
build_test() {
  (cd "$root/praxis-$1/backend" && go test -p 3 -c -o "$tmp/$2" "./internal/$3")
}
build_test llm-gateway gateway httpapi/modelgateway
build_test plugins plugins governance
build_test monitoring monitoring runtimebindings/monitoring/aidiagnosis
docker run --rm --network "container:$monitor" -v "$tmp:/tests:ro" --env-file "$envfile" --entrypoint sh alpine:3.23 -eu -c '
  for i in $(seq 1 90); do
    if wget -qO- http://127.0.0.1:31982/health 2>/dev/null | grep -q "\"status\":\"ok\""; then break; fi
    sleep 1
  done
  wget -qO- http://127.0.0.1:31982/health | grep -q "\"status\":\"ok\""
  export PRAXIS_LOCAL_MODEL_TEST_DIR=/tmp
  export PRAXIS_LLM_GATEWAY_PUBLIC_ORIGIN=https://gateway.example.test
  /tests/gateway -test.run "^TestLocalModelRouter$" -test.v -test.timeout 10m &
  pid=$!
  trap "touch /tmp/stop; wait $pid" EXIT
  for i in $(seq 1 100); do test -s /tmp/endpoint && break; sleep 0.1; done
  export PRAXIS_LLM_GATEWAY_URL=$(cat /tmp/endpoint)
  test -n "$PRAXIS_LLM_GATEWAY_URL"
  failed=0
  /tests/monitoring -test.v -test.run "^TestLocalModelDiagnosis$" || failed=1
  /tests/plugins -test.v -test.run "^TestLocalModelPublication$" || failed=1
  touch /tmp/stop
  trap - EXIT
  wait "$pid" || failed=1
  exit "$failed"
' | tee "$tmp/results"
for test in Router Diagnosis Publication; do
  grep -q "^--- PASS: TestLocalModel$test " "$tmp/results"
done
