#!/usr/bin/env bash
# Build and drive the real datacow binary against the sample database.
# Evidence is written to .tmp/verify-tui/<timestamp>.log.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if ! command -v expect >/dev/null 2>&1; then
  echo "verify-tui: 'expect' is required (macOS ships it; on Linux: apt install expect)" >&2
  exit 1
fi

POSTGRES_HOST="${POSTGRES_HOST:-127.0.0.1}"
DSN="${DATACOW_VERIFY_DSN:-postgres://datacow:datacow@${POSTGRES_HOST}:5432/datacow_sample}"

if ! pg_isready -h "$POSTGRES_HOST" -p 5432 -U datacow -q >/dev/null 2>&1; then
  echo "verify-tui: Postgres is not reachable; run: docker compose -f docker-compose.dev.yml up -d" >&2
  exit 1
fi

OUT="$ROOT/.tmp/verify-tui"
mkdir -p "$OUT"
stamp="$(date +%Y%m%d-%H%M%S)"
log="$OUT/$stamp.log"
bin="$OUT/datacow"

if ! psql "$DSN" -c 'SELECT 1 FROM alerts LIMIT 1' >/dev/null 2>&1; then
  echo "verify-tui: sample database missing; running make seed"
  make seed
fi

go build -o "$bin" ./cmd

markers="$log.markers"
if ! VERIFY_BIN="$bin" VERIFY_DSN="$DSN" VERIFY_LOG="$log" expect "$ROOT/scripts/verify-tui.exp" >"$markers" 2>&1; then
  echo "verify-tui: FAIL; evidence: $log" >&2
  grep -aE 'VERIFY: (PASS|FAIL)' "$markers" >&2 || true
  exit 1
fi
grep -aE 'VERIFY: PASS' "$markers" >/dev/null || {
  echo "verify-tui: FAIL; no PASS marker in $markers" >&2
  exit 1
}

echo "verify-tui: PASS"
echo "verify-tui: evidence: $log"
