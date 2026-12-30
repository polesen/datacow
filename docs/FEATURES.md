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
| Config diagnostics | `datacow config check [--connect]` | First line names the loaded config (`config: <path>`, or `config: none ...` with `--connection-string` or when no default file qualifies, listing the canonical per-user path and, on macOS, the Library fallback after it); then driver, address, user, credential source, and TLS mode per datasource, no secrets; exit 1 on a missing source or failed connect | `cmd/configcheck_test.go` |
| Config init | `datacow config init [--connection-string=...] [--force] [--dry-run] [--no-probe]` | Writes a `0600` starter `./datacow.yaml` and prints `wrote <path>` plus the config search order (`--config` path, `./datacow.yaml`, canonical per-user path, plus the macOS Library fallback); `--dry-run` prints the template to stdout and the would-write path plus search order to stderr; template-only without a terminal, questions on a terminal, `--connection-string` scripted; probe adds the first three tables as datasets and a failed probe still writes the file; overwrite refused without `--force` | `cmd/configinit_test.go` |
| SQLite file | `datacow --connection-string=sqlite:///path/app.db` | Table list populated from the file; footer shows `filter tables` | `internal/core/db/connect_test.go`, `internal/tui/e2e_test.go` |
| Server-only URL (no database name) | `datacow --connection-string=mysql://user:pass@host/` | MySQL lists `database.table` for every non-system database and queries and joins across them by qualified name. Postgres lands on the `postgres` database and lists every user schema, public tables bare and others qualified. SQLite has no server-only form | `TestMySQLServerOnly`, `TestPostgresServerOnly`, `TestAC_CLI16_ServerOnlyMySQL` |

SQLite accepts `sqlite:`, `sqlite://`, a native `file:` URI, or a path ending in
`.db`, `.sqlite` or `.sqlite3`. A missing file is an error, not a new database.
In-memory databases are rejected because each pooled connection would open its
own database. The connection is `query_only`, and table info reports that
statistics are not available.

A datasource URL with no database name connects to the server only. On MySQL
every table is named `database.table` (system schemas excluded), and table
datasets, CLI commands, and SQL datasets can reference any database the
credential can see, including joins across databases. On Postgres the
connection lands on the `postgres` database; one session still cannot cross
databases, but every user schema in that database is listed, with `public`
tables bare and other schemas qualified as `schema.table`. Qualified table
names take one dot at most, and SQLite rejects them.

