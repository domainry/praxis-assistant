#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PRODUCT_ROOT="$PROJECT_ROOT/.build/product"
OUTPUT_ROOT="$PROJECT_ROOT/dist"
VERSION="${RUNTIME_VERSION:-development}"

if [[ ! -x "$PRODUCT_ROOT/bin/verdent-recorder" || \
      ! -f "$PRODUCT_ROOT/frontend/source-owned-app.tar" || \
      ! -f "$PRODUCT_ROOT/model.json" || \
      ! -f "$PRODUCT_ROOT/runtime.env" || \
      ! -f "$PRODUCT_ROOT/diagnostic-log-policy.json" ]]; then
  echo "build output is missing; run ./scripts/build.sh first" >&2
  exit 1
fi

mkdir -p "$OUTPUT_ROOT"
printf '*\n!.gitignore\n' > "$OUTPUT_ROOT/.gitignore"
tar -C "$PRODUCT_ROOT" -czf "$OUTPUT_ROOT/verdent-recorder-$VERSION.tar.gz" .
printf '%s\n' "$OUTPUT_ROOT/verdent-recorder-$VERSION.tar.gz"
