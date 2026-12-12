# Features and verification map

This is the user-visible map used by `scripts/verify-tui.sh`, the `verify` skill,
and reviewers. It is not a user manual. The source of truth for keys is
`internal/tui/keys/keys.go`; if this file and the code disagree, fix the older one.

Every entry names the keys, what the user should see, and where the automated
coverage lives. A user-visible change should update the row it touches.

## Startup and connection

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Zero-config connect | `datacow --connection-string=...` | Table list populated, footer shows `filter tables` | `internal/tui/app_test.go` |
| Bad DSN | — | Error screen with a readable message, not a stack trace | `internal/tui/app_test.go` |
| Config datasource | `datacow --config=...` | Datasource picker or auto-connect when exactly one is configured | `cmd/main.go`, `internal/tui/app_test.go` |
| Missing password | `--connection-string`, config source, or picker | Terminal prompt before the TUI, or a masked in-app modal; no TTY and `--no-ask` fail with the sources tried | `cmd/prompt_test.go`, `internal/tui/app_password_test.go` |
| Config diagnostics | `datacow config check [--connect]` | Driver, address, user, credential source, and TLS mode per datasource, no secrets; exit 1 on a missing source or failed connect | `cmd/configcheck_test.go` |
| SQLite file | `datacow --connection-string=sqlite:///path/app.db` | Table list populated from the file; footer shows `filter tables` | `internal/core/db/connect_test.go`, `internal/tui/e2e_test.go` |

SQLite accepts `sqlite:`, `sqlite://`, a native `file:` URI, or a path ending in
`.db`, `.sqlite` or `.sqlite3`. A missing file is an error, not a new database.
In-memory databases are rejected because each pooled connection would open its
own database. The connection is `query_only`, and table info reports that
statistics are not available.

## Table list (pane 1)

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Move | `↑/k`, `↓/j` | Selection moves, table name stays visible | `app_test.go` |
| Jump first/last | `g/home`, `G/end` | Selection jumps, label reflects position | `app_test.go` |
| Open | `Enter` or `→/l` | Row browser shows columns and rows for the table | `app_test.go` |
| Filter tables | `/` | Filter bar appears; typing narrows the list; `Esc` clears/closes | `views/tablelist_acceptance_test.go` |
| Table info | `i` | Table info overlay with columns, indexes, stats | `views` tests |
| Refresh schema | `ctrl+r` | Schema reloads, query log shows the refresh | `app_test.go` |
| Goto | `ctrl+p` | Fuzzy goto overlay; typing filters tables | `app_test.go` |

## Row browser (pane 2)

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Move | `↑/k`, `↓/j`, `←/h`, `→/l` | Cursor moves within the grid | `views/rowbrowser_test.go` |
| Page | `]`, `[` | Next/previous page; page label updates | `app_test.go` |
| First/last row | `g/home`, `G/end` | First/last row selected | `app_test.go` |
| Page size | `N` | Page-size input opens; new size applies | `app_test.go` |
| Sort | `s` | Sort cycles on the focused column; pill shows sort | `views/rowbrowser_test.go` |
| Sort manager | `S` | Multi-column sort overlay; order updates | `views/sortmanager_acceptance_test.go` |
| Query filter | `q` | Filter input opens; applied filter shows as a pill | `views/rowbrowser_test.go` |
| Local search | `/` | Search input opens within the current page | `views/rowbrowser_test.go` |
| Text cursor | typing in any input | The terminal's own cursor sits after the typed text | `views/cursor_test.go`, `TestE2E_SmokeFlow` |
| Quick filter cell | `=` | Filter seeded from the focused cell | `views` tests |
| View cell | `v` | Cell viewer shows the full value; save-to-file works | `views` tests |
| Export | `e` | Export format prompt; CSV/Excel file is written; progress is visible | `export` tests |
| Columns | `C` | Column picker; selected/reordered columns show as a pill | `views/columnpicker_acceptance_test.go` |
| Save perspective | `P` | Name prompt; perspective saved to config | `views/saveperspective_acceptance_test.go` |
| FK drill forward | `>` | Related table opens; back returns | `app_test.go` |
| FK drill reverse | `<` | Reverse relationships open; back returns | `app_test.go` |

