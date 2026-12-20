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
check_stdout "query csv" query_csv.csv "$BIN" "${Q[@]}" -o csv
check_stdout "query tsv" query_tsv.tsv "$BIN" "${Q[@]}" -o tsv
check_stdout "query piped default" query_jsonl.jsonl "$BIN" "${Q[@]}"
check_stdout "query --dataset" query_jsonl.jsonl "$BIN" query --dataset organizations --connection-string="$DSN" --sort name --limit 3 --columns name,plan
check_stdout "query DATACOW_DATASET" query_jsonl.jsonl env DATACOW_DATASET=organizations "$BIN" query --connection-string="$DSN" --sort name --limit 3 --columns name,plan
check_stdout "query ids are populated" query_ids.txt "$BIN" query organizations --connection-string="$DSN" --sort name --limit 3 --columns id,name -o table

check_stdout "datasets list" datasets_list.txt "$BIN" datasets list --connection-string="$DSN" -o table
check_stdout "datasets list json" datasets_list.json "$BIN" datasets list --connection-string="$DSN" -o json
check_stdout "datasets list jsonl" datasets_list.jsonl "$BIN" datasets list --connection-string="$DSN" -o jsonl

# A second SQLite file makes datasource selection observable.
python3 - "$WORK/other.db" <<'PY'
import sqlite3, sys
db = sqlite3.connect(sys.argv[1])
db.execute("CREATE TABLE marker (v TEXT)")
db.execute("INSERT INTO marker VALUES ('other')")
db.commit()
db.close()
PY
cat >"$WORK/datasources.yaml" <<YAML
datasources:
  - name: sample
    connection_string: "sqlite://.tmp/datacow_sample.db"
  - name: other
    connection_string: "sqlite://.tmp/cli-verify/other.db"
  - name: broken
    connection_string: "mysql://datacow:sup3rsecret@127.0.0.1:bad/app"
YAML
DSCFG="$WORK/datasources.yaml"

check_stdout "datasources list" datasources_list.txt "$BIN" datasources list --config="$DSCFG" -o table
check_stdout "datasources list json" datasources_list.json "$BIN" datasources list --config="$DSCFG" -o json
check_stdout "datasources list jsonl" datasources_list.jsonl "$BIN" datasources list --config="$DSCFG" -o jsonl
check_stdout "datasources describe" datasources_describe.txt "$BIN" datasources describe sample --config="$DSCFG" -o table
check_stdout "datasources describe json" datasources_describe.json "$BIN" datasources describe sample --config="$DSCFG" -o json
check_stdout "datasources describe jsonl" datasources_describe.jsonl "$BIN" datasources describe sample --config="$DSCFG" -o jsonl
check_stdout "datasources describe connect" datasources_describe_connect.txt "$BIN" datasources describe sample --config="$DSCFG" --connect -o table

# A malformed DSN is reported redacted, and describe is the failing path.
out="$WORK/broken.out" err="$WORK/broken.err" code=0
"$BIN" datasources describe broken --config="$DSCFG" -o json >"$out" 2>"$err" || code=$?
if [ "$code" -ne 1 ]; then
  fail "describe broken exits 1 (exit $code)"
  sed 's/^/     /' "$err"
elif grep -q 'sup3rsecret' "$out" "$err"; then
  fail "describe broken leaked the password"
elif ! grep -q 'xxxxx' "$out"; then
  fail "describe broken did not redact the DSN"
else
  pass "describe redacts a malformed DSN"
fi

out="$WORK/broken-connect.out" err="$WORK/broken-connect.err" code=0
"$BIN" datasources describe broken --config="$DSCFG" --connect -o json >"$out" 2>"$err" || code=$?
if [ "$code" -ne 4 ]; then
  fail "broken connect exits 4 (exit $code)"
  sed 's/^/     /' "$err"
elif grep -q 'sup3rsecret' "$out" "$err"; then
  fail "broken connect leaked the password"
else
  pass "broken connect exits 4 without leaking"
fi

check_stdout "query DATACOW_DATASOURCE" query_marker.jsonl env DATACOW_DATASOURCE=other "$BIN" query marker --config="$DSCFG" -o jsonl
check_stdout "datasource flag beats environment" query_marker.jsonl env DATACOW_DATASOURCE=sample "$BIN" query marker --datasource other --config="$DSCFG" -o jsonl
check_stdout "connection string beats datasource environment" query_jsonl.jsonl env DATACOW_DATASOURCE=other "$BIN" "${Q[@]}" -o jsonl

