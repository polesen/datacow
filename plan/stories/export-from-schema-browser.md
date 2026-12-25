# Export a dataset from the schema browser with x

- **slug:** `export-from-schema-browser` · **branch:** `story/export-from-schema-browser` · **depends on:** none
- **size:** S
- **touches:** tui | docs

> **TL;DR** — Pressing `x` in the table list now exports the selected table,
> view, saved query, or perspective straight to a CSV or Excel file, with the
> same format menu and progress the row browser already shows. The row
> browser never opens, so exporting a dataset you only want as a file is one
> pane shorter.

## Outcome

A user who has a dataset selected in the schema browser can press `x`, pick
CSV or Excel, and get the exported file without leaving the table list.

## Why

Export is a common reason to open a dataset, and opening the row browser just
to export asks the user to load a page, navigate cells they do not need, and
come back. The export itself already works on any dataset with any query
options, so the schema browser can offer it directly. A perspective opened
from the list exports with its saved filters, sort, and columns, exactly as
it would from the row browser.

## In scope

- Pressing `x` in the table list with a table, view, SQL dataset, or
  perspective selected opens the same export format menu the row browser
  shows (`c` CSV, `x` Excel, `esc` cancel), rendered under the table list.
- Choosing a format writes the file through the existing export path and
  shows the same progress and `Exported N rows → <file>` status in the
  footer; `esc` while exporting cancels.
- A perspective exports with its preset filters, sort, and columns applied.
- A SQL dataset with `:name` variables prompts for them before the menu
  opens, as opening it in the row browser does.
- Schema-only mode refuses, with the schema-only status message and no menu.
- Pressing `x` on a database group root, where no dataset is selected, does
  nothing.

## Out of scope / What NOT to change

- Exporting a whole database group at once.
- A TSV choice in the TUI menu; the menu stays CSV and Excel.
- Changing the row-browser export formats, file naming, or progress wording.
- CLI, MCP, or core export changes. The export keeps going through the core
  exporter with parameterized queries.

## Acceptance criteria

- `x` in the table list with a dataset selected shows the CSV/Excel/cancel
  bar in pane 1 and the row browser stays closed
  (`TestAC_ExportMenuOpensFromTableList`,
  `TestAC_ExportFromSchemaOpensMenuWithoutRowBrowser`).
- Choosing CSV writes a file with a header and rows, against both the
  Postgres sample and the SQLite sample databases
  (`TestE2E_ExportFromSchemaBrowser`).
- `esc` closes the menu, and `esc` while exporting cancels with an
  `Export cancelled` status.
- Choosing a format with no exporter available reports
  `No exporter available` instead of starting.
- A perspective selected in the list exports with its preset filters, sort,
  and columns (`TestAC_ExportFromSchemaPerspectivePreset`).
- A SQL dataset with variables prompts first, and submitting the prompt
  opens the export menu in the tables pane
  (`TestAC_ExportFromSchemaVariablesPrompt`); cancelling the prompt opens
  nothing (`TestAC_ExportFromSchemaVariablesCancel`).
- Schema-only mode shows the schema-only message and no menu
  (`TestAC_ExportFromSchemaOnlyRefused`).
- `x` on a group root requests no export, and `x` typed in the table filter
  still types into the filter.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
