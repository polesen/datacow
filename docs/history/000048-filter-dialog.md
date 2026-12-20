# The query filter dialog becomes a direct, legible editor

- **Shipped:** 2026-12-13
- **PR:** [#108](https://github.com/polesen/datacow/pull/108)

> **TL;DR** — Pressing `f` opens one centered dialog where each filter is a
> selectable row the user can edit or remove in place. The dialog lists real
> column values and a live match count, and Backspace never deletes a filter
> row.

## Outcome

A user can build and change an `AND` filter set in one dialog without losing
track of which filter is selected or which filters are applied.

## Why

The old dialog split selection from editing. The selection disappeared while
editing, arrow keys meant different things in different fields, Backspace on
an empty field could delete a filter, and the value field was blind typing.
The dialog also drew a square box inside the table panel, so it read as
another table panel rather than a modal.

## What shipped

- One row per filter plus an add row. Row mode moves between rows. Segment
  mode edits column, operator, and value. `a` adds a row, `d` or `x` removes
  the selected row, `Ctrl+S` applies, and `Esc` cancels.
- A centered rounded dialog composited over the table. The table stays
  visible around it, and the footer changes with the mode.
- Distinct non-null values for the selected column in the value field, and a
  debounced match count for the working filter set. A count that takes 500
  ms or more pauses automatic counting, and `Ctrl+R` recounts on demand
  ([PR #119](https://github.com/polesen/datacow/pull/119)).
- `Executor.DistinctValues` and `Executor.Count` in core. Both validate the
  column against the dataset schema and bind every value as a parameter.
- A quick filter from `=` appends a real row and opens the value segment, so
  the seeded value can be refined or applied at once.

No filter operator, SQL semantics, sort manager, column picker, or
perspective format changed.

## Verification

- `views/filtermodal_test.go`, `views/filtermodal_internal_test.go`, and
  `views/cursor_test.go` cover row and segment modes, suggestion lists, and
  the match count.
- `TestE2E_SmokeFlow` covers the dialog in the real-binary smoke flow run by
  `scripts/verify-tui.sh`.