check_exit "unknown dataset exits 3" 3 "not found" \
  "$BIN" query no_such_table --connection-string="$DSN"
check_exit "unknown datasource exits 3" 3 "unknown datasource" \
  "$BIN" datasources describe nope --config="$DSCFG"
check_exit "missing dataset exits 2" 2 "DATACOW_DATASET" \
  "$BIN" query --connection-string="$DSN"
check_exit "dataset argument and flag conflict exits 2" 2 "not both" \
  "$BIN" query organizations --dataset users --connection-string="$DSN"
check_exit "too many arguments exits 2" 2 "at most 1" \
  "$BIN" query one two --connection-string="$DSN"
check_exit "describe without a target exits 2" 2 "pass a name" \
  "$BIN" datasources describe --config="$DSCFG"
check_exit "no connection target exits 2" 2 "no connection" \
  "$BIN" query users --config="$WORK/empty.yaml"
check_exit "bad connection exits 4" 4 "no such file" \
  "$BIN" query organizations --connection-string="sqlite:///no/such/file.db"
check_exit "injection-shaped column exits 1" 1 "invalid filter column" \
  "$BIN" query users --connection-string="$DSN" --filter "name' OR '1'='1=x"

# --export writes the same bytes as -o csv, keeps stdout empty, and stays silent
# on a piped stderr.
rm -f "$WORK/export.csv" "$WORK/export_stdout.csv"
if ! "$BIN" "${Q[@]}" --export "$WORK/export.csv" >"$WORK/export.out" 2>"$WORK/export.err"; then
  fail "export csv (exit $?)"
  sed 's/^/     /' "$WORK/export.err"
elif [ -s "$WORK/export.out" ]; then
  fail "export csv wrote to stdout"
  sed 's/^/     /' "$WORK/export.out"
elif [ -s "$WORK/export.err" ]; then
  fail "export csv wrote progress to a piped stderr"
  sed 's/^/     /' "$WORK/export.err"
else
  "$BIN" "${Q[@]}" -o csv >"$WORK/export_stdout.csv"
  if diff -u "$WORK/export_stdout.csv" "$WORK/export.csv"; then
    pass "export csv matches -o csv"
  else
    fail "export csv differs from -o csv"
  fi
fi

# The extension picks the format when -o is absent.
"$BIN" "${Q[@]}" --export "$WORK/export.tsv" 2>"$WORK/export-tsv.err" || { fail "export tsv"; sed 's/^/     /' "$WORK/export-tsv.err"; }
head -1 "$WORK/export.tsv" | grep -q $'name\tplan' && pass "export tsv infers the format" || fail "export tsv infers the format"
"$BIN" "${Q[@]}" --export "$WORK/export.xlsx" 2>"$WORK/export-xlsx.err" || { fail "export xlsx"; sed 's/^/     /' "$WORK/export-xlsx.err"; }
if python3 -c 'import sys, zipfile
z = zipfile.ZipFile(sys.argv[1])
assert "xl/worksheets/sheet1.xml" in z.namelist()' "$WORK/export.xlsx" 2>/dev/null; then
  pass "export xlsx is a workbook"
else
  fail "export xlsx is not a workbook"
fi

leftover="$(find "$WORK" -maxdepth 1 -name '.*.tmp-*' -print -quit)"
if [ -n "$leftover" ]; then
  fail "successful exports left a temp file: $leftover"
else
  pass "successful exports leave no temp file"
fi

# --export takes every output format, chosen by -o or the extension.
"$BIN" "${Q[@]}" --export "$WORK/export.jsonl" -o jsonl 2>"$WORK/export-jsonl.err" || { fail "export jsonl"; sed 's/^/     /' "$WORK/export-jsonl.err"; }
if python3 -c 'import json, sys
for line in open(sys.argv[1]):
    json.loads(line)' "$WORK/export.jsonl" 2>/dev/null; then
  pass "export jsonl is one JSON object per line"
else
  fail "export jsonl is not valid JSON lines"
fi
"$BIN" "${Q[@]}" --export "$WORK/export.json" 2>"$WORK/export-json.err" || { fail "export json"; sed 's/^/     /' "$WORK/export-json.err"; }
if python3 -c 'import json, sys
json.load(open(sys.argv[1]))' "$WORK/export.json" 2>/dev/null; then
  pass "export json infers the extension"
