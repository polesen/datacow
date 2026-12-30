# Sort database groups by summed size in the schema browser

- **Shipped:** 2026-12-30
- **PR:** [#151](https://github.com/polesen/datacow/pull/151)

> **TL;DR** — In a grouped schema browser, pressing `s` now also sorts the
> database/schema groups themselves largest-first by their summed table
> size, and each group root shows that sum after its count. Pressing `s`
> again restores the load order, as before.

## Outcome

A user connected to several databases or schemas can press `s` once and see
which database is largest overall, not just which table is — the group
roots reorder by summed size with the total on each root, the same way
table rows already carried their own size.

## Why

Size order ([000057](000057-schema-size-sort.md)) already reordered the
datasets, so tables inside an expanded group were largest-first, but the
group roots stayed in load order and showed only a count. On a multi-
database connection the answer to "which database is eating the disk" was
still not on screen.

## In scope

- Pressing `s` in a grouped table list orders the group roots by summed
  known catalog size, largest first; groups with no known member size sort
  last by name. Tables within an expanded group keep the existing
  largest-first dataset order.
- A group root with a known sum shows it after the count, e.g.
  `▶ blog  (3)  3.5 MB`. A scoped `db <name>` banner in size order carries
  the same sum (`db blog · 3 · 3.5 MB · d change · esc all`), wrapping
  after the size on narrow panes.
- Group order and group size are derived from the sizes map already loaded
  for table sort; no new catalog query and no new stored state. The cursor
  stays on its group root across a toggle, and toggling back restores the
  load order with no size suffixes.

## Out of scope / What NOT to change

- The database picker list (`Groups()`), which stays in load order as a
  lookup list.
- Ungrouped entries, which still render before the groups in both orders.
- Size order in the row browser, SQL pane, or `goto` overlay (see 000057).
- A sum for groups whose members have no catalog sizes; they show no size
  and sort last by name.

## Acceptance criteria

- Grouped datasets where one database's sum beats another's single larger
  table order by the sum, group roots show the summed suffixes, a sizeless
  group sorts last with no suffix, and members stay largest-first
  (`TestAC_TableListSortBySize_GroupsSortBySummedSize`).
- Toggling back restores the load group order with no group size suffixes,
  and the cursor follows its group root across the toggle (covered by
  `TestAC_TableListSortBySize_GroupsSortBySummedSize`).
- The scoped banner shows the summed size in size order, wraps after it on
  a narrow pane, and omits it for a sizeless group
  (`TestTableListSortBySize_ScopedBannerShowsSummedSize`).
- The real binary sorts Postgres schema groups by summed size and back
  (`TestE2E_DatabaseGroups`, steps dg09/dg10).

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