## Table list (pane 1)

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Move | `↑/k`, `↓/j` | Selection moves, table name stays visible | `app_test.go` |
| Jump first/last | `g/home`, `G/end` | Selection jumps, label reflects position | `app_test.go` |
| Open | `Enter` or `→/l` | Row browser shows columns and rows for the table | `app_test.go` |
| Open in schema-only mode | `Enter` or `→/l` with `--schema-only` or a `schema_only: true` datasource | Row browser stays closed and the status line says row data is not available. The header shows `schema-only`. Table info with `i` still works | `TestSchemaOnlyOpenRowBrowserRefused`, `TestSchemaOnlyFromDatasourceConfig` |
| Filter tables | `/` | Filter bar appears; typing narrows the list across every database/schema group (matches render unqualified under their group header); `Esc` clears/closes | `views/tablelist_acceptance_test.go`, `TestTableListGroups_FilterAcrossCollapsedGroups` |
| Database groups | `d`, `Enter`, `→/l`, `←/h` | With tables in two or more databases/schemas the list opens with collapsed roots `▶ name  (count)` and no member rows; `Enter`/`→` expands (members show unqualified names under the root), `←/h` collapses the nearest expanded ancestor-or-self and lands on it (from a member row it collapses the group, from a perspective it collapses its table); `d` opens the Database picker (from one qualifier up), typing filters it, `Enter` scopes the list to one database under a `db <name> · <count>` banner (members unqualified) with `d change · esc all` hints, and `Esc` clears the filter first, then the scope | `TestTableListGroups_CollapsedRootsWithCounts`, `TestTableListLeft_PerspectiveCollapsesParentTable`, `TestTableListGroups_LeftFromMemberCollapsesGroup`, `TestTableListGroups_LeftFromPerspectiveStepsThroughTableThenGroup`, `TestApp_DatabasePicker_OpensAndAppliesScope`, `TestE2E_DatabaseGroups` |
| Sort by size | `s` | Banner `sort: size ↓  ·  s name` appears above the list (showing `loading sizes…` while the catalog load runs); tables sort largest first with a size suffix on each row (e.g. `1.0 MB`), equal sizes fall back to name order and entries with no catalog size (views, SQL datasets) sort last by name; with tables in several databases/schemas the database groups themselves sort largest-first by summed size, each group root shows that sum after its count (e.g. `▶ blog  (2)  4.0 MB`), groups with no known size sort last by name with no sum, and a scoped `db <name>` banner in size order carries the same sum; pressing `s` again restores the original name order. A perspective stays directly under its parent table. Sizes load once and are cached across toggles and refreshes | `TestAC_TableListSortBySize`, `TestTableListSortBySize_PerspectiveStaysAfterParent`, `TestTableListSortBySize_LoadErrorReverts`, `TestTableListSortBySize_CancelWhileLoadingCachesSizes`, `TestTableListSortBySize_SurvivesReload`, `TestAC_TableListSortBySize_GroupsSortBySummedSize`, `TestTableListSortBySize_ScopedBannerShowsSummedSize`, `TestE2E_TableListSortBySize`, `TestE2E_DatabaseGroups` |
| Table info | `i` | Table info overlay with columns, indexes, stats, and per-table detail where the driver reports it (access method, row format, collation, tablespace, partitioning) | `views` tests, `TestE2E_TableInfoDetail` |
| Server info | `I`, `/` | Server Info overlay with the server version, database, user, encoding, collation, time zones, extensions, and settings; `↑/↓` scrolls when the settings list is longer than the screen; `/` filters settings, extensions, and headlines to case-insensitive matches (section headings stay when a row in them matches, `Enter` holds the filter with a match count, `Esc` clears the filter first and then closes on a second press); `I` or `Esc` closes | `TestApp_ServerInfo_OpensWithShiftI`, `TestServerInfoModel_View_HeadlineExtensionsAndSettings`, `TestServerInfoModel_ScrollsWithDownAndUp`, `TestServerInfoModel_FilterNarrowsLines`, `TestServerInfoModel_FilterCaseInsensitive`, `TestServerInfoModel_FilterEnterHoldsAndEscClears`, `TestServerInfoModel_FilterNoMatches`, `TestServerInfoModel_FilterArrowsScrollWithoutTyping`, `TestApp_ServerInfoFilterTypingAndEsc`, `TestE2E_ServerInfo` |
| Export | `x`, then `c` CSV or `x` Excel, `esc` cancel | Format bar under the table list (`c CSV  x Excel  esc cancel`); choosing a format writes the file and the footer shows `Exported N rows → <name>_<timestamp>.csv`, with the row browser staying closed. A SQL dataset with `:name` variables prompts for them first; schema-only mode refuses | `TestAC_ExportMenuOpensFromTableList`, `TestAC_ExportFromSchemaOpensMenuWithoutRowBrowser`, `TestAC_ExportFromSchemaVariablesPrompt`, `TestAC_ExportFromSchemaOnlyRefused`, `TestE2E_ExportFromSchemaBrowser` |
| Refresh schema | `ctrl+r` | Schema reloads, query log shows the refresh | `app_test.go` |
| Goto | `ctrl+p` | Fuzzy goto overlay; typing filters tables | `app_test.go` |

