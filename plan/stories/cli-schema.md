# Inspect a datasource's schema from the command line

- **slug:** `cli-schema` · **branch:** `story/cli-schema` · **depends on:** `cli-export` (PR #92)
- **size:** M — one session
- **touches:** core | docs

> **TL;DR** — `datacow tables`, `describe`, `indexes`, `fks`, and `stats` report
> the catalog without the TUI, so a script can discover what is in a datasource
> before it runs a query. `describe` also answers a configured SQL dataset from
> its query, and says plainly that indexes and foreign keys do not apply there.
> Every command takes `-o table|json|jsonl` and `--datasource`.

## Outcome

A user can learn the tables, columns, keys, indexes, and statistics of a
datasource from five documented commands whose JSON output is stable enough to
script.

## Why

`query` and `datasets` let a script read rows, but nothing let it discover the
shape of the data first. Schema introspection existed only inside the TUI. The
commands must follow the same rules as `query`: read-only connections, name
resolution through `dataset.Lookup`, typed exit codes, and no SQL in `cmd`.

## In scope

- `tables` — physical tables and views from `db.Client.ListTables`, with kind.
- `describe <name>` — columns, primary key, indexes, outbound foreign keys for a
  physical table or a perspective's parent; columns from the executor for a
  configured SQL dataset, with the catalog sections reported as not applicable.
  The kind is the catalog kind for a table or view, including a configured
  `table:` alias to a view, and `perspective` for a perspective.
- `indexes <table>`, `fks <table>`, `stats <table>`.
- `-o table|json|jsonl` on all five, and `--datasource`.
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

- `datacow tables` lists every physical table and view with `table` or `view`,
  and never a configured SQL dataset or perspective.
- `datacow describe members` shows the columns with type and nullability, the
  primary key, each index with its columns and uniqueness, and each outbound
  foreign key with its referenced table and column.
- `datacow describe <sql dataset>` shows the query's columns in order, reports
  null for the primary-key, index, and foreign-key sections, and its table view
  says those sections do not apply.
- `datacow indexes members -o json`, `datacow fks members -o json`, and
  `datacow stats <table> -o json` emit the documented shapes; unknown fields are
  `null`, never a sentinel zero.
- An unknown name exits 3 with a suggestion when a nearby name exists.
- `datacow stats <table>` on SQLite exits 1 with `statistics not available`.
- Piped output defaults to JSON lines; a terminal defaults to a table.
- `internal/architecture` passes: no raw SQL in `cmd`.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
