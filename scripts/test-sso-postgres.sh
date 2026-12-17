#!/usr/bin/env bash
# Run the Identity federation suite on a fresh database in the local PostgreSQL container.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd)
pg=${PRAXIS_TEST_POSTGRES_CONTAINER:-praxis-v014-postgres-1}
case "$(docker exec "$pg" uname -m)" in
  aarch64|arm64) arch=arm64 ;;
  x86_64) arch=amd64 ;;
  *) echo "Unsupported PostgreSQL container architecture" >&2; exit 2 ;;
esac
tmp=$(mktemp -d)
trap 'rm "$tmp/identity.test" "$tmp/oidc_transport.go" 2>/dev/null || true; rmdir "$tmp"' EXIT
export GOWORK=off
(
  cd "$root/praxis-identity/backend"
  export PRAXIS_OIDC_TEST_FILE="$tmp/oidc_transport.go"
  cp "$root/praxis-recorder/scripts/fixtures/oidc_transport.go.txt" "$PRAXIS_OIDC_TEST_FILE"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go test -p 4 -toolexec="$root/praxis-recorder/scripts/fixtures/oidc-test-tool.sh" -c -o "$tmp/identity.test" ./internal/composition
)
# The suite requires a loopback DSN and an empty public schema owned by the matching role.
docker exec -i -u postgres "$pg" sh -eu -c '
  umask 077
  dir=$(mktemp -d)
  db=praxis_identity_test_$(openssl rand -hex 10)
  pass=$(openssl rand -hex 24)
  port=${PGPORT:-5432}
  role_created=0
  db_created=0
  cleanup() {
    cd /tmp
    rm "$dir/identity.test"
    rmdir "$dir"
    if [ "$db_created" = 1 ]; then dropdb -U "$POSTGRES_USER" "$db"; fi
    if [ "$role_created" = 1 ]; then dropuser -U "$POSTGRES_USER" "$db"; fi
  }
  trap cleanup EXIT
  cd "$dir"
  cat >identity.test
  chmod 700 identity.test
  psql -Xq -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d postgres <<SQL
CREATE ROLE $db LOGIN PASSWORD \$\$$pass\$\$;
SQL
  role_created=1
  createdb -U "$POSTGRES_USER" -O "$db" "$db"
  db_created=1
  export PRAXIS_IDENTITY_ENTERPRISE_TEST_DSN="postgresql://$db:$pass@127.0.0.1:$port/$db?sslmode=disable"
  PRAXIS_TEST_LOCAL_OIDC=1 ./identity.test -test.v -test.run "^TestEnterpriseManagementWithPostgres$" -test.timeout 180s >results || { cat results; rm results; exit 1; }
  cat results
  for subtest in enterprise_domain saml_login oidc_management_and_login_start/signed_callback; do
    grep -q -- "--- PASS: TestEnterpriseManagementWithPostgres/$subtest " results || { rm results; exit 1; }
  done
  rm results
' <"$tmp/identity.test"
(cd "$root/praxis-console/backend" && go test -count=1 -v ./internal/composition -run '^TestSSOProbe$')
(cd "$root/praxis-identity/frontend" && node --import tsx --import ./src/test/setup.ts --test src/SSOPage.test.tsx)
(cd "$root/praxis-console/frontend" && npm test -- src/modules/ssoTest.test.ts)
