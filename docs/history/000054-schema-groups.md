# Table list groups databases and schemas as expandable roots

- **Shipped:** 2026-12-23
- **PR:** [#137](https://github.com/polesen/datacow/pull/137)

> **TL;DR** — A server-only MySQL connection or a Postgres connection with
> several schemas used to dump every qualified table into one long flat list.
> Now the table pane starts at the databases/schemas: collapsed group roots
> with counts that expand in place, `/` still filters across all of them, and
> `d` opens a picker that scopes the list to one database or schema until Esc
> brings the full list back.

## Outcome

Opening a multi-database datasource shows short group roots instead of
hundreds of flat rows, and the user can narrow to one database in two keys.

## Why

Qualified names solved correctness but not navigation. On a server with
dozens of databases and hundreds of tables, scrolling a flat list is the
bottleneck the server-only URL created. The tree root is the qualifier the
name already carries, so no new core data is needed. The picker exists
because finding one database among collapsed roots is a typing problem, not
a scrolling problem.

## In scope

- Grouping activates with at least two distinct qualifiers among table/view
  datasets. Qualifier is the prefix of the qualified name (`db.table` on
  MySQL server-only, `schema.table` on Postgres non-public schemas). Bare
  tables and YAML SQL datasets stay ungrouped at the root. The `d` picker
  opens from one qualifier up, so the key never silently does nothing when a
  qualifier exists.
- Group roots render collapsed by default with a table count. Enter or Right
  expands, Left or Enter collapses. Group roots are cursorable rows.
- `/` filter matches across all groups, collapsed or not, and within the
  active scope when scoped. Matching groups appear as visual context.
- `d` opens a database picker listing All plus each group with counts.
  Typing filters the list. Enter applies the scope. Esc closes unchanged.
  A scope banner above the list shows the active database. Esc in the table
  pane clears the scope after clearing any filter.
- Goto selection and filter clear restore a visible cursor (expand the
  target group when needed).

## Out of scope / What NOT to change

- No core changes. Dataset names already carry the qualifier. No new
  `TableEntry` field, no client signature change.
- No change to flat behaviour with fewer than two qualifiers, to named-mode
  Postgres bare names, or to row browser, export, or schema cache.
- No persistence of scope or expansion across datasource switches.
- No per-group collapse under an active scope. The picker and Esc are the
  scope controls.
- No new screen shortcuts beyond `d`. Goto (ctrl+p) stays the cross-database
  jump path.

## Acceptance criteria

- On a MySQL server-only URL with tables in two or more databases, the table
  pane opens with collapsed database roots and counts. No table rows show
  until a root expands.
- Enter/Right on a root shows only that database's tables plus existing
  expansion behaviour inside them. Down/Up move between roots and rows.
- `/orders` with all groups collapsed finds matching tables in every
  database, grouped under their roots.
- `d`, typing part of a database name, and Enter leave only that database's
  tables visible under a scope banner. Esc restores the full grouped list.
- A named Postgres URL with one non-public schema, a bare SQLite list, and
  the existing test suites are unchanged in behaviour.
- `scripts/verify-tui.sh` passes and its frames show the grouped list and
  the picker on a multi-database fixture.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook. Per the updated finish rule, this story moves to
`docs/history/` as the last commit of its PR once the PR number exists.
