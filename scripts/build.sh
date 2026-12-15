#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUILD_ROOT="$PROJECT_ROOT/.build"
PRODUCT_ROOT="${1:-$BUILD_ROOT/product}"
if [[ $# -gt 1 || "$PRODUCT_ROOT" != /* || ( $# -eq 1 && ( -e "$PRODUCT_ROOT" || -L "$PRODUCT_ROOT" ) ) ]]; then
  echo 'usage: build.sh [new-absolute-output-directory]' >&2
  exit 2
fi

"$PROJECT_ROOT/scripts/verify-architecture.sh"

mkdir -p "$BUILD_ROOT"
printf '*\n!.gitignore\n' > "$BUILD_ROOT/.gitignore"
BUILD_STAGE="$(mktemp -d "$(dirname "$PRODUCT_ROOT")/.recorder-build.XXXXXXXX")"

cleanup() {
  if [[ ( -e "$BUILD_STAGE/previous" || -L "$BUILD_STAGE/previous" ) && ! -e "$PRODUCT_ROOT" && ! -L "$PRODUCT_ROOT" ]]; then
    if ! mv "$BUILD_STAGE/previous" "$PRODUCT_ROOT"; then
      printf 'previous build retained at %s\n' "$BUILD_STAGE/previous" >&2
      return
    fi
  fi
  rm -rf -- "$BUILD_STAGE"
}
trap cleanup EXIT
CANDIDATE="$BUILD_STAGE/product"
FRONTEND_STAGE="$BUILD_STAGE/frontend"
mkdir -p "$CANDIDATE/bin" "$CANDIDATE/frontend" "$FRONTEND_STAGE"

(
  cd "$PROJECT_ROOT/frontend"
  npm ci --no-audit --no-fund
  npm run build -- --emptyOutDir --outDir "$FRONTEND_STAGE"
)

node "$PROJECT_ROOT/scripts/write-asset-manifest.mjs" "$FRONTEND_STAGE"
(
  cd "$FRONTEND_STAGE"
  find . -type f -print | sed 's#^\./##' | LC_ALL=C sort > "$BUILD_STAGE/frontend-files.txt"
  tar -cf "$CANDIDATE/frontend/source-owned-app.tar" -T "$BUILD_STAGE/frontend-files.txt"
)

(
  cd "$PROJECT_ROOT/backend"
  if [[ ! -f go.sum ]]; then
    echo "backend/go.sum is missing; Source Foundation must resolve public modules before normal builds" >&2
    exit 1
  fi
  GOWORK=off go build -trimpath \
    -mod=readonly \
    -ldflags "-X main.runtimeVersion=${RUNTIME_VERSION:-development}" \
    -o "$CANDIDATE/bin/verdent-recorder" ./cmd/runtime
)
cp "$PROJECT_ROOT/backend/model.json" "$CANDIDATE/model.json"
cp "$PROJECT_ROOT/deploy/production/runtime.env" "$CANDIDATE/runtime.env"
cp "$PROJECT_ROOT/deploy/diagnostic-log-policy.json" "$CANDIDATE/diagnostic-log-policy.json"

# Publish the complete artifact only after both builds and packaging succeed.
if [[ -e "$PRODUCT_ROOT" || -L "$PRODUCT_ROOT" ]]; then
  mv "$PRODUCT_ROOT" "$BUILD_STAGE/previous"
fi
mv "$CANDIDATE" "$PRODUCT_ROOT"