## Row browser (pane 2)

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Move | `↑/k`, `↓/j`, `←/h`, `→/l` | Cursor moves within the grid | `views/rowbrowser_test.go` |
| Page | `.`, `,` | Next/previous page; the page indicator in the row browser status line updates | `app_test.go` |
| First/last row | `g/home`, `G/end` | First/last row selected | `app_test.go` |
| Page size | `N` | Page-size input opens; new size applies | `app_test.go` |
| Sort | `s` | Sort cycles on the focused column; pill shows sort | `views/rowbrowser_test.go` |
| Sort manager | `S` | Multi-column sort overlay; order updates | `views/sortmanager_acceptance_test.go` |
| Query filter | `f` | Centered row editor: ↑↓ select, Enter edit, `a` add, `d`/`x` remove, Ctrl+S apply, Esc cancel; value segment lists distinct column values and the dialog shows a debounced match count; slow count queries pause automatic counting and Ctrl+R recounts; applied filters show as pills | `views/filtermodal_test.go`, `views/filtermodal_internal_test.go`, `views/cursor_test.go`, `TestE2E_SmokeFlow` |
| Local search | `/` | Search input opens within the current page | `views/rowbrowser_test.go` |
| Text cursor | typing in any input | The terminal's own cursor sits after the typed text | `views/cursor_test.go`, `TestE2E_SmokeFlow` |
| Quick filter cell | `=` | Dialog opens with the focused cell's column and value seeded, ready to refine or apply | `views/filtermodal_test.go`, `views/rowbrowser_test.go` |
| View cell | `v` | Cell viewer shows the full value; save-to-file works | `views` tests |
| Export | `x` | Export format prompt; CSV/Excel file is written; progress is visible | `export` tests |
| Refresh view | `r` | Same page, rows, filters, sort, columns, and local search stay visible behind a spinner and `querying…`; the loaded result shows `query took <duration>` in that line, and a failed refresh shows the error there over the old rows | `views/rowbrowser_test.go`, `views/refresh_acceptance_test.go`, `TestE2E_SmokeFlow` |
| Columns | `C` | Column picker; `↑/↓` moves, `j`/`k` (or `J`/`K`) reorders, selected/reordered columns show as a pill | `views/columnpicker_acceptance_test.go`, `TestE2E_ColumnPickerReorder` |
| Save perspective | `P` | Name prompt; perspective saved to config | `views/saveperspective_acceptance_test.go` |
| FK drill forward | `>` | Related table opens; back returns | `app_test.go` |
| FK drill reverse | `<` | Reverse relationships open; back returns | `app_test.go` |

## SQL and datasets (pane 3)

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Edit dataset SQL | `E` | SQL editor opens with completions; save updates config | `views/sqleditor_test.go` |
| File-backed datasets | `E` on a `query_file:` or discovered dataset | SQL comes from a `.sql` file (config-relative path, `~` expands); `queries_dir:` adds one dataset per `.sql` file by stem (top level unscoped, per-datasource scoped to its owner), explicit overlapping entry wins; `E` saves back to the file and YAML keeps only the reference | `internal/core/config/config_query_file_test.go`, `internal/core/dataset/semicolon_test.go`, `cmd/cli_datasource_suggestion_test.go` |
| Variable prompt | `Enter` on a `sql:` dataset with `:name` variables | Full-screen prompt with one input per variable before the first query; enter runs, esc returns to the table list; declared defaults are prefilled and editable so they can be overridden; cursor sits on the focused input | `views/variablesprompt_test.go`, `internal/tui/variables_internal_test.go`, `internal/tui/app_cursor_test.go`, `TestE2E_VariablesPrompt` |
| Toggle query log | `L` | Running and history entries; user vs internal filter | `app_test.go` |
| Query log file | `--query-log`, `query_log:` | JSONL file appends one line per query with the real SQL | `querylog_file_acceptance_test.go` |

## Layout and system

| Flow | Keys | Expected screen | Tests |
|---|---|---|---|
| Focus next/previous | `tab`, `shift+tab` | Focus cycles forward/backward across panes | `app_test.go` |
| Focus pane | `1`, `2`, `3` | Requested pane focused | `app_test.go` |
| Maximize | `z` | Focused pane fills the screen; `z` restores | `app_test.go` |
| Help | `?` | Full-screen `Keybindings` overlay from any screen without a text input; `?`/`Esc` closes | `views` tests |
| Quit | `q`, `Q`, `ctrl+c` | TUI exits cleanly, terminal restored; typing in an input keeps the key | `TestE2E_SmokeFlow` |

## Headless CLI

`datasources`, `datasets`, `schema`, `query`, `export`, `skill`, and
`commands` run without the TUI.
Output goes to stdout, diagnostics to stderr, and exit codes are stable for
scripts. Commands are grouped by resource:

```
datacow datasources list
datacow datasources describe <name> [--connect]
datacow datasets list
datacow datasets describe <name>
datacow schema list
datacow schema describe <table>
datacow schema indexes <table>
datacow schema fks <table>
datacow schema stats <table>
datacow query [<dataset>]
datacow export [<dataset>] --to <path>
datacow mcp [--datasource <name>]
<datacow mcp install --harness <tool> [--scope user|project] [--dry-run]
datacow skill show
datacow skill install [--scope project|user] [--harness NAME] [--force]
datacow skill check [--scope project|user] [--harness NAME]
datacow commands list [-o table|json|jsonl]
```

