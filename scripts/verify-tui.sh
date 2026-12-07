#!/usr/bin/env bash
# Drive the real datacow binary against the sample database on a pseudo-terminal
# and assert on the rendered screens.
#
# Evidence is a frame per step under .tmp/frames/: the terminal screen a user
# would see, as plain text. Read those rather than trusting the exit code.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

POSTGRES_HOST="${POSTGRES_HOST:-127.0.0.1}"
export DATACOW_VERIFY_DSN="${DATACOW_VERIFY_DSN:-postgres://datacow:datacow@${POSTGRES_HOST}:5432/datacow_sample}"

if ! pg_isready -h "$POSTGRES_HOST" -p 5432 -U datacow -q >/dev/null 2>&1; then
  echo "verify-tui: Postgres is not reachable; run: docker compose -f docker-compose.dev.yml up -d" >&2
  exit 1
fi

if ! psql "$DATACOW_VERIFY_DSN" -c 'SELECT 1 FROM alerts LIMIT 1' >/dev/null 2>&1; then
  echo "verify-tui: sample database missing; running make seed"
  make seed
fi

rm -rf "$ROOT/.tmp/frames"
go test ./internal/tui/ -run TestE2E_SmokeFlow -count=1 -v

echo "verify-tui: PASS"
echo "verify-tui: frames: $ROOT/.tmp/frames"