else
  fail "export json is not a JSON document"
fi

check_exit "export unknown extension exits 2" 2 "cannot infer" \
  "$BIN" "${Q[@]}" --export "$WORK/out.dat"
# --export changes the destination, not the format, so a table is valid too.
"$BIN" "${Q[@]}" --export "$WORK/export.txt" -o table 2>"$WORK/export-table.err" \
  || { fail "export table"; sed 's/^/     /' "$WORK/export-table.err"; }
if head -1 "$WORK/export.txt" | grep -q '^name '; then
  pass "export table writes a table"
else
  fail "export table writes a table"
fi

# The explicit export command shares the query writer and flag set.
"$BIN" export organizations --to "$WORK/export_cmd.csv" --connection-string="$DSN" \
  --sort name --limit 3 --columns name,plan 2>"$WORK/export-cmd.err" \
  || { fail "export command csv"; sed 's/^/     /' "$WORK/export-cmd.err"; }
if diff -u "$WORK/export_stdout.csv" "$WORK/export_cmd.csv"; then
  pass "export command csv matches query -o csv"
else
  fail "export command csv differs from query -o csv"
fi
DATACOW_DATASET=organizations "$BIN" export --to "$WORK/export_env.jsonl" --connection-string="$DSN" \
  --sort name --limit 3 --columns name,plan 2>"$WORK/export-env.err" \
  || { fail "export DATACOW_DATASET"; sed 's/^/     /' "$WORK/export-env.err"; }
if python3 -c 'import json, sys
for line in open(sys.argv[1]):
    json.loads(line)' "$WORK/export_env.jsonl" 2>/dev/null; then
  pass "export jsonl reads DATACOW_DATASET"
else
  fail "export jsonl reads DATACOW_DATASET"
fi
check_exit "export missing --to exits 2" 2 "--to is required" \
  "$BIN" export organizations --connection-string="$DSN"

# A SIGINT during --export leaves no partial file. The recursive CTE gives the
# export enough rows to still be running when the signal lands.
cat >"$WORK/slow.yaml" <<'YAML'
datasets:
  - name: slow_rows
    sql: "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c WHERE x < 5000000) SELECT x AS id FROM c"
YAML
rm -f "$WORK/interrupted.csv" "$WORK/interrupted.csv.tmp"
printf 'previous export\n' >"$WORK/interrupted.csv"
"$BIN" query slow_rows --config="$WORK/slow.yaml" --connection-string="$DSN" \
  --export "$WORK/interrupted.csv" >/dev/null 2>"$WORK/interrupted.err" &
pid=$!
sleep 0.3
kill -INT "$pid" 2>/dev/null || true
code=0
wait "$pid" || code=$?
if [ "$code" -eq 0 ]; then
  fail "interrupted export exited 0"
elif [ "$(cat "$WORK/interrupted.csv" 2>/dev/null)" != "previous export" ]; then
  fail "interrupted export changed the existing destination"
elif [ -n "$(find "$WORK" -maxdepth 1 -name '.interrupted.csv.tmp-*' -print -quit)" ]; then
  fail "interrupted export left a temp file"
else
  pass "interrupted export keeps the destination, no temp (exit $code)"
fi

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

# --- query variables -----------------------------------------------------------
# A :plan variable with a default runs without --param; --param overrides it. An
# unbound variable with no terminal is a usage error naming it; an
# injection-shaped value stays a bound parameter.
cat >"$WORK/variables.yaml" <<'YAML'
datasets:
  - name: orgs_by_plan
    sql: "SELECT name FROM organizations WHERE plan = :plan ORDER BY name"
    variables:
      - name: plan
        default: enterprise
  - name: orgs_unbound
    sql: "SELECT name FROM organizations WHERE plan = :plan ORDER BY name"
YAML
VCFG="$WORK/variables.yaml"

check_stdout "query --param overrides default" variables_pro.jsonl \
  "$BIN" query orgs_by_plan --config="$VCFG" --connection-string="$DSN" --param plan=pro -o jsonl
check_stdout "query uses the default" variables_enterprise.jsonl \
  "$BIN" query orgs_by_plan --config="$VCFG" --connection-string="$DSN" -o jsonl
