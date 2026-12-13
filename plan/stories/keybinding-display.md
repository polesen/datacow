# Key hints that fit every terminal, and a reference you can actually reach

- **slug:** `keybinding-display` · **branch:** `story/keybinding-display` · **depends on:** none
- **size:** M
- **touches:** tui, docs

> **TL;DR** — The bottom bar now keeps three contextual shortcuts and always
> shows `? all` and `q quit`, so nothing is silently cut off at 60 or 80
> columns. The reference behind `?` fits 80x24 instead of clipping three
> sections. Four keys moved to match lazygit and k9s, and `q` quits from a
> screen but types inside a field.

## Outcome

A user on an 80x24 terminal can see what the current screen does and can reach
every shortcut.

## Why

Measured on the real binary: the row-browser footer needs 126 columns and the
table-list footer 114. Below that the tail vanished with no ellipsis, and the
`?` overlay itself clipped at 24 rows. Both are information loss, not density
taste. The bar was also built in three separate functions, one of which
hardcoded key labels, so the same action read differently on two screens.

## In scope

- One declared scope table in `keys`; footer and overlay both read it.
- `? all` marker plus a primaries-first order, capped at three hints.
- Packed full-screen reference that fits 80x24 and 60x20.
- `?` reachable from every screen without a focused text input.
- Modals hide the hints they intercept.
- Key renames: quit `q`, filter `f`, export `x`, paging `.`/`,`.
- Quit does not fire while a text field has focus.
- Tests: scope coverage, footer width at 40/60/80/120/200, modal hiding,
  reference completeness, `?` reachability.

## Out of scope / What NOT to change

- `<`/`>` stay as drill and referenced-by. lazygit uses them for list ends, but
  datacow already binds those to `g`/`G`, and drill has no other free pair.
- Read-only behaviour, SQL execution, the web app, and every modal's internal
  layout.
- Renaming `i` (table info) to k9s's `d`.
- `bubbles/help` stays unused; the binding model is still `bubbles/key`.

## Acceptance criteria

- No footer exceeds the terminal width at 40, 60, 80, 120 or 200 columns, with
  any status text on the left.
- A footer never loses information silently: truncated sets always carry
  `? all`.
- `?` opens from table info, the query log, the cell viewer and the error
  screen; it types into goto, the SQL editor and every filter field.
- The reference shows every binding in the map, and fits 80x24.
- Typing `q` in a query, filter or name field does not quit.
- `docs/FEATURES.md` lists the new keys.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
