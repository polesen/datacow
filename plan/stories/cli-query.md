# Query and list datasets from a terminal without the TUI

- **slug:** `cli-query` · **branch:** `story/cli-query` · **depends on:** none
- **size:** M
- **touches:** core, docs

> **TL;DR** — `datacow query <name>` prints a dataset's rows to stdout and
> `datacow datasets` lists every name the command accepts. A terminal gets a
> capped table and a pipe gets JSON lines, so a script can run datacow without a
> pty. This PR is the spine the export and schema commands build on.

## Outcome

A shell script can read rows from any configured dataset, discovered table, or
saved perspective through datacow and get a stable exit code.

## Why

Datacow is a TUI today, so automation has to drive a pty or bypass the binary.
The headless commands reuse the core library and the same read-only connections,
which keeps one query path and one definition of a dataset. The flag vocabulary
introduced here (`-o`, `--filter`, `--sort`, `--columns`, `--limit`) is shared
with the formats and schema commands that follow in the stack.

## In scope

- `datacow query <dataset>` with `-o table|json|jsonl`, repeatable `--filter`,
  repeatable `--sort`, `--columns`, `--limit`, and `--datasource`.
- TTY policy: table and a 100-row cap on a terminal; JSON lines and no cap when
  stdout is piped. `--limit 0` means unlimited.
- `datacow datasets` listing configured datasets, tables, views, and
  perspectives with their kind.
- Name lookup in core: configured datasets first, then physical tables and
  views, then perspectives. Datasource scoping matches the TUI. An ambiguous
  name names both candidates; a miss suggests nearby names.
- Perspectives apply their preset columns, filters, and sort before flags. A
  flag filter replaces the preset filter on the same column.
- Exit codes: 0 ok, 1 runtime/query, 2 usage, 3 unknown dataset, 4 connect/auth.
- `db.QueryColumnProvider` implemented by Postgres, MySQL, and SQLite, used by
  `dataset.columns`, so SQL dataset column order stops being map-random. The TUI
  gets the same fix.
- `dataset.Executor.Stream` owns pagination and row callbacks. The new
  `internal/core/render` package writes table, JSON, and JSON lines to an
  `io.Writer` with no TUI dependency.
- `scripts/verify-cli.sh` drives the real binary against the SQLite sample, with
  goldens under `cmd/testdata/golden/`.

## Out of scope / What NOT to change

- CSV, TSV, XLSX, and `--export`. Those belong to the next PR; they reuse the
  `render`/`Stream` seam.
- Schema commands (`tables`, `describe`, `indexes`, `fks`, `stats`).
- TUI behaviour, except the SQL dataset column order that the provider fixes.
- A new config key or a new dependency.
- `docs/HISTORY.md`. The story moves there after merge.

## Acceptance criteria

- `datacow query users --connection-string=...` prints rows and exits 0; the
  same command piped prints JSON lines with no cap.
- `datacow query nope` exits 3 and names a near match when one exists.
- A configured SQL dataset resolves without a catalog query; a physical table
  lookup lists tables first.
- `--filter 'name=x' --sort id:desc --columns id,name --limit N` shapes the
  output, and filter values never become SQL text.
- A perspective's saved columns, filters, and sort are visible by default.
- `datacow datasets` lists each addressable name with its kind.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
