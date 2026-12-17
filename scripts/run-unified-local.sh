#!/usr/bin/env bash
# Unified one-command local launcher for Praxis (Single SQLite DB + Single Runtime :8080 + Single Inference :18081)
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

export RECORDER_ASR_MODEL="${RECORDER_ASR_MODEL:-qwen3-asr-1.7b}"
export RECORDER_SPEAKER_MODEL="${RECORDER_SPEAKER_MODEL:-unified-quad}"
if [[ "$RECORDER_SPEAKER_MODEL" != "unified-quad" ]]; then
  export RECORDER_VOICE_COHORT_FILE="${RECORDER_VOICE_COHORT_FILE:-${RECORDER_VOICE_COHORT:-$ROOT_DIR/data/verification/multilingual-public/cohort-campplus-dual-multilingual.npz}}"
fi
export RECORDER_INFERENCE_ADDR="${RECORDER_INFERENCE_ADDR:-127.0.0.1}"
export RECORDER_INFERENCE_PORT="${RECORDER_INFERENCE_PORT:-${INFERENCE_PORT:-18081}}"
export RUNTIME_PORT="${RUNTIME_PORT:-8080}"

STARTED_INFERENCE_PID=""
cleanup() {
  if [[ -n "$STARTED_INFERENCE_PID" ]]; then
    kill "$STARTED_INFERENCE_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT

if [[ "${1:-}" == "--rebuild" || ! -x "$ROOT_DIR/.build/product/bin/verdent-recorder" || ! -f "$ROOT_DIR/.build/product/frontend/source-owned-app.tar" ]]; then
  echo "▶ [1/3] Building unified Praxis product bundle (.build/product)..."
  "$ROOT_DIR/scripts/build.sh"
else
  echo "▶ [1/3] Reusing existing product bundle (.build/product); pass --rebuild to rebuild."
fi

if ( : </dev/tcp/"$RECORDER_INFERENCE_ADDR"/"$RECORDER_INFERENCE_PORT" ) 2>/dev/null; then
  echo "▶ [2/3] Reusing existing Python Inference Service on http://$RECORDER_INFERENCE_ADDR:$RECORDER_INFERENCE_PORT"
else
  INFERENCE_REPO="${PRAXIS_SPEECH_INFERENCE_DIR:-$ROOT_DIR/../praxis-speech-inference}"
  if [[ -x "$INFERENCE_REPO/scripts/run-local.sh" ]]; then
    echo "▶ [2/3] Starting praxis-speech-inference on http://$RECORDER_INFERENCE_ADDR:$RECORDER_INFERENCE_PORT..."
    "$INFERENCE_REPO/scripts/run-local.sh" > "$ROOT_DIR/data/inference-local.log" 2>&1 &
    STARTED_INFERENCE_PID=$!
  else
    echo "▶ [2/3] Warning: praxis-speech-inference not running and $INFERENCE_REPO/scripts/run-local.sh not found." >&2
    echo "        Start praxis-speech-inference separately or set PRAXIS_SPEECH_INFERENCE_DIR." >&2
  fi
fi

echo "▶ [3/3] Starting unified Praxis Runtime on http://127.0.0.1:$RUNTIME_PORT"
echo "    - Database:      $ROOT_DIR/data/praxis-local.db"
echo "    - Inference:     http://$RECORDER_INFERENCE_ADDR:$RECORDER_INFERENCE_PORT (log: $ROOT_DIR/data/inference-local.log)"
echo "    - Note model: ${RECORDER_NOTE_MODEL:-unconfigured}"
exec "$ROOT_DIR/scripts/run-local-praxis.sh"
