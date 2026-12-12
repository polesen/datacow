# Inspect datasources, list datasets, and query rows from a terminal

- **slug:** `cli-query` · **branch:** `story/cli-query` · **depends on:** none
- **size:** M
- **touches:** core, docs

> **TL;DR** — The headless surface is grouped by resource: `datasources
> list|describe`, `datasets list`, and `query [<dataset>]`. A terminal gets a
> capped table and a pipe gets JSON lines, so a script can run datacow without a
> pty. This PR is the base the export and schema verbs build on.

## Outcome

A shell script can inspect how datasources are configured, list every name it
can query, and read rows from any of them, without a TUI and with a stable exit
code.

## Why

Datacow is a TUI today, so automation has to drive a pty or bypass the binary.
The headless commands reuse the core library and the same read-only connections,
which keeps one query path and one definition of a dataset. The noun-verb tree
gives PR2 and PR3 a place to add `export`, `datasets describe`, and `schema`
without another rename.

## In scope

- `datacow datasources list`: configured name, driver, address, and database from
  the config, or the `--connection-string` target. No connection.
- `datacow datasources describe [<name>] [--connect]`: driver, address,
  database, user, password source, and TLS mode; never the password. `--connect`
  pings with a 5s timeout.
- `datacow datasets list`: configured datasets, tables, views, and perspectives,
  with kind and the parent table when it differs. Bare `datasets` prints help.
- `datacow query [<dataset>]` with `-o table|json|jsonl`, repeatable `--filter`,
  repeatable `--sort`, `--columns`, `--limit`, `--dataset`, and `--datasource`.
  The name comes from the argument, then `--dataset`, then `DATACOW_DATASET`.
- Connection precedence: `--connection-string`, then `--datasource`, then
  `DATACOW_DATASOURCE`, then a single configured datasource.
- TTY policy: table and a 100-row cap on a terminal; JSON lines and no cap when
  stdout is piped. `--limit 0` means unlimited.
- Name lookup in core: configured datasets first, then physical tables and
  views, then perspectives. Datasource scoping matches the TUI. An ambiguous
  name names both candidates; a miss suggests nearby names.
- Perspectives apply their preset columns, filters, and sort before flags. A
  flag filter replaces the preset filter on the same column.
- Exit codes: 0 ok, 1 runtime/query, 2 usage, 3 unknown dataset, table, or
  datasource, 4 connect/auth.
- `db.QueryColumnProvider` implemented by Postgres, MySQL, and SQLite, used by
  `dataset.columns`, so SQL dataset column order stops being map-random. The TUI
  gets the same fix.
- `dataset.Executor.Stream` owns pagination and row callbacks. The
  `internal/core/render` package writes table, JSON, and JSON lines to an
  `io.Writer` with no TUI dependency.
- `scripts/verify-cli.sh` drives the real binary against the SQLite sample, with
  goldens under `cmd/testdata/golden/`.

## Out of scope / What NOT to change

- `datasets describe`, `schema list|describe|indexes|fks|stats`, and the `export`
  command. PR2 and PR3 add them on this tree.
- CSV, TSV, and XLSX output. PR2 owns them; `query --export` keeps working.
- TUI behaviour, except the SQL dataset column order that the provider fixes.
- A new config key or a new dependency.
- `docs/HISTORY.md`. The story moves there after merge.

## Acceptance criteria

- `datacow datasources list` and `describe` read the config without connecting,
  print no password, and `--connect` reports ok or the failure.
- `datacow datasets list` shows each addressable name, its kind, and the parent
  table when it differs; bare `datasets` prints help and exits 0.
- `datacow query users --connection-string=...` prints rows and exits 0; the
  same command piped prints JSON lines with no cap.
- `query --dataset` and `DATACOW_DATASET` name a dataset; the positional wins,
  and combining a positional with `--dataset` is a usage error.
- `DATACOW_DATASOURCE` selects a connection below `--datasource`, and
  `--connection-string` beats both.
- An unknown dataset, table, or datasource exits 3; a missing or conflicting
  selector exits 2.
- `--filter 'name=x' --sort id:desc --columns id,name --limit N` shapes the
  output, and filter values never become SQL text.
- A perspective's saved columns, filters, and sort are visible by default.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
