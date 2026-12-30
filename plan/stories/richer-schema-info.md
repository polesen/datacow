# Richer per-table schema detail in describe, wherever the catalog has it

- **slug:** `richer-schema-info` · **branch:** `story/richer-schema-info` · **depends on:** none
- **size:** M — one session. The shape follows the existing optional-provider
  pattern (`StatsProvider`, `ServerInfoProvider`); the work is one catalog
  query per driver plus DTO fields on three surfaces.
- **touches:** core | tui | docs

> **TL;DR** — `datacow schema describe` and the MCP `describe_dataset` tool
> now also report the static facts a catalog carries about a table: storage
> engine, row format and collation on MySQL, access method and tablespace on
> Postgres, and partitioning on both. Indexes gain their type, visibility,
> expression, and partial predicate where the driver knows them. Fields a
> driver cannot answer stay absent, so existing JSON consumers see no change
> on SQLite and only additions elsewhere.

## Outcome

Describing a MyISAM or partitioned MySQL table, a partitioned Postgres
table, or a table with gin, expression, invisible, or partial indexes shows
those facts in CLI JSON, MCP output, and the TUI, instead of a bare
name/columns/unique list.

## Why

The catalogs already record how a table is stored and how its indexes work,
and users exploring an unfamiliar database need exactly that to judge a
table at a glance. Datacow keeps the facts at the driver boundary and only
renders them, so each driver reports what its catalog genuinely knows and
nothing is invented for drivers that do not have the concept.

## In scope

- `db.Index` gains `Type` ("" = unknown), `Visible *bool` (nil = unknown),
  `Expression` ("" = none or unknown), `Partial *bool` (nil = unknown), and
  `Predicate` ("" = none or unknown), filled by the per-table `Indexes` and
  the bulk `IntrospectSchema` paths in parity:
  - MySQL: `INDEX_TYPE`, `IS_VISIBLE`, `EXPRESSION` from
    `information_schema.STATISTICS`; `Partial` stays nil (MySQL has no
    partial indexes).
  - Postgres: access-method name from `pg_am` as `Type`,
    `pg_get_expr(indexprs)` as `Expression`, and a non-null
    `pg_get_expr(indpred)` as partial with its predicate text. Expression
    indexes (attnum 0) survive via a `LEFT JOIN pg_attribute`.
  - SQLite: `Partial` from `pragma_index_list.partial`; type and expression
    stay unknown rather than invented.
- A new optional `db.TableDetailProvider` interface returns
  `TableDetailInfo{Engine, RowFormat, Collation, AccessMethod, Tablespace,
  Partitioning}` with `Partitioning{Method, Expression,
  SubpartitionMethod, SubpartitionExpression, Partitions}` and per-partition
  name, subpartition, bound description, row estimate, and total bytes.
  Forwarded by the logging, rate-limited, and schema-only wrappers with
  `ErrTableDetailUnsupported`, mirroring `ServerInfoProvider`.
  - MySQL reads the same `information_schema.TABLES` row as `TableStats`
    (engine, row format, collation) plus partitions from
    `information_schema.PARTITIONS`.
  - Postgres reads the access method and tablespace from `pg_class`, the
    partitioning scheme from `pg_partitioned_table`, and partitions via
    `pg_inherits` with `pg_get_expr(relpartbound)` bounds and
    `pg_total_relation_size` bytes. SQLite does not implement the provider.
  - Postgres `TableStats` also accepts partitioned parents (`relkind 'p'`).
- `schema.LoadTable` populates the new `TableDetail.Detail` field for
  non-views when the client implements the provider. Errors propagate like
  its other calls, except `ErrTableDetailUnsupported`, which wrappers
  return for drivers without detail and means absent, not failure. Bulk
  `Load` and the cache are untouched.
- MySQL index reads fall back to the original four-column `STATISTICS`
  select when a server lacks `INDEX_TYPE`/`IS_VISIBLE`/`EXPRESSION`
  (MariaDB, MySQL before 8.0.13), so indexes keep working there with the
  richer fields unknown.
- Surfaces: CLI `describeJSON` and MCP `describeDatasetOutput` gain the
  detail fields and partitioning object (omitempty), per-index fields are
  additive, the TUI table-info overlay shows detail rows when present, and
  the table-list index expansion appends type/visibility/expression/
  predicate when present.
- `docs/FEATURES.md` describe rows and a `TestAC_CLI17` acceptance test.

## Out of scope / What NOT to change

- Do not widen the `db.Client` interface. Table detail stays an optional
  provider so existing drivers and test doubles keep compiling.
- Do not change bulk `schema.Load` semantics or the schema cache.
  Partitioning stays a lazy per-table read in `LoadTable`.
- No `SHOW CREATE TABLE`, no SQL outside `internal/core/db`, no
  interpolated identifiers or values, and no `fmt.Sprintf`-built SQL.
- No new TUI screens, inputs, or keybindings. The existing overlay and
  index expansion carry the new information.
- Do not invent facts a driver does not have: no SQLite table detail, no
  MySQL partial indexes, no assumed btree type where unknown.
- Do not edit `go.sum`.

## Acceptance criteria

- On MySQL, describing a MyISAM table reports engine `MyISAM`; a
  `PARTITION BY RANGE` table reports method `RANGE`, its expression, and
  each partition with its bound and sizes. A FULLTEXT index reports its
  type, an invisible index reports `visible: false`, and a functional
  index reports its expression, in both per-table and bulk reads.
- On Postgres, describing a partitioned table reports
  `partitioning.method: RANGE` with its partitions and bounds, and its
  stats no longer fail with "table not found". A gin index reports
  `type: gin`; an expression index is present with its expression and an
  empty column list; a partial index reports `partial: true` with its
  predicate.
- On SQLite, a partial index reports `partial: true` and a full index
  `partial: false`, while engine and partitioning fields are absent from
  describe JSON.
- CLI and MCP describe output carry the new fields only when the driver
  reports them; existing fields are unchanged.
- The TUI table-info overlay shows engine/access-method/row-format/
  collation/tablespace and a partitioning summary when the detail is
  present, and shows none of those rows when it is empty.
- `TestAC_CLI17_SchemaDescribeRicherIndexDetail` passes, and the targeted
  driver, schema, CLI, MCP, and view tests stay green.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
