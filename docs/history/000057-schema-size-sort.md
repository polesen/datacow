# Sort the schema browser by table size with s

- **Shipped:** 2026-12-27
- **PR:** [#148](https://github.com/polesen/datacow/pull/148)

> **TL;DR** — Pressing `s` in the table list sorts the schema browser by
> on-disk table size, largest first, with the size shown at the end of each
> row. Pressing `s` again returns to the name order the list loaded in.

## Outcome

A user who wants the biggest tables first can get them with one keypress in
pane 1, see each table's catalog size inline, and go back to name order with
the same key.

## Why

The table list opens in name order, which answers "where is X" but not "what
is eating the disk". Size is a catalog fact the drivers already report
per table (`TableStats`); fetching it for every table in one query each
makes the sort cheap enough to toggle interactively.

## In scope

- Pressing `s` in the table list toggles between the loaded name order and
  size order, largest first (`TableListSort`, shown in the footer and the
  `?` help reference under Table List).
- One catalog query per driver behind the optional `db.TableSizesProvider`
  interface, keyed by the exact `ListTables` entry name. Postgres sums
  `pg_total_relation_size`, MySQL sums `DATA_LENGTH + INDEX_LENGTH`, SQLite
  sums `dbstat` page sizes including index pages. Views and SQL datasets
  have no catalog size and sort last, by name.
- A `sort: size ↓  ·  s name` banner line above the list while size order is
  active (with a loading variant while sizes load), and a size suffix on
  each table row whose size is known.
- Perspectives stay directly under their parent table in both orders; the
  cursor stays on its dataset across a toggle; size order survives a schema
  refresh (`ctrl+r`) and perspective-save reloads.
- Drivers or wrappers without sizes report `sizes not available for this
  database`; a failed load reverts to name order with a status message.

## Out of scope / What NOT to change

- Sorting the row browser, the SQL pane, or the `goto` overlay by size.
- Persisting the sort order across sessions or datasources.
- A smallest-first direction; `s` toggles size-descending and name order.
- Per-table `TableStats` queries for the sort; sizes come from the one
  bulk catalog query. SQL stays static per driver, never built from names.

## Acceptance criteria

- `s` in the table list shows the sort banner and orders known tables
  largest first with size suffixes, unknown entries last by name, and `s`
  again restores the loaded order (`TestAC_TableListSortBySize`).
- A perspective follows its parent table when the parent moves
  (`TestTableListSortBySize_PerspectiveStaysAfterParent`).
- Cancelling with `s` while sizes load caches the late arrival without
  reordering (`TestTableListSortBySize_CancelWhileLoadingCachesSizes`), and
  a refresh reapplies size order from the cache
  (`TestTableListSortBySize_SurvivesReload`). An expansion load in flight
  across a toggle lands on its own dataset
  (`TestTableListSortBySize_ExpansionLandsOnRightDatasetAfterToggle`).
- An unsupported client keeps name order with a status message; a load
  error reverts the same way (`TestTableListSortBySize_LoadErrorReverts`).
- Each driver returns bulk sizes with views absent: SQLite against a seeded
  file (`TestSQLite_TableSizes`), Postgres and MySQL against the test
  databases (`TestPostgres_TableSizes`, `TestMySQL_TableSizes`). The logging,
  rate-limit, and schema-only wrappers forward `TableSizes`.
- The real binary toggles size order on and off against the sample database
  (`TestE2E_TableListSortBySize`).

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