check_stdout "query --param equals the default" variables_enterprise.jsonl \
  "$BIN" query orgs_by_plan --config="$VCFG" --connection-string="$DSN" --param plan=enterprise -o jsonl

check_exit "unbound variable without a terminal exits 2" 2 'query variable(s) "plan"' \
  "$BIN" query orgs_unbound --config="$VCFG" --connection-string="$DSN"

out="$WORK/variables-injection.out" err="$WORK/variables-injection.err" code=0
"$BIN" query orgs_by_plan --config="$VCFG" --connection-string="$DSN" -o jsonl \
  --param "plan=pro' OR '1'='1" >"$out" 2>"$err" || code=$?
if [ "$code" -ne 0 ]; then
  fail "injection-shaped --param exits 0 (exit $code)"
  sed 's/^/     /' "$err"
elif [ -s "$out" ]; then
  fail "injection-shaped --param matched rows"
  sed 's/^/     /' "$out"
else
  pass "injection-shaped --param value stays a parameter"
fi

# --- datasets and schema inspection ------------------------------------------
S=(--connection-string="$DSN")

# datasets describe is the universal verb: it resolves like query, so a
# configured dataset shadows a table of the same name.
check_stdout "datasets_describe_table" datasets_describe_users.txt \
  "$BIN" datasets describe users "${S[@]}" -o table
check_stdout "datasets_describe_json" datasets_describe_users.json \
  "$BIN" datasets describe users "${S[@]}" -o json
check_stdout "datasets_describe_jsonl" datasets_describe_users.jsonl \
  "$BIN" datasets describe users "${S[@]}" -o jsonl
check_stdout "datasets_describe_sql" datasets_describe_recent_orgs.txt \
  "$BIN" datasets describe recent_orgs --config="$WORK/datacow.yaml" "${S[@]}" -o table
check_stdout "datasets_describe_sql_json" datasets_describe_recent_orgs.json \
  "$BIN" datasets describe recent_orgs --config="$WORK/datacow.yaml" "${S[@]}" -o json

# schema is the physical catalog.
check_stdout "schema_list_table" schema_list.txt "$BIN" schema list "${S[@]}" -o table
check_stdout "schema_list_json" schema_list.json "$BIN" schema list "${S[@]}" -o json
check_stdout "schema_list_jsonl" schema_list.jsonl "$BIN" schema list "${S[@]}"
check_stdout "schema_describe_table" schema_describe_users.txt \
  "$BIN" schema describe users "${S[@]}" -o table
check_stdout "schema_describe_json" schema_describe_users.json \
  "$BIN" schema describe users "${S[@]}" -o json
check_stdout "schema_indexes_table" schema_indexes_users.txt \
  "$BIN" schema indexes users "${S[@]}" -o table
check_stdout "schema_indexes_json" schema_indexes_users.json \
  "$BIN" schema indexes users "${S[@]}" -o json
check_stdout "schema_fks_table" schema_fks_users.txt \
  "$BIN" schema fks users "${S[@]}" -o table
check_stdout "schema_fks_json" schema_fks_users.json \
  "$BIN" schema fks users "${S[@]}" -o json

# A catalog-backed table with no primary key reports [] so a consumer can tell
# "none" from the null a SQL dataset reports. This fixture is created here, not
# taken from the seeded sample.
python3 - "$WORK/nopk.db" <<'PYNK'
import sqlite3, sys

db = sqlite3.connect(sys.argv[1])
db.executescript("CREATE TABLE no_pk (a INTEGER, b TEXT); INSERT INTO no_pk VALUES (1, 'x');")
db.close()
PYNK
check_stdout "datasets_describe_no_pk_table" datasets_describe_no_pk.txt \
  "$BIN" datasets describe no_pk --connection-string="sqlite://$WORK/nopk.db" -o table
check_stdout "datasets_describe_no_pk_json" datasets_describe_no_pk.json \
  "$BIN" datasets describe no_pk --connection-string="sqlite://$WORK/nopk.db" -o json
if grep -qF '"primary_key": []' "$WORK/datasets_describe_no_pk_json.out"; then
  pass "no-pk table reports an empty primary_key array"
else
  fail "no-pk table primary_key is not []"
  sed 's/^/     /' "$WORK/datasets_describe_no_pk_json.out"
