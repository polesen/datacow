# Later — Browse several Postgres databases from one server-only datasource

- **slug:** `postgres-multi-database-browsing` · **depends on:** `server-only-datasource`
  (parked here by that story; promote to `plan/stories/` when scoped, and split
  there if it grows past one session)
- **status:** design note, not a commitment

> **TL;DR** — A Postgres URL with no database name cannot browse other
> databases today, because one Postgres session belongs to one database. This
> note compares the ways to give that credential a multi-database view and
> recommends a core connection factory that opens one read-only client per
> database on demand.

## Why this is parked

The server-only story widened the Postgres catalog to all user schemas, but a
session still lands on one database, the `postgres` maintenance database when
the URL names none. Measured on a local server: that database has no user
tables, so a server-only Postgres datasource shows no auto-discovered tables,
and SQL against another database fails with `cross-database references are
not implemented`. MySQL does not have this limit. There, a database is a
schema inside one session, so `otherdb.table` and cross-database joins work
on a single connection.

## Possibilities

### 1. Core connection factory, one client per database (recommended)

The `db` package keeps the parsed Postgres config as a template (credentials,
TLS, hosts, and read-only settings resolved once). A maintenance connection
to `postgres` lists databases from `pg_database` (connectable, non-template).
Other databases connect lazily by cloning the template and setting the
database name. Each spawned client gets the same read-only session guard as
today.

Routing lives in core, next to the executor:

- `Dataset` gains a `Database` field. Empty means the connection's own
  database, which keeps named-mode behaviour identical.
- Display names in multi-database mode are always three-part:
  `database.schema.table`, with no bare-name shortening. Single-database
  mode keeps today's names (bare in `public`, else `schema.table`).
- The resolver merges per-database table lists into one dataset list.
  Same-named tables in different databases stay distinct by qualifier.
- The executor resolves a client per `Dataset.Database` through a factory
  function and runs count, data, and column probes against that client.
  Table SQL sent to a client never carries the database segment.
- Schema cache keys include the database, so FK drill and goto entries
  cannot collide across databases. FKs never cross Postgres databases, so
  references stay inside the owning database.
- Config datasets and perspectives gain an optional `database:` key.
  Absent means the datasource's named or landing database. A saved
  perspective is then scoped to its database, so `public.orders` in two
  databases cannot overwrite each other.

Presentation follows from the core shape rather than adding a new screen:

- The table list shows the database qualifier in the name and can filter by
  it with the existing filter input.
- CLI `schema list` on a server-only Postgres URL expands all connectable
  databases. `query database.schema.table` routes to that database.
- `datasources describe` reports the database as the landing name plus a
  server-only marker, so the mode is visible without reading the URL.

Lifecycle and failure handling:

- Clients are created on first use per database, cached for the datasource
  session, and all closed together on datasource switch or quit. The
  password prompt, if any, runs once when the template is built.
- A database the credential cannot open or cannot read appears in the list
  as unavailable, with its error on open, instead of failing the whole
  datasource. Information schema visibility already hides objects the user
  cannot see.
- The database list is not capped in v1, but listing is one catalog query.
  Table discovery stays lazy per database, so a server with hundreds of
  databases only pays for databases the user opens. This needs a load test
  against a many-database fixture before promotion.

### 2. Expand one server-only datasource into many hidden datasources

At startup, list databases and synthesize one datasource per database,
reusing the existing picker, goto switcher, and per-connection caches. This
is the smallest change: no dataset, executor, or cache changes.

Costs: the unified table list disappears. Browsing means switching whole
datasources, config dataset scoping by datasource name breaks or needs
synthetic-name rules, and `datacow --datasource` selection gets ambiguous.
It is a reasonable MVP if option 1 proves too large, but it leaves config
scoping debt behind.

### 3. Server-side federation with `postgres_fdw` or `dblink`

Foreign tables or dblink calls could make one database see another.

Rejected as the product path. It needs extensions and server objects
created with elevated privileges, stores credentials inside the database,
and is unavailable or restricted on many managed Postgres services. It also
turns a read-only explorer into a component that mutates server catalog
state. Worth keeping only as a user-side workaround with raw SQL datasets.

### 4. Aggregate only in the TUI

The TUI could hold one connection per database and merge the lists itself,
with core staying single-client.

Rejected. Connection routing, dataset identity, and cache keying are core
concerns in this codebase. Putting them in views would split the rules the
CLI also needs, and every later surface (API, MCP) would re-implement them.

## Suggested shape (option 1, in order)

1. `db` package: template-based `ConnectDatabase` for Postgres, database
   listing from the maintenance connection, server-only detection before the
   `postgres` landing default is applied. Named DSNs keep one client.
2. `dataset`: `Database` field, three-part naming in multi-database mode,
   executor routing through a per-database client factory. SQL datasets
   carry the config `database:` key and still cannot join across Postgres
   databases. The server rejects that, and the error is the documentation.
3. `schema` cache and resolver: database-aware keys and merged listing.
4. TUI: qualifier display and filter. No new screen, no new keybinding.
5. CLI: expanded `schema list`, qualified `query`, inspect output.
6. Docs: FEATURES.md rows for multi-database Postgres, README paragraph.

Split warning: steps 1–3 are the risky core. If promotion sizes this past
one session, ship 1–3 with CLI coverage first and the TUI filter polish as
the follow-up story.

## Acceptance criteria (draft, for promotion)

- `datacow schema list` on `postgres://user@host` (no database) returns
  qualified entries from every connectable database, including
  `datacow_sample.public` tables as `datacow_sample.public.alerts` in
  three-part form, and excludes templates and system catalogs.
- `datacow query datacow_sample.public.alerts --limit 1` on that URL
  returns rows. The same query on a named `/datacow_sample` URL keeps its
  current bare/qualified naming.
- Opening a table from a non-landing database in the TUI shows its rows,
  and FK drill stays within that database.
- A database the credential cannot open shows as unavailable in the list
  and does not block other databases.
- Every spawned connection is read-only. A write attempt through any of
  them fails the same way it does today.
- Named Postgres and all MySQL and SQLite paths are byte-identical in
  listing names to the server-only story's behaviour.
- Switching datasources closes every per-database client. No leaked
  connections after quit, checked by counting backends in `pg_stat_activity`
  for the test user.

## Out of scope / What NOT to change

- No `postgres_fdw`, `dblink`, or any server-side object creation.
- No cross-database JOIN promise for Postgres. Table browsing is
  per-database; SQL datasets run in one database and the server enforces it.
- No change to named-mode naming, MySQL server-only behaviour, or SQLite.
- No identifier quoting beyond the existing per-segment validation. Names
  outside the safe identifier pattern stay unreachable as table datasets.
- No database cap, grouping UI, or favourites in v1. The qualifier and the
  existing filter are enough until users say otherwise.

## Open questions for promotion

- Should `pg_database` listing filter out databases where the user has no
  CONNECT privilege, or list them as unavailable? Listing is more honest
  for an explorer; probing every database to check would be slow.
- Does the config `database:` key need a migration story for perspectives
  saved before this ships? Absent means landing database, so probably not,
  but the save path must write the key when the dataset's database differs
  from the landing one.
- Should CLI `schema list` expansion be opt-in behind a flag on servers
  with many databases, or is the lazy per-database discovery enough?
