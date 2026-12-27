#!/usr/bin/env bash
set -euo pipefail

if [ -f .env ]; then
  set -a
  # shellcheck disable=SC1091
  source .env
  set +a
fi

BASE_URL="${BASE_URL:-http://localhost:8000}"
SESSION_MS="${SESSION_MS:-10000}"

if ! command -v k6 >/dev/null 2>&1; then
  echo "error: k6 is required to run load tests (https://k6.io/)" >&2
  exit 1
fi

for tier in 10 25 40; do
  echo ""
  echo "============================================================"
  echo " Running Kizuna load test tier: ${tier} concurrent participants"
  echo "============================================================"
  VUS="${tier}" SESSION_MS="${SESSION_MS}" BASE_URL="${BASE_URL}" \
    JWT_SECRET="${JWT_SECRET:-}" ALLOWED_ORIGIN="${ALLOWED_ORIGIN:-http://localhost:5173}" \
    k6 run tests/load/meeting-load.js
done

echo ""
echo "All load tiers (10, 25, 40 participants) passed SLO thresholds."
