#!/usr/bin/env bash
# Drive the real datacow binary through the headless commands and assert stdout,
# stderr and exit codes. Goldens live in cmd/testdata/golden/; rerun with
# UPDATE_GOLDEN=1 after an intended output change and review the diff.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

WORK="$ROOT/.tmp/cli-verify"
BIN="$WORK/datacow"
SAMPLE="$ROOT/.tmp/datacow_sample.db"
DSN="sqlite://$SAMPLE"
GOLDEN="$ROOT/cmd/testdata/golden"

rm -rf "$WORK"
mkdir -p "$WORK" "$GOLDEN"
: >"$WORK/empty.yaml"
export UPDATE_GOLDEN="${UPDATE_GOLDEN:-0}"

if ! python3 -c 'import sqlite3, sys
db = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True)
db.execute("SELECT 1 FROM alerts LIMIT 1").fetchone()' "$SAMPLE" >/dev/null 2>&1; then
  echo "verify-cli: SQLite sample missing; running make seed-sqlite"
  make seed-sqlite
fi

go build -o "$BIN" ./cmd

failures=0
pass() { printf 'ok   %s\n' "$1"; }
fail() { printf 'FAIL %s\n' "$1"; failures=$((failures + 1)); }

# check_stdout NAME GOLDEN COMMAND... — expects exit 0 and stdout equal to GOLDEN.
check_stdout() {
  local name="$1" golden="$2"
  shift 2
  local out="$WORK/$name.out" err="$WORK/$name.err" code=0
  "$@" >"$out" 2>"$err" || code=$?
  if [ "$code" -ne 0 ]; then
    fail "$name (exit $code)"
    sed 's/^/     /' "$err"
    return
  fi
  if [ "$UPDATE_GOLDEN" = "1" ]; then
    cp "$out" "$GOLDEN/$golden"
  fi
  if ! diff -u "$GOLDEN/$golden" "$out"; then
    fail "$name (golden mismatch)"
    return
  fi
  pass "$name"
}

# check_exit NAME CODE STDERR_NEEDLE COMMAND... — expects the exit code and text.
check_exit() {
  local name="$1" want="$2" needle="$3"
  shift 3
  local out="$WORK/$name.out" err="$WORK/$name.err" code=0
  "$@" >"$out" 2>"$err" || code=$?
  if [ "$code" -ne "$want" ]; then
    fail "$name (exit $code, want $want)"
    sed 's/^/     /' "$err"
    return
  fi
  if ! grep -qF -- "$needle" "$err"; then
    fail "$name (stderr has no \"$needle\")"
    sed 's/^/     /' "$err"
    return
  fi
  pass "$name"
}

Q=(query organizations --connection-string="$DSN" --sort name --limit 3 --columns name,plan)

check_stdout "query table" query_table.txt "$BIN" "${Q[@]}" -o table
check_stdout "query jsonl" query_jsonl.jsonl "$BIN" "${Q[@]}" -o jsonl
check_stdout "query json" query_json.json "$BIN" "${Q[@]}" -o json
check_stdout "query piped default" query_jsonl.jsonl "$BIN" "${Q[@]}"
check_stdout "datasets" datasets.txt "$BIN" datasets --connection-string="$DSN"

check_exit "unknown dataset exits 3" 3 "not found" \
  "$BIN" query no_such_table --connection-string="$DSN"
check_exit "missing argument exits 2" 2 "expected 1 argument" \
  "$BIN" query --connection-string="$DSN"
check_exit "no connection target exits 2" 2 "no connection" \
  "$BIN" query users --config="$WORK/empty.yaml"
check_exit "bad connection exits 4" 4 "no such file" \
  "$BIN" query organizations --connection-string="sqlite:///no/such/file.db"
check_exit "injection-shaped column exits 1" 1 "invalid filter column" \
  "$BIN" query users --connection-string="$DSN" --filter "name' OR '1'='1=x"

# An injection-shaped value stays a parameter: exit 0 and no rows.
out="$WORK/injection-value.out" err="$WORK/injection-value.err" code=0
"$BIN" query users --connection-string="$DSN" -o jsonl \
  --filter "email=alice' OR '1'='1" >"$out" 2>"$err" || code=$?
if [ "$code" -ne 0 ]; then
  fail "injection-shaped value exits 0 (exit $code)"
  sed 's/^/     /' "$err"
elif [ -s "$out" ]; then
  fail "injection-shaped value matched rows"
  sed 's/^/     /' "$out"
else
  pass "injection-shaped value stays a parameter"
fi

# A LIKE pattern may contain =, >, or < without being read as a comparison.
out="$WORK/like-value.out" err="$WORK/like-value.err" code=0
"$BIN" query users --connection-string="$DSN" -o jsonl \
  --filter "email like %=%@no-such-host.invalid" >"$out" 2>"$err" || code=$?
if [ "$code" -ne 0 ]; then
  fail "LIKE pattern with comparison characters (exit $code)"
  sed 's/^/     /' "$err"
elif [ -s "$out" ]; then
  fail "LIKE pattern with comparison characters matched rows"
  sed 's/^/     /' "$out"
else
  pass "LIKE pattern keeps comparison characters"
fi

# A config SQL dataset resolves without a catalog scan; a physical table needs one.
cat >"$WORK/datacow.yaml" <<'YAML'
datasets:
  - name: recent_orgs
    sql: "SELECT name, plan FROM organizations ORDER BY name"
YAML
if ! "$BIN" query recent_orgs --connection-string="$DSN" --config="$WORK/datacow.yaml" \
  --query-log="$WORK/sql-config.log" --limit 1 --columns name >/dev/null 2>"$WORK/sql-config.err"; then
  fail "config SQL dataset query"
  sed 's/^/     /' "$WORK/sql-config.err"
elif grep -q '"label":"list tables"' "$WORK/sql-config.log"; then
  fail "config SQL dataset queried the catalog"
else
  pass "config SQL dataset skips the catalog"
fi

if [ "$failures" -ne 0 ]; then
  echo "verify-cli: $failures check(s) failed; output in $WORK" >&2
  exit 1
fi

echo "verify-cli: PASS"
echo "verify-cli: goldens: $GOLDEN"
