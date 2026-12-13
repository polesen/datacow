# Key hints that fit every terminal, and a reference you can reach

- **Shipped:** 2026-12-13
- **PR:** [#100](https://github.com/polesen/datacow/pull/100)

> **TL;DR** — The bottom bar keeps three contextual hints plus `? all` and
> `q quit`, so it cannot draw past the terminal or lose hints without saying so.
> The `?` reference packs columns by height and is complete at 80x24, and it
> opens from every screen without a focused text input. Four keys moved to what
> lazygit and k9s use, and quit no longer fires while a field has focus.

## Outcome

A user on an 80x24 terminal can see what the current screen does and can reach
every shortcut.

## Why

Measured on the real binary rather than inferred: the row-browser footer needed
126 columns and the table-list footer 114. At 80 columns the browser showed 5 of
13 hint pairs and the table list lost its filter, info and pane hints, with no
ellipsis or wrap to mark the cut. The `?` overlay needed 31 rows into 24, so on a
laptop-sized terminal it lost three sections and its close hint, and it only
opened from the split view.

Eight renderers built the bar. One of them, the busiest, hardcoded key labels
instead of reading the binding map, so the same action read `↑/k up` on one
screen and `↑↓ row` on another, and a rebind could never reach it.

## What shipped

- One scope table in `internal/tui/keys` feeds both the footer and the
  reference. Three hints in priority order, then `? all` and `q quit`; the
  status text on the left is truncated with `…` instead of pushing hints off
  screen.
- The reference packs whole groups into columns chosen by height: 18 rows at
  every size, complete at 80x24 and 60x20.
- `?` opens from every screen without a focused text input, including table
  info, the query log, the cell viewer and the error screen.
- Modals stop advertising the keys they intercept.
- Keys moved to match lazygit and k9s: `q` quit, `f` filter, `x` export,
  `.`/`,` page instead of brackets. `<`/`>` stay as drill.
- Quit sits behind the text-input check, because otherwise typing `q` in a
  query or a saved-view name would exit mid-edit.
- `querylog`'s inline bindings moved into the map, and `1`/`2`/`3` match their
  bindings instead of literals.

## Verification

- `scripts/verify-tui.sh` PASS on the real binary; frames show
  `↵ select / filter tables i table info ? all q quit` and the three-column
  reference.
- `make test` 1034 green, `make test-ac` 247 green, `make lint` 0 issues.
- Guards: reference covers every binding once; the footer never exceeds
  40/60/80/120/200 columns; `? all` and `q quit` always present; modals hide
  shadowed keys; `?` reachable from table info and the query log; reference
  complete at 80x24.
