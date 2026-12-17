#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d)
trap 'if [[ -f "$tmp/secret.test" ]]; then rm "$tmp/secret.test"; fi; rmdir "$tmp"' EXIT
cd "$root/praxis-secret/backend"
GOWORK=off go test -p 3 -c -o "$tmp/secret.test" ./internal/httpapi/secretvault
"$tmp/secret.test" -test.v -test.run '^TestGitHubExchange$'
cd "$root/praxis-console/frontend"
PRAXIS_SECRET_TEST_BIN="$tmp/secret.test" npm test -- src/modules/github.test.ts src/modules/github.local.test.ts
cd "$root/praxis-control/frontend"
node --import tsx --import ./src/test/setup.ts --test src/RepositoryManagementPage.test.tsx
