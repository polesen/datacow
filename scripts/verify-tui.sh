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

case "$DATACOW_VERIFY_DSN" in
  sqlite:*|file:*|*.db)
    dsn_path="${DATACOW_VERIFY_DSN#sqlite:}"
    dsn_path="${dsn_path#file:}"
    dsn_path="${dsn_path#//}"
    case "$dsn_path" in
      /*) ;;
      *) dsn_path="$ROOT/$dsn_path" ;;
    esac
    export DATACOW_VERIFY_DSN="sqlite://$dsn_path"
    if ! python3 -c 'import sqlite3, sys
db = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True)
db.execute("SELECT 1 FROM alerts LIMIT 1").fetchone()' "$dsn_path" >/dev/null 2>&1; then
      echo "verify-tui: SQLite sample missing; running make seed-sqlite"
      make seed-sqlite
    fi
    ;;
  *)
    if ! pg_isready -h "$POSTGRES_HOST" -p 5432 -U datacow -q >/dev/null 2>&1; then
      echo "verify-tui: Postgres is not reachable; run: docker compose -f docker-compose.dev.yml up -d" >&2
      exit 1
    fi
    if ! psql "$DATACOW_VERIFY_DSN" -c 'SELECT 1 FROM alerts LIMIT 1' >/dev/null 2>&1; then
      echo "verify-tui: sample database missing; running make seed"
      make seed
    fi
    ;;
esac

rm -rf "$ROOT/.tmp/frames"
go test ./internal/tui/ -run TestE2E_SmokeFlow -count=1 -v

echo "verify-tui: PASS"
echo "verify-tui: frames: $ROOT/.tmp/frames"