## SQL and datasets (pane 3)

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Edit dataset SQL | `E` | SQL editor opens with completions; save updates config | `views/sqleditor_test.go` |
| Toggle query log | `L` | Running and history entries; user vs internal filter | `app_test.go` |
| Query log file | `--query-log`, `query_log:` | JSONL file appends one line per query with the real SQL | `querylog_file_acceptance_test.go` |

## Layout and system

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Focus next/previous | `tab`, `shift+tab` | Focus cycles forward/backward across panes | `app_test.go` |
| Focus pane | `1`, `2`, `3` | Requested pane focused | `app_test.go` |
| Maximize | `z` | Focused pane fills the screen; `z` restores | `app_test.go` |
| Help | `?` | Full-screen `Keybindings` overlay; `?`/`Esc` closes | `views` tests |
| Quit | `Q`, `ctrl+c` | TUI exits cleanly, terminal restored | `TestE2E_SmokeFlow` |

## Headless CLI

`datasources`, `datasets`, `query`, and `export` run without the TUI. Output
goes to stdout, diagnostics to stderr, and exit codes are stable for scripts.
Commands are grouped by resource:

```
datacow datasources list
datacow datasources describe <name> [--connect]
datacow datasets list
datacow query [<dataset>]
datacow export [<dataset>] --to <path>
```

