#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$PROJECT_ROOT/scripts/verify-architecture.sh"
node --test "$PROJECT_ROOT/scripts/run-local.test.mjs" \
  "$PROJECT_ROOT/scripts/verify-deployment-identity.test.mjs" \
  "$PROJECT_ROOT/scripts/evaluate-note-drafts.test.mjs" \
  "$PROJECT_ROOT/frontend/tests/capture-continuity.node.mjs"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-http-response-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-aggregation-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-semantic-constant-gate.go" --project "$PROJECT_ROOT/backend"
mkdir -p "$PROJECT_ROOT/.build"
VERIFY_ROOT="$(mktemp -d "$PROJECT_ROOT/.build/verify.XXXXXXXX")"
trap 'rm -rf -- "$VERIFY_ROOT"' EXIT
"$PROJECT_ROOT/scripts/build.sh" "$VERIFY_ROOT/product"
(
  cd "$VERIFY_ROOT/product"
  # Validate registration offline. The real SSO exchange belongs to the runtime suite.
  IDENTITY_ENDPOINT=https://identity.invalid IDENTITY_ISSUER=https://identity.invalid \
    IDENTITY_AUDIENCE=verdent-recorder IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE= \
    IDENTITY_BROWSER_APPLICATION_CREDENTIAL=offline-model-check \
    LOG_DIRECTORY="$VERIFY_ROOT/logs" LOG_CONSOLE=false "./bin/verdent-recorder" check
)
node "$PROJECT_ROOT/scripts/quality/frontend-quality.mjs" --project "$PROJECT_ROOT/frontend" --no-build
(
  cd "$PROJECT_ROOT/backend"
  GOWORK=off go test -mod=readonly ./...
)

