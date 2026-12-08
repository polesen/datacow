# SQLite Driver

- **Shipped:** 2026-12-08
- **Driver:** `modernc.org/sqlite` v1.64.0 (SQLite 3.54.1), pure Go

## Outcome

`datacow --connection-string=sqlite:///path/app.db` browses a SQLite file like
any other database. Tables, views, columns, foreign keys, indexes, paging,
filters, sort, export and FK drill-down all work, and `make seed` now writes a
`.tmp/datacow_sample.db` the TUI smoke test runs against.

## Why the work was not just a driver file

The `db.Dialect` constant, the SQLite keyword list and the `"` quoting default
already existed, so completions needed no change. Three vendor differences did:

- `INTEGER PRIMARY KEY` is a rowid alias with **no index row**, so the old
  primary-key heuristic (look for `PRIMARY` or `*_pkey`, else the first unique
  index) returned nothing for it and returned an unrelated unique index for a
  `UNIQUE` constraint. Primary-key discovery moved onto `db.Client`; each driver
  now reads its own catalog.
- `:memory:` gives every pooled connection its own database, and the executor
  runs COUNT and data queries concurrently. In-memory DSNs are rejected at
  `db.Connect` instead of producing a page that disagrees with its count.
- `PRAGMA` cannot take a bound parameter for a statement, but the table-valued
  forms can: `SELECT ... FROM pragma_table_info(?)`. A table named
  `x); DROP TABLE users; --` returned zero rows and dropped nothing.

## Decisions

- **Pure Go.** The release is a source tarball Homebrew builds on the user's
  machine, and nothing checks for a C toolchain. The real binary grew from 26 MB
  to 32 MB, a 5.9 MB marginal cost. An isolated program measured 8.2 MB (an empty
  main was 1,831,794 B, the same main importing the driver 10,042,018 B); the
  difference is because datacow already carries two other drivers. That measures
  size, not startup or query speed.
- **DSN forms.** `sqlite:path`, `sqlite://path`, native `file:` URIs, and bare
  paths ending in `.db`, `.sqlite` or `.sqlite3`. A missing file is an error, so
  a typo cannot silently create an empty database.
- **Read-only connections.** `query_only(1)` and `busy_timeout(5000)` ride in the
  DSN as `_pragma` values. A PRAGMA run once after open only reached the first
  pooled connection; `busy_timeout` defaults to 0.
- **No statistics.** SQLite has no catalog row counts or byte sizes. The table
  info overlay already reports "statistics not available for this database type",
  which is better than a guessed number. `dbstat` and `sqlite_stat1` are later
  work.
- **`LIKE` stays as SQLite defines it**, case-insensitive for ASCII, unlike
  Postgres. The difference is documented, not translated.

## What changed in shared code

- `internal/core/db/sqlite.go` is the driver. Table listing uses
  `pragma_table_list`, which separates real tables from FTS5 shadow tables and
  omits `sqlite_*` objects.
- `db.Client` gained `PrimaryKeyColumns`; Postgres and MySQL answer from
  `information_schema`, SQLite from `pragma_table_info`.
- The Postgres and MySQL introspection tests became one read-only conformance
  suite that takes an already-seeded client, so a write-protected client can run
  it too. SQLite runs the same suite.
- The sample generator gained a `sqlite` mode, `make seed-sqlite` loads it through
  Python's stdlib `sqlite3`, and `scripts/verify-tui.sh` recognises a SQLite DSN.

## Evidence

- `make test`: 694 pass, 1 skipped by design. `make test-race` green.
- `make lint` 0 issues; `make staticcheck` clean; `make fmt-check` clean.
- `scripts/verify-tui.sh` against the SQLite file passed. `01-table-list.txt`
  showed `sqlite:///.../datacow_sample.db` in the header and the generated tables;
  `08-table-filter.txt` showed `/al` with the emulator cursor after the text.
- The Postgres run of the same script still passes.

## Correction to 000032

That record said adding a vendor "requires only implementing `db.Client` and
returning the correct `Dialect()` constant". That held for the completion engine
only. A vendor also needs primary-key discovery, a conformance fixture, DSN
handling with its own guards, and the docs that name supported databases.

## Not included

Writes, `:memory:`, statistics, MSSQL, Oracle, HTTP API and web app work.
