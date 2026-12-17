#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
envfile="$root/praxis-deploy/.local/console-acceptance/praxis_store_test.env"
grep -Eq '^PRAXIS_TEST_POSTGRES_DSN=postgres(ql)?://[^/]+/praxis_store_test(\?|$)' "$envfile"
tmp=$(mktemp -d)
schema=verify_$(openssl rand -hex 10)
sql(){ docker exec praxis-v014-postgres-1 psql -U praxis_store_test -d praxis_store_test -v ON_ERROR_STOP=1 -c "$1" >/dev/null; }
sql "create schema $schema"
cleanup(){
  sql "SET client_min_messages=warning; DROP SCHEMA $schema CASCADE"
  for f in check result; do if test -f "$tmp/$f";then rm "$tmp/$f";fi;done
  rmdir "$tmp"
}
trap cleanup EXIT
cd "$root/praxis-control/backend"
GOWORK=off GOOS=linux GOARCH=$(docker version --format '{{.Server.Arch}}') CGO_ENABLED=0 go test -p 3 -c -o "$tmp/check" ./internal/runtimebindings/runtimecontrol
docker run --rm --network praxis-v014_default -v "$tmp/check:/check:ro" --env-file "$envfile" -e PRAXIS_CONTROL_TEST_POSTGRES_SCHEMA="$schema" alpine:3.23 sh -ec '
case "$PRAXIS_TEST_POSTGRES_DSN" in *\?*) sep="&";; *) sep="?";; esac
export PRAXIS_CONTROL_TEST_POSTGRES_DSN="$PRAXIS_TEST_POSTGRES_DSN${sep}search_path=$PRAXIS_CONTROL_TEST_POSTGRES_SCHEMA"
/check -test.v -test.run "^TestExternalDatabaseRuntimeControlContract$/^postgres$"' |tee "$tmp/result"
grep -q -- '--- PASS: .*/project_delivery ' "$tmp/result"