| Flow | Command | Expected output | Tests |
|---|---|---|---|
| List datasources | `datacow datasources list` | Name, driver, address, database, and a redacted error for a bad entry; no connection and no password | `TestAC_CLI11_Datasources`, `scripts/verify-cli.sh` |
| Describe datasource | `datacow datasources describe <name>` | Driver, address, database, user, password source, TLS mode; `--connect` adds `connect: ok` or the failure | `TestAC_CLI11_Datasources` |
| List names | `datacow datasets list` | Every addressable name with kind, plus the parent table when it differs; bare `datasets` prints help | `TestAC_CLI01_QueryOutput`, `TestDatasetsParentPrintsHelp` |
| Query rows | `datacow query [<dataset>]` | Rows on stdout; name from the argument, `--dataset`, or `DATACOW_DATASET` | `TestAC_CLI12_QueryContext`, `internal/core/dataset/stream_test.go` |
| List names | `datacow datasets` | Every addressable name with kind: table, view, dataset, or perspective | `cmd/cli_test.go`, `scripts/verify-cli.sh` |
| Physical catalog | `datacow tables` | Every table and view with kind; no configured datasets or perspectives | `TestAC_CLI07_Tables`, `scripts/verify-cli.sh` |
| Describe | `datacow describe <name>` | Catalog kind, columns with type and nullability, primary key, indexes, outbound foreign keys | `TestAC_CLI08_DescribeTable`, `scripts/verify-cli.sh` |
| Describe a SQL dataset | `datacow describe <dataset>` | The query's columns in order; primary key, index, and FK sections are null and the table view says they do not apply | `TestAC_CLI09_DescribeDataset`, `scripts/verify-cli.sh` |
| Indexes | `datacow indexes <table>` | Name, unique, columns per index | `TestAC_CLI10_SchemaJSONAndErrors`, `scripts/verify-cli.sh` |
| Foreign keys | `datacow fks <table>` | Column, referenced table, referenced column; outbound only | `TestAC_CLI10_SchemaJSONAndErrors`, `scripts/verify-cli.sh` |
| Statistics | `datacow stats <table>` | Row estimate, sizes, description, last analyze/vacuum, created, engine, next auto-increment; null when unknown; SQLite exits 1 | `TestAC_CLI10b_StatsJSONPostgres`, `scripts/verify-cli.sh` |
| Schema formats | `-o table`, `-o json`, `-o jsonl` | Table on a terminal, JSON lines when piped; JSON shapes stable | `TestAC_CLI07_Tables`, `TestAC_CLI09_DescribeDataset` |
| Unknown table | `datacow describe nope` | Exit 3 and a suggestion when a nearby name exists | `TestAC_CLI10_SchemaJSONAndErrors`, `scripts/verify-cli.sh` |
| Query rows | `datacow query <name>` | Rows on stdout, no TUI; a perspective's saved columns/filters/sort apply | `cmd/cli_test.go`, `internal/core/dataset/stream_test.go` |
| Formats | `-o table`, `-o json`, `-o jsonl` | Aligned table, JSON array, or one JSON object per line; column order preserved | `internal/core/render/render_test.go` |
| File formats | `-o csv`, `-o tsv`, `-o xlsx` | Delimited text or a workbook on stdout; a terminal never truncates a file format | `TestQueryCSVAndTSVToStdout`, `TestQueryCSVOnTerminalHasNoCap` |
| Export command | `datacow export <dataset> --to PATH` | Rows go to the file, nothing to stdout; name from the argument, `--dataset`, or `DATACOW_DATASET`; `--to` is required | `TestAC_CLI13_ExportCommand`, `scripts/verify-cli.sh` |
| Export formats | `-o` or the extension | `.csv`, `.tsv`, `.xlsx`, `.json`, `.jsonl`, `.ndjson`, or `-o table`; an explicit `-o` wins | `TestExportOutputFormat`, `TestAC_CLI13_ExportCommand` |
| Query export flag | `query --export PATH` | Same writer and formats as `export`, from the query command | `TestQueryExportFile`, `scripts/verify-cli.sh` |
| Export atomicity | failed, interrupted, or concurrent export | Existing destination keeps its bytes, no temp file remains, overlapping exports never mix rows | `TestExportFile*`, `TestConcurrent*`, `TestAC_CLI05_InterruptedExportRemovesPartialFile` |
| Export progress | `export` or `--export` on a terminal | One final `exported N rows to PATH` line on stderr; silent when piped | `TestReportExport` |
| Export parity | `-o csv` vs the TUI export | Byte-identical CSV for the same dataset and filters | `TestAC_CLI06_CSVParityWithExporter`, `scripts/verify-cli.sh` |
| Interrupted export | Ctrl-C during `--export` | Partial file removed, exit non-zero | `TestAC_CLI05_InterruptedExportRemovesPartialFile`, `scripts/verify-cli.sh` |
| Pipe policy | stdout is not a TTY | JSON lines with no row cap; a terminal gets a table capped at 100, and a file export is never capped | `TestAC_CLI03_TTYPipePolicy`, `TestQueryCSVOnTerminalHasNoCap` |
| Filters and sort | `--filter`, `--sort`, `--columns`, `--limit` | Filters bound as parameters; identifiers whitelisted by the executor | `TestAC_CLI04_InjectionShapedFilter`, `scripts/verify-cli.sh` |
| Unknown object | unknown dataset or datasource | Exit 3, with a suggestion when a nearby name exists | `TestAC_CLI02_UnknownNameExit3`, `TestAC_CLI11_Datasources` |
| Lookup priority | configured dataset vs table | A configured SQL dataset resolves without a `ListTables` call | `internal/core/dataset/lookup_test.go`, `scripts/verify-cli.sh` |

## Smoke flow used by `scripts/verify-tui.sh`

`TestE2E_SmokeFlow` runs the real binary on a pseudo-terminal and asserts on the
rendered screen at each step. Every frame is written to `.tmp/frames/` as plain
text, so the PR's Verification section can quote the screen a user would see.

1. Connect to `datacow_sample`; see the table list and `filter tables`.
2. Open help with `?` and read `Keybindings`; close with `Esc`.
3. Move down with `j` and open a table with `Enter`; see `page 1/`.
4. Press `e`, choose `c` for CSV, and see `Exported N rows → <table>_<timestamp>.csv`; the file holds a header and rows.
5. Open the query log with `L` and see `s: show all`; close with `Esc`.
6. Return to the tables pane, press `/`, type `al`, and see `/al` with the
   terminal cursor directly after it.
7. Quit with `Q`.

The same flow runs against a SQLite file with
`DATACOW_VERIFY_DSN=sqlite://.tmp/datacow_sample.db`; `scripts/verify-tui.sh`
seeds the file with `make seed-sqlite` when it is missing.

For a change that touches another flow, add a step to `TestE2E_SmokeFlow` and
quote the observed frame in the PR.