| Flow | Command | Expected output | Tests |
|---|---|---|---|
| List datasources | `datacow datasources list` | Name, driver, address, database, and a redacted error for a bad entry; no connection and no password | `TestAC_CLI11_Datasources`, `scripts/verify-cli.sh` |
| Describe datasource | `datacow datasources describe <name>` | Driver, address, database, user, password source, TLS mode; `--connect` adds `connect: ok` or the failure, plus a one-line `server` summary (version, database, timezone, encoding, extensions) when the server reports one | `TestAC_CLI11_Datasources` |
| List names | `datacow datasets list` | Every addressable name with kind, plus the parent table when it differs; bare `datasets` prints help | `TestAC_CLI01_QueryOutput`, `TestDatasetsParentPrintsHelp` |
| Describe any name | `datacow datasets describe <name>` | Resolves like query. Catalog kind, columns with type and nullability, primary key, indexes, outbound foreign keys, and per-table detail where the driver reports it (storage engine, row format, collation, access method, tablespace, partitioning, and index type/visibility/expression/partial/predicate); a perspective reports `perspective` and its parent; a SQL dataset reports its columns and null catalog sections | `TestAC_CLI08_DatasetsDescribe`, `TestAC_CLI09_DatasetsDescribeSQL`, `TestAC_CLI17_SchemaDescribeRicherIndexDetail`, `scripts/verify-cli.sh` |
| Physical catalog | `datacow schema list` | Every table and view with kind; no configured datasets or perspectives | `TestAC_CLI07_SchemaList`, `scripts/verify-cli.sh` |
| Describe a physical table | `datacow schema describe <table>` | Same payload as `datasets describe`, including engine/partitioning and richer index detail where the driver reports it; a configured dataset or perspective exits 3 with a pointer to `datasets describe`; config shadowing is bypassed | `TestAC_CLI09b_SchemaDescribePhysicalOnly`, `TestAC_CLI17_SchemaDescribeRicherIndexDetail`, `scripts/verify-cli.sh` |
| Indexes | `datacow schema indexes <table>` | Name, unique, columns per index, plus type, visibility, expression, partial, and predicate where the driver reports them | `TestAC_CLI10_SchemaJSONAndErrors`, `scripts/verify-cli.sh` |
| Foreign keys | `datacow schema fks <table>` | Column, referenced table, referenced column; outbound only | `TestAC_CLI10_SchemaJSONAndErrors`, `scripts/verify-cli.sh` |
| Statistics | `datacow schema stats <table>` | Row estimate, sizes, description, last analyze/vacuum, created, engine, next auto-increment; null when unknown; a view or SQLite exits 1 | `TestAC_CLI10b_StatsJSONPostgres`, `scripts/verify-cli.sh` |
| Schema formats | `-o table`, `-o json`, `-o jsonl` | Table on a terminal, JSON lines when piped; JSON shapes stable; `-o JSON` accepted; `-o csv` exits 2 | `TestAC_CLI07_SchemaList`, `TestAC_CLI08_DatasetsDescribe` |
| Unknown object | any describe or schema verb | Exit 3 with a suggestion for an unknown name; an addressable-but-not-physical name exits 3 with a pointer to `datasets describe` | `TestAC_CLI09b_SchemaDescribePhysicalOnly`, `TestAC_CLI10_SchemaJSONAndErrors`, `scripts/verify-cli.sh` |
| Query rows | `datacow query [<dataset>]` | Rows on stdout; name from the argument, `--dataset`, or `DATACOW_DATASET`; a perspective's saved columns/filters/sort apply | `TestAC_CLI12_QueryContext`, `internal/core/dataset/stream_test.go` |
| Query variables | `--param name=value`, `variables:` default | `:name` references bind as parameters; a declared default applies when `--param` is absent; a value with no default and no `--param` prompts on a terminal and exits 2 naming the variable when piped or `--no-ask` | `internal/core/dataset/variables_test.go`, `scripts/verify-cli.sh` |
| Formats | `-o table`, `-o json`, `-o jsonl` | Aligned table, JSON array, or one JSON object per line; column order preserved | `internal/core/render/render_test.go` |
| File formats | `-o csv`, `-o tsv`, `-o xlsx` | Delimited text or a workbook on stdout; a terminal never truncates a file format | `TestQueryCSVAndTSVToStdout`, `TestQueryCSVOnTerminalHasNoCap` |
| Export command | `datacow export <dataset> --to PATH` | Rows go to the file, nothing to stdout; name from the argument, `--dataset`, or `DATACOW_DATASET`; `--to` is required | `TestAC_CLI13_ExportCommand`, `scripts/verify-cli.sh` |
| Export formats | `-o` or the extension | `.csv`, `.tsv`, `.xlsx`, `.json`, `.jsonl`, `.ndjson`, or `-o table`; an explicit `-o` wins | `TestExportOutputFormat`, `TestAC_CLI13_ExportCommand` |
| Query export flag | `query --export PATH` | Same writer and formats as `export`, from the query command | `TestQueryExportFile`, `scripts/verify-cli.sh` |
| Export atomicity | failed, interrupted, or concurrent export | Existing destination keeps its bytes, no temp file remains, overlapping exports never mix rows | `TestExportFile*`, `TestConcurrent*`, `TestAC_CLI05_InterruptedExportRemovesPartialFile` |
| Export progress | `export`, `--export`, or `query` output on a terminal; `--progress=on|off|auto` overrides | Live querying/writing/finishing progress with a row count on stderr, then one final `exported N rows to PATH` line for file exports; silent when piped unless `--progress=on` | `TestReportExport`, `TestProgressReporter*`, `TestParseProgressMode` |
| Export parity | `-o csv` vs the TUI export | Byte-identical CSV for the same dataset and filters | `TestAC_CLI06_CSVParityWithExporter`, `scripts/verify-cli.sh` |
| Interrupted export | Ctrl-C during `--export` | Partial file removed, exit non-zero | `TestAC_CLI05_InterruptedExportRemovesPartialFile`, `scripts/verify-cli.sh` |
| Pipe policy | stdout is not a TTY | JSON lines with no row cap; a terminal gets a table capped at 100, and a file export is never capped | `TestAC_CLI03_TTYPipePolicy`, `TestQueryCSVOnTerminalHasNoCap` |
| Filters and sort | `--filter`, `--sort`, `--columns`, `--limit` | Filters bound as parameters; identifiers whitelisted by the executor | `TestAC_CLI04_InjectionShapedFilter`, `scripts/verify-cli.sh` |
| Lookup priority | configured dataset vs table | A configured SQL dataset resolves without a `ListTables` call | `internal/core/dataset/lookup_test.go`, `scripts/verify-cli.sh` |
| MCP tools | `datacow mcp` over stdio | `list_datasets`, `describe_dataset`, `query_dataset`, `table_stats`; read-only annotations; page size capped at 200; perspective presets apply as in `datacow query`; per-dataset `description` in list and describe (YAML `description:`, then SQL `-- description:` preamble, then catalog comment) and saved SQL text in describe for SQL datasets | `TestAC_MCPToolsListAndQuery`, `TestMCPToolsListReturnsReadOnlyTools`, `TestListDatasetsCarriesDescriptions`, `TestDescribeSQLDatasetReturnsDescriptionAndSQL`, `internal/mcp/server_test.go` |
| Schema-only CLI | `--schema-only` or `schema_only: true` on a datasource | `query` and `export` refuse with exit 2 and export creates no file. `datasets describe`, `schema list`, `schema describe`, and `schema stats` still work. Describing a SQL dataset fails because it needs a probe query | `TestAC_CLI15_SchemaOnly` |
| Schema-only MCP | `datacow mcp --schema-only` or a `schema_only: true` datasource | No `query_dataset` tool. `list_datasets` carries `schemaOnly: true` and the tool descriptions state that row data is not available. `table_stats` reports catalog sizes for a table-backed dataset and rejects SQL datasets and views; it is served in normal mode too | `TestMCPSchemaOnlyTools`, `internal/mcp/server_test.go` |
| MCP start failure | `datacow mcp` with no connection configured | The command fails before any protocol output; stdout stays empty | `TestAC_MCPNoConnectionFailsBeforeProtocol`, `cmd/mcp_test.go` |
| MCP audit log | `datacow mcp --audit-log PATH` | Appends one JSON object per line (0600) for session starts and tool calls; metadata only, so filter values and rows never appear; error text from a failed call is recorded | `TestAuditLogRecordsSessionStart`, `TestAuditLogRecordsToolCalls`, `TestAuditLogErrorsRecordedWithoutValues`, `internal/mcp/server_test.go` |
| MCP datasource identity | `datacow mcp` tool descriptions, `list_datasets` output | Tools state the served datasource and its config `description:`; when the server reports one, the identity sentence also carries a one-line server summary (version, database, timezone, encoding, extensions) with no settings values or current user; `list_datasets` carries `datasource` and `description` fields | `TestMCPToolsStateDatasourceAndDescription`, `TestMCPToolsStateServerInfoSummary`, `TestMCPToolsSummaryOnlyIdentity`, `internal/mcp/server_test.go` |
| MCP install | `datacow mcp install --harness <tool> [--scope user\|project] [--dry-run]` | Runs each tool's own `mcp add` command for one `datacow-<datasource>` entry; `--dry-run` prints the command or snippet and writes nothing; Codex project appends to `.codex/config.toml`; project scope refuses `--connection-string` | `TestBuildInstallStep`, `TestMCPInstallDryRunClaudeProject`, `TestMCPInstallDryRunCodexProjectCreatesNoFile`, `TestMCPInstallCodexProjectWritesFile`, `TestMCPInstallProjectScopeRejectsConnectionString`, `TestMCPInstallRequiresHarness`, `cmd/mcp_install_test.go` |
| Skill show | `datacow skill show` | The rendered SKILL.md on stdout: `name: datacow` frontmatter, the binary version, and a content hash | `TestSkillShow`, `scripts/verify-cli.sh` |
| Skill install | `datacow skill install [--scope project\|user] [--harness NAME] [--force] [--dry-run]` | Copies SKILL.md and config.schema.json into each harness skills directory, SKILL.md byte-equal to `skill show`; every target is checked before any write, so one refusal leaves the rest untouched; current copies untouched, outdated updated, modified or foreign refused without `--force`; `--dry-run` prints the plan and writes nothing; unknown scope or harness exits 2 | `TestSkillInstallDefaultsAndCheck`, `TestSkillInstallUserScope`, `TestSkillInstallDryRun`, `TestSkillCheckModifiedRefusalAndForce`, `TestPlanNeverWrites`, `internal/core/agent/agent_test.go`, `scripts/verify-cli.sh` |
| Skill check | `datacow skill check` | One status line per target (`current`, `missing`, `outdated`, `modified`, `foreign`); exits 0 only when every target is current | `TestSkillInstallDefaultsAndCheck`, `TestSkillCheckModifiedRefusalAndForce`, `internal/core/agent/agent_test.go`, `scripts/verify-cli.sh` |
| Command discovery | `datacow commands list [-o table\|json\|jsonl]` | Every command path with its summary and deduped flags, generated from the Cobra tree; table on a terminal, JSON lines when piped | `TestCommandsListJSON`, `TestCommandsListPipedDefaultIsJSONLines`, `scripts/verify-cli.sh` |
| MCP skills serving | `datacow mcp` skills extension | Declares `io.modelcontextprotocol/skills` with `directoryRead: true`; serves `skill://datacow/SKILL.md`, `skill://datacow/config.schema.json`, and the `skill://datacow` directory (both files listed) through `skills/list`, `skills/get`, `resources/directory/read`, and `resources/read`; unknown URIs return `-32602`; successful `skills/get` records a `skill_read` audit event | `TestSkillsExtensionDeclared`, `TestSkillsListReturnsTheOneSkill`, `TestSkillsGetReturnsEntryAndAudits`, `TestSkillsGetUnknownURIIsInvalidParams`, `TestSkillResourcesRead`, `TestSkillsDirectoryRead`, `internal/mcp/skills_test.go` |

