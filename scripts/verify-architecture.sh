#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-layout-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-model-design-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-import-boundary-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-handler-boundary-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-usecase-shape-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-domain-predicate-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/backend-readquery-pagination-gate.go" --project "$PROJECT_ROOT/backend"
GOWORK=off go run "$PROJECT_ROOT/scripts/quality/agent-streaming-gate.go" --project "$PROJECT_ROOT"
