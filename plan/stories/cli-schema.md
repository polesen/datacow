# Inspect datasets and schema from the command line

- **slug:** `cli-schema` · **branch:** `story/cli-schema` · **depends on:** `cli-export` (PR #92)
- **size:** M — one session
- **touches:** core | docs

> **TL;DR** — `datacow datasets describe <name>` answers any name `query`
> accepts, and `datacow schema list|describe|indexes|fks|stats <table>` answers
> the physical catalog, without the TUI. The two describe verbs differ on
> purpose: the dataset verb follows config shadowing, the schema verb ignores it.
> Every command takes `-o table|json|jsonl` and `--datasource`.

## Outcome

A user can learn a datasource's tables, columns, keys, indexes, and statistics
from documented noun-verb commands whose JSON output is stable enough to script.

## Why

`query` and `export` let a script read rows, but nothing let it discover the
shape of the data first. Schema introspection existed only inside the TUI. The
commands follow the same rules as `query`: read-only connections, name
resolution through `dataset.Lookup` where the name is universal, typed exit
codes, and no SQL in `cmd`.

## In scope

- `datasets describe <name>` — the universal verb. Resolves like `query`:
  configured dataset, then physical table or view, then perspective. A table or
  view reports its catalog kind, columns, primary key, indexes, and outbound
  foreign keys. A perspective reports `kind: perspective` and its parent table,
  with the catalog sections from the parent. A configured SQL dataset reports the
  columns its query returns, with the catalog sections set to `null`.
- `schema list` — physical tables and views from `db.Client.ListTables`, with
  kind.
- `schema describe <table>` — the physical catalog only. It bypasses config
  shadowing, so a table with the same name as a configured dataset still
  describes the table. A configured dataset or perspective name exits 3 with a
  pointer to `datasets describe`.
- `schema indexes <table>`, `schema fks <table>`, `schema stats <table>`.
- `-o table|json|jsonl` on every command, and `--datasource`.
- `schema.LoadTable`, which reads one table through the per-table catalog
  methods. It never takes the bulk read `schema.Load` uses, so a database that
  SQLite calls healthy still answers for a table when an unrelated object is
  broken (for example a view over a dropped table).
- `render.WriteTable`, so the schema commands and the dataset writer share one
  table renderer.

## Out of scope / What NOT to change

- Inbound and reverse foreign keys (`referenced_by`).
- Table sizes on SQLite; the driver has no statistics provider and the command
  exits 1 with a clear message.
- Arbitrary SQL input, config changes, TUI changes, new dependencies.
- `schema.Load`, the executors, and the query/export behaviour from PR 1 and 2.
- `docs/HISTORY.md` until the stack merges.

## Acceptance criteria

- `datacow schema list` lists every physical table and view with `table` or
  `view`, and never a configured SQL dataset or perspective.
- `datacow datasets describe members` shows the columns with type and
  nullability, the primary key, each index with its columns and uniqueness, and
  each outbound foreign key with its referenced table and column.
- `datacow datasets describe <sql dataset>` shows the query's columns in order,
  reports null for the primary-key, index, and foreign-key sections, and its
  table view says those sections do not apply.
- `datacow datasets describe <view alias>` reports `kind: view` and the parent
  table; a perspective reports `kind: perspective`.
- `datacow schema describe <table>` describes the physical table even when a
  configured dataset shadows the name; the two verbs are tested side by side.
- `datacow schema describe|indexes|fks|stats <sql dataset>` and any
  perspective exit 3 and name `datasets describe`.
- `datacow schema indexes members -o json`, `datacow schema fks members -o json`,
  and `datacow schema stats <table> -o json` emit the documented shapes; unknown
  fields are `null`, never a sentinel zero.
- An unknown name exits 3 with a suggestion when a nearby name exists.
- `datacow schema stats <table>` on SQLite exits 1 with `statistics not
  available`; on a view it exits 1 with a view message.
- Piped output defaults to JSON lines; a terminal defaults to a table; `-o JSON`
  works and `-o csv` exits 2.
- `internal/architecture` passes: no raw SQL in `cmd`.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