## Smoke flow used by `scripts/verify-tui.sh`

`TestE2E_SmokeFlow` runs the real binary on a pseudo-terminal and asserts on the
rendered screen at each step. Every frame is written to `.tmp/frames/` as plain
text, so the PR's Verification section can quote the screen a user would see.

1. Connect to `datacow_sample`; see the table list and `filter tables`.
2. Open help with `?` and read `Keybindings`; close with `Esc`.
3. Move down with `j` and open a table with `Enter`; see `page 1/` and `query took ...` in the row browser status line above the table.
4. Press `r` to refresh the view; the same page stays visible and `query took ...` appears above the table.
5. Press `x`, choose `c` for CSV, and see `Exported N rows → <table>_<timestamp>.csv`; the file holds a header and rows.
6. Open the query log with `L` and see `s: show all`; close with `Esc`.
7. Return to the tables pane, press `/`, type `al`, and see `/al` with the
   terminal cursor directly after it.
8. Quit with `Q`.

Exporting straight from the schema browser is covered separately by
`TestE2E_ExportFromSchemaBrowser`; the flow above is unchanged.

The same flow runs against a SQLite file with
`DATACOW_VERIFY_DSN=sqlite://.tmp/datacow_sample.db`; `scripts/verify-tui.sh`
seeds the file with `make seed-sqlite` when it is missing.

For a change that touches another flow, add a step to `TestE2E_SmokeFlow` and
quote the observed frame in the PR.
