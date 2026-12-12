# Fix: SQLite Sample Tables Get NULL ids

`make seed-sqlite` fed Postgres DDL to SQLite, so every sample row had
`id = NULL`. The sample is the fixture the TUI smoke test and `verify-cli.sh`
drive, so CLI output, the row browser, and FK drill-down all showed empty ids on
SQLite while Postgres and MySQL were correct.

## Root cause

`scripts/generate-sample-db.py` `main()` special-cased only `mysql`:

```python
if len(sys.argv) > 1 and sys.argv[1] == 'mysql':
    print(gen.generate_mysql())
else:
    print(gen.generate_postgres())
```

`make seed-sqlite` passes `sqlite`, which fell into the `else` branch. SQLite
accepted `id BIGSERIAL PRIMARY KEY` without complaint and treated it as an
ordinary nullable column: the declared type is kept for introspection, but the
column is not the rowid alias and nothing populates it. `git log -S"sqlite"` on
the generator is empty, so the "sqlite mode" that `000035-sqlite-driver` claims
was added never existed.

## Fix

- `make_id_col` and `make_json_col` read from `ID_COLUMNS` / `JSON_COLUMNS`
  maps keyed by dialect, so an unknown dialect raises instead of producing
  Postgres DDL. SQLite gets `id INTEGER PRIMARY KEY AUTOINCREMENT`, which is the
  rowid alias and auto-populates.
- `generate_postgres` and `generate_mysql` were identical 20-line bodies, so
  they became one `generate(dialect)`. `main()` rejects an unknown dialect by
  name.
- `scripts/verify-cli.sh` gained a `query_ids.txt` golden that pins ids 1, 5 and
  10 for the three organizations it selects. On the old code the same command
  returns `NULL` for all three.

## Verification

`bash scripts/verify-cli.sh` fails on the added check before the generator
change and passes, 76 checks, after it. `make seed` and `make seed-sqlite` load
all three samples with `count(id) = count(*)`, `min(id) = 1`. The real binary
prints `{"id":1,...}` for SQLite organizations, and the FK drill filter
(`organizations` where `id = 1`) returns one row instead of none. The TUI smoke
test against the SQLite sample renders rows 1 through 29 instead of blank ids.
Postgres still reports `bigint` with a sequence, MySQL `bigint auto_increment`.