fi
if grep -qF '"primary_key": null' "$WORK/datasets_describe_sql_json.out"; then
  pass "sql dataset reports a null primary_key"
else
  fail "sql dataset primary_key is not null"
  sed 's/^/     /' "$WORK/datasets_describe_sql_json.out"
fi

# Config shadowing is why both verbs exist: datasets describe answers the
# configured dataset, schema describe answers the physical table of that name.
cat >"$WORK/shadow.yaml" <<'YAML'
datasets:
  - name: alerts
    sql: "SELECT 1 AS marker"
YAML
check_stdout "datasets_describe_shadowed" datasets_describe_shadowed.txt \
  "$BIN" datasets describe alerts --config="$WORK/shadow.yaml" "${S[@]}" -o table
check_stdout "schema_describe_shadowed" schema_describe_shadowed.txt \
  "$BIN" schema describe alerts --config="$WORK/shadow.yaml" "${S[@]}" -o table
if grep -qF 'kind: dataset' "$WORK/datasets_describe_shadowed.out" \
  && grep -qF 'kind: table' "$WORK/schema_describe_shadowed.out"; then
  pass "shadowed name resolves differently per verb"
else
  fail "shadowed name did not resolve per verb"
  sed 's/^/     /' "$WORK/datasets_describe_shadowed.out" "$WORK/schema_describe_shadowed.out"
fi

check_exit "datasets describe unknown exits 3" 3 "did you mean" \
  "$BIN" datasets describe usr "${S[@]}"
check_exit "schema describe unknown exits 3" 3 "did you mean" \
  "$BIN" schema describe usr "${S[@]}"
check_exit "schema describe dataset exits 3" 3 '`datacow datasets describe recent_orgs`' \
  "$BIN" schema describe recent_orgs --config="$WORK/datacow.yaml" "${S[@]}"
check_exit "schema indexes unknown exits 3" 3 "not found" \
  "$BIN" schema indexes no_such_table "${S[@]}"
check_exit "schema stats unknown exits 3" 3 "not found" \
  "$BIN" schema stats no_such_table "${S[@]}"
check_exit "schema stats unsupported on sqlite" 1 "statistics not available" \
  "$BIN" schema stats users "${S[@]}"
check_exit "schema file format exits 2" 2 "unknown output format" \
  "$BIN" schema list "${S[@]}" -o csv

# The embedded agent skill: show, install, check, and the refusal model,
# against the real binary (built above at version dev) in a temp project.
SKILLDIR="$WORK/skill-project"
SKILL_AGENTS="$SKILLDIR/.agents/skills/datacow/SKILL.md"
SKILL_CLAUDE="$SKILLDIR/.claude/skills/datacow/SKILL.md"
mkdir -p "$SKILLDIR"

code=0
"$BIN" skill show >"$WORK/skill_show.out" 2>"$WORK/skill_show.err" || code=$?
if [ "$code" -eq 0 ] && grep -qF "name: datacow" "$WORK/skill_show.out"; then
  pass "skill show"
else
  fail "skill show (exit $code)"
  sed 's/^/     /' "$WORK/skill_show.err" "$WORK/skill_show.out"
fi

code=0
(cd "$SKILLDIR" && "$BIN" skill install --harness agents,claude) \
  >"$WORK/skill_install.out" 2>"$WORK/skill_install.err" || code=$?
if [ "$code" -eq 0 ] && cmp -s "$WORK/skill_show.out" "$SKILL_AGENTS" \
  && cmp -s "$WORK/skill_show.out" "$SKILL_CLAUDE"; then
  pass "skill install writes show bytes"
else
  fail "skill install writes show bytes (exit $code)"
  sed 's/^/     /' "$WORK/skill_install.err" "$WORK/skill_install.out"
fi

code=0
(cd "$SKILLDIR" && "$BIN" skill check) >"$WORK/skill_check.out" 2>"$WORK/skill_check.err" || code=$?
if [ "$code" -eq 0 ]; then
  pass "skill check current exits 0"
else
  fail "skill check current exits 0 (exit $code)"
  sed 's/^/     /' "$WORK/skill_check.err" "$WORK/skill_check.out"
fi

printf '\nhand edit\n' >>"$SKILL_AGENTS"
code=0
(cd "$SKILLDIR" && "$BIN" skill check) >"$WORK/skill_check.out" 2>"$WORK/skill_check.err" || code=$?
if [ "$code" -eq 1 ] && grep -qF "modified" "$WORK/skill_check.out" "$WORK/skill_check.err"; then
  pass "skill check modified exits 1"
