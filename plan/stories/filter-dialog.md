# The query filter dialog becomes a direct, legible editor

- **slug:** `filter-dialog` · **branch:** `story/filter-dialog` · **depends on:** none
- **size:** M
- **touches:** core, tui

> **TL;DR** — The `f` filter dialog asks users to run a keyboard obstacle course
> before they can change a filter they already added: the selection disappears,
> arrows do the wrong thing, Backspace silently deletes a filter, and the dialog
> is a hand-drawn box that looks like another table panel. Make every filter a
> row you can select, edit, and remove directly, give the dialog real modal
> chrome, and let the user see real column values and a match count while they
> build the filter.

## Outcome

Pressing `f` opens one centered dialog where each filter is a selectable row,
each row is editable in place, and the user can see sample values for the column
and how many rows the working filter set matches before they apply it.

## Why

The dialog is the only way to build an `AND` filter set, and it currently hides
its own state. Selection and editing are separate models, the arrow keys mean
different things in different fields, the apply key is undocumented, and the
value field is blind typing. The table is a read-only explorer, so a filter that
matches nothing and a filter that is wrong are both easy to reach and hard to
notice. The fix is a direct-manipulation row editor, matching how good data
tools and the existing sort manager behave.

## In scope

- Rewrite the filter modal around one row per filter, plus an "add filter" row.
- Row selection is always defined while the dialog is open. The selected row is
  the one the user is editing.
- Two explicit modes: row mode (move, add, remove, open) and segment mode
  (column, operator, value). Mode changes are visible in the footer.
- Up and Down move rows in row mode and move the operator list, column
  suggestions, or value suggestions in segment mode.
- Operators use a vertical list. Left and Right and Space may still cycle.
- Delete and Backspace never remove a filter. `d` and `x` remove the selected
  row, `a` adds a row, Escape cancels, Ctrl+Enter or Ctrl+J applies.
- Centered rounded dialog with a distinct surface background, a title, a
  consistent inner width, and a footer that changes with the mode.
- Show distinct non-null values for the selected column in the value field, and
  a debounced match count for the working filter set.
- Core gains `Executor.DistinctValues` and `Executor.Count`. Both validate the
  column against the dataset schema and bind every value as a parameter.
- Update `filtermodal_test.go`, `cursor_test.go`, `rowbrowser_test.go`, the
  smoke test, `docs/FEATURES.md`, and the story.

## Out of scope / What NOT to change

- Do not change filter SQL semantics, the operator set, or `QueryOptions`.
- Do not change local search, the sort manager, the column picker, or the
  perspective format.
- Do not add OR filters, nested filters, saved filter sets, or filter history.
- Do not touch the HTTP API, the web app, or the CLI.
- Do not add a new global keybinding in `keys.Map`. These keys belong to the
  dialog and live in its footer.
- Do not add a confirmation prompt for row removal. Removal is staged and
  Escape discards the whole working set, which is the existing contract.
- Keep the read-only connection rule. `DistinctValues` and `Count` run on the
  existing read-only client.

## Acceptance criteria

- Opening `f` with existing filters selects row 1 and highlights it clearly.
- Adding a filter leaves that row selected. Enter on the selected row edits it,
  `d` or `x` removes it, `a` starts a new row.
- In row mode, Up and Down move between rows and the add row.
- With the operator segment focused, Up and Down change the operator and the
  row shows the new operator immediately.
- Backspace with the column field empty does not remove a filter.
- The dialog is centered, uses rounded corners, and every line of the box has
  the same display width. It does not render on top of the table as a second
  square panel.
- The value segment lists distinct values for the column when data is
  available. Typing filters the suggestions. Up and Down choose one, Enter
  accepts it.
- The dialog shows a match count for the working filter set, refreshed after a
  short debounce. When a count takes 500 ms or more, automatic counting pauses
  after that result and Ctrl+R starts an immediate recount in any mode. A count
  failure does not block applying.
- Applying with no valid filters clears the filters. Escape leaves the applied
  filters unchanged.
- `make test`, `make test-race`, `make lint`, `make staticcheck`, and
  `scripts/verify-tui.sh` pass, and the captured frames show the dialog.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.

## Implementation notes

- Segment mode marks the editing row with `RowHighlight`, not `RowSelected`, so the
  operator's `CursorCell` block stays visible against the row. Row mode uses
  `RowSelected` as specified.
- The column and value suggestion lists show a `start–end of total` counter when the
  list is windowed, instead of a separate `… n more` line. The counter says the same
  thing in one line.
- `SetSize` returns the model (value receiver) like `SQLEditorModel.SetSize`, which
  keeps every method on `FilterModalModel` on a value receiver.
- A quick filter appends a real row and opens the value segment, so the seeded value
  can be edited immediately and Ctrl+S applies without an extra key.
- The dialog is composited over the table instead of replacing it. The table stays
  visible around the box, which makes the dialog read as a modal and avoids a frame
  full of blank padding lines.
- The captured frames still show a frame-emulator replay artifact around the dialog:
  the emulator's LF handling moves some erase runs to the wrong column. The dialog
  and the table behind it are legible; the emulator fix is a separate follow-up.
- Match counts that take `filterPreviewSlow` (500 ms) or longer switch the dialog
  into manual mode: later edits stop scheduling automatic counts, the status line
  names Ctrl+R, and Ctrl+R starts an immediate count in row and segment modes. The
  count command's timeout context is created when the count starts so the model can
  cancel an in-flight count when a new preview, edit, or manual recount begins. The
  threshold is a heuristic; fast queries keep the debounced live count.

