# Server-only datasource URLs browse and cross-query several databases

- **slug:** `server-only-datasource` · **branch:** `story/server-only-datasource` · **depends on:** none
- **size:** M — fits one session as four verifiable units (MySQL, Postgres,
  executor, CLI acceptance plus docs)
- **touches:** core | docs

> **TL;DR** — One credential with no database named in the URL can now browse
> a whole MySQL server and query across its databases. Postgres behaves as
> far as one session allows: it lands on the `postgres` database and lists
> every user schema. Nothing about named connections changes for existing
> users.

## Outcome

A user who omits the database name from a MySQL or Postgres URL sees every
table the credential can reach, named so it can be opened and queried.

## Why

One credential often spans several databases on a shared server. Forcing one
connection per database made that credential less useful than the access it
already had. The smallest fix is to widen what the existing catalog queries
return and let table names carry their schema, instead of adding connection
management.

## In scope

- MySQL URLs and native DSNs with no database connect server-only, list
  `database.table` names excluding the system schemas, and resolve describe,
  foreign keys, indexes, primary keys, and stats by qualified name.
- Postgres URLs with no database land on the `postgres` database. The catalog
  lists every user schema in all modes: `public` tables bare, others as
  `schema.table`; `information_schema` and `pg_%` schemas stay excluded.
- Table datasets accept one optional qualifier dot with each segment a safe
  identifier. SQL datasets keep running their SQL verbatim, so cross-database
  joins already worked there and still do.
- CLI `schema` and `query` commands work with qualified names with no new
  flags.

## Out of scope / What NOT to change

- No CLI, TUI, or config validation changes. URLs already pass through.
- No `TableEntry` schema field and no client signature changes. Consumers
  keep keying by the `Name` string, which now sometimes contains a dot.
- No connection pooling across databases on Postgres. One session is one
  database there; crossing databases needs a new connection per database.
- No SQLite server-only form. A SQLite file is already a single database.
- No identifier quoting for names outside the safe identifier pattern.
  Names with hyphens or spaces stay unreachable as table datasets, as before.

## Acceptance criteria

- `datacow schema list` against `mysql://…@host/` (or a native DSN with no
  `/dbname`, or no slash at all) returns qualified names from every
  non-system database and no system-schema tables.
- `datacow query database.table`, `schema describe database.table`, and the
  TUI row browser open a qualified MySQL table and return its rows.
- A MySQL SQL dataset joining two databases with qualified names returns
  rows on a server-only connection.
- Postgres `schema list` shows non-`public` tables qualified and `public`
  tables bare, in named and server-only connections alike, and describe,
  foreign keys, indexes, primary keys, and stats resolve qualified names.
  A Postgres URL with no database reports the `postgres` database in
  `datasources describe` and connects there.
- Named connections keep bare names and existing behaviour; the conformance
  suite stays green unchanged.
- Invalid qualified names (three segments, empty segments, unsafe
  characters) are rejected before any SQL runs, and SQLite rejects qualified
  names outright.

## Decisions

- One exported helper pair in `internal/core/db`
  (`SplitQualifiedTable` / `JoinQualifiedTable`) owns the split and join
  rules. Segment validation lives in the dataset executor with the existing
  identifier pattern.
- MySQL foreign keys name the referenced table with the same rule as the
  table list: qualified in server-only mode, and qualified in named mode
  only when the referenced schema is outside the connected database.
  Postgres qualifies a referenced table exactly when its schema is not
  `public`, matching how the referenced table itself is listed.
- Tests own their fixtures in the `datacow` database (and a created Postgres
  schema). Assertions about the seeded `datacow_sample` database run only
  when that database answers, because CI does not seed it.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