else
  fail "skill check modified exits 1 (exit $code)"
  sed 's/^/     /' "$WORK/skill_check.err" "$WORK/skill_check.out"
fi

code=0
(cd "$SKILLDIR" && "$BIN" skill install) >"$WORK/skill_install.out" 2>"$WORK/skill_install.err" || code=$?
if [ "$code" -eq 1 ] && grep -qF "hand edit" "$SKILL_AGENTS"; then
  pass "skill install refuses modified copy"
else
  fail "skill install refuses modified copy (exit $code)"
  sed 's/^/     /' "$WORK/skill_install.err" "$WORK/skill_install.out"
fi

code=0
(cd "$SKILLDIR" && "$BIN" skill install --force) >"$WORK/skill_install.out" 2>"$WORK/skill_install.err" || code=$?
if [ "$code" -eq 0 ] && cmp -s "$WORK/skill_show.out" "$SKILL_AGENTS"; then
  pass "skill install --force restores current"
else
  fail "skill install --force restores current (exit $code)"
  sed 's/^/     /' "$WORK/skill_install.err" "$WORK/skill_install.out"
fi

code=0
(cd "$SKILLDIR" && "$BIN" skill check) >"$WORK/skill_check.out" 2>"$WORK/skill_check.err" || code=$?
if [ "$code" -eq 0 ]; then
  pass "skill check after --force exits 0"
else
  fail "skill check after --force exits 0 (exit $code)"
  sed 's/^/     /' "$WORK/skill_check.err" "$WORK/skill_check.out"
fi

code=0
"$BIN" commands list -o json >"$WORK/commands_list.json" 2>"$WORK/commands_list.err" || code=$?
if [ "$code" -eq 0 ] && python3 -c '
import json, sys
entries = json.load(open(sys.argv[1]))
names = {entry["command"] for entry in entries}
assert "datacow skill install" in names, sorted(names)
' "$WORK/commands_list.json"; then
  pass "commands list json names skill install"
else
  fail "commands list json names skill install (exit $code)"
  sed 's/^/     /' "$WORK/commands_list.err" "$WORK/commands_list.json"
fi

# skill install --dry-run prints the plan and writes nothing. The harness name
# is capitalized here to pin the lowercase normalization mcp install also does.
mkdir -p "$WORK/skill-dryrun"
code=0
(cd "$WORK/skill-dryrun" && "$BIN" skill install --dry-run --harness Claude) \
  >"$WORK/skill_dryrun.out" 2>"$WORK/skill_dryrun.err" || code=$?
if [ "$code" -eq 0 ] && grep -qF "would install" "$WORK/skill_dryrun.out" \
  && [ ! -e "$WORK/skill-dryrun/.claude/skills/datacow/SKILL.md" ]; then
  pass "skill install dry-run writes nothing"
else
  fail "skill install dry-run writes nothing (exit $code)"
  sed 's/^/     /' "$WORK/skill_dryrun.err" "$WORK/skill_dryrun.out"
fi

# mcp install --dry-run prints the harness command and writes nothing.
cat >"$WORK/mcpinstall.yaml" <<'YAML'
datasources:
  - name: sample
    connection_string: "sqlite://.tmp/datacow_sample.db"
YAML
code=0
(cd "$WORK/skill-dryrun" && "$BIN" mcp install --config="$WORK/mcpinstall.yaml" \
  --harness claude --scope project --datasource sample --dry-run) \
  >"$WORK/mcpinstall.out" 2>"$WORK/mcpinstall.err" || code=$?
if [ "$code" -eq 0 ] && grep -qF "claude mcp add" "$WORK/mcpinstall.out" \
  && [ ! -e "$WORK/skill-dryrun/.mcp.json" ]; then
  pass "mcp install dry-run prints command and writes nothing"
else
  fail "mcp install dry-run prints command and writes nothing (exit $code)"
  sed 's/^/     /' "$WORK/mcpinstall.err" "$WORK/mcpinstall.out"
fi

if [ "$failures" -ne 0 ]; then
  echo "verify-cli: $failures check(s) failed; output in $WORK" >&2
  exit 1
fi

echo "verify-cli: PASS"
echo "verify-cli: goldens: $GOLDEN"
