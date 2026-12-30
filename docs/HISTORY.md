# History

Append-only. One line per shipped story, newest at the bottom, added by the PR
that ships it. Detailed story notes live in `docs/history/`.

Format: `- [<slug>](history/<slug>.md) — <one-sentence outcome>`

- [000001-project-scaffold](history/000001-project-scaffold.md) — M1 — Project Scaffold
- [000002-db-core](history/000002-db-core.md) — M2 — Database Core Layer
- [000003-dataset-layer](history/000003-dataset-layer.md) — M3 — Dataset Layer
- [000004-tui-shell](history/000004-tui-shell.md) — M4 — TUI Shell
- [000005-tui-split-layout](history/000005-tui-split-layout.md) — Plan: Lazygit-Style Split Layout
- [000006-tui-table-browser](history/000006-tui-table-browser.md) — M5 — TUI Table Browser (MVP)
- [000007-filter-sort-export](history/000007-filter-sort-export.md) — M6 — Filter, Sort, Export
- [000008-fk-drilldown](history/000008-fk-drilldown.md) — M7 — Foreign Key Drill-Down Navigation
- [000009-tui-query-log](history/000009-tui-query-log.md) — TUI: Running Tasks + Query Log
- [000010-yaml-config-datasets](history/000010-yaml-config-datasets.md) — M10 — YAML Config + Custom Datasets in TUI
- [000011-multi-datasource](history/000011-multi-datasource.md) — M11 — Multi-Datasource TUI
- [000012-schema-explorer](history/000012-schema-explorer.md) — TUI: Schema Explorer Tree
- [000013-cell-viewer](history/000013-cell-viewer.md) — TUI: Cell Viewer + Save to File
- [000014-maximize-pane](history/000014-maximize-pane.md) — TUI: Maximize Pane
- [000015-fuzzy-goto](history/000015-fuzzy-goto.md) — TUI: Schema Cache + Fuzzy Goto
- [000016-fix-mixed-receivers](history/000016-fix-mixed-receivers.md) — Fix: Mixed Pointer/Value Receivers on TUI Models
- [000017-fix-export-cancellation](history/000017-fix-export-cancellation.md) — Fix: Export Goroutine is Uncancellable
- [000018-fix-context-param-order](history/000018-fix-context-param-order.md) — Fix: context.Context Not First Parameter in cache_test.go
- [000019-help-overlay](history/000019-help-overlay.md) — TUI: Help Overlay
- [000020-query-log-improvements](history/000020-query-log-improvements.md) — TUI: Query Log Improvements
- [000021-query-log-filter-system](history/000021-query-log-filter-system.md) — TUI: Query Log System Filter
- [000022-table-info-overlay](history/000022-table-info-overlay.md) — Table Info Overlay + Remove Expensive COUNT(*)
- [000023-filter-search-redesign](history/000023-filter-search-redesign.md) — TUI: Filter / Search Redesign
- [000024-fix-shift-tab-reverse-focus](history/000024-fix-shift-tab-reverse-focus.md) — Fix: Shift+Tab Does Not Cycle Focus Backward
- [000025-tablelist-filter-search](history/000025-tablelist-filter-search.md) — TUI: Filter the Tables List with `/`
- [000026-page-size-and-no-count](history/000026-page-size-and-no-count.md) — Row Browser: Per-Dataset Page Size, No Default COUNT(\*), First/Last Page
- [000027-reverse-fk-drilldown](history/000027-reverse-fk-drilldown.md) — Reverse FK Drill-Down
- [000028-tablelist-filter-bar-visibility](history/000028-tablelist-filter-bar-visibility.md) — TUI: Filter Bar Visibility — Tables Pane and Row Browser
- [000029-column-picker](history/000029-column-picker.md) — Column Picker — Select and Reorder Visible Columns
- [000030-save-table-perspective](history/000030-save-table-perspective.md) — Save Table View as Perspective
- [000031-multi-column-sort](history/000031-multi-column-sort.md) — Multi-Column Sort
- [000032-sql-dataset-editor](history/000032-sql-dataset-editor.md) — SQL Dataset Editor with Completions
- [000033-goto-first-last](history/000033-goto-first-last.md) — `g` / `G` Goto First / Last — Tables Pane and Row Browser
- [000034-bubbletea-v2](history/000034-bubbletea-v2.md) — Bubble Tea, Lip Gloss, Bubbles and teatest v2 Migration
- [000035-sqlite-driver](history/000035-sqlite-driver.md) — SQLite Driver
- [000036-readonly-connections](history/000036-readonly-connections.md) — Every datasource connection is read-only at the driver level
- [000037-fix-sqlite-sample-ids](history/000037-fix-sqlite-sample-ids.md) — Fix: SQLite Sample Tables Get NULL ids
- [000038-cli-query](history/000038-cli-query.md) — Headless CLI: datasources, datasets list, and query
- [000039-cli-export](history/000039-cli-export.md) — Headless export: every output format, written atomically
- [000040-cli-schema](history/000040-cli-schema.md) — Headless schema inspection: datasets describe and the schema commands
- [000041-keybinding-display](history/000041-keybinding-display.md) — Key hints that fit every terminal, and a reachable reference
- [000042-credential-leaks](history/000042-credential-leaks.md) — No datasource password reaches the screen, an error, or a readable file
- [000043-credential-sources](history/000043-credential-sources.md) — Connect without a password in the config file
- [000044-keychain-source](history/000044-keychain-source.md) — Read a password from the OS keychain
- [000045-password-prompt](history/000045-password-prompt.md) — Ask for the password when no source has one
- [000046-tls-config](history/000046-tls-config.md) — TLS settings in the datasource config
- [000047-config-diagnostics](history/000047-config-diagnostics.md) — See why a connection uses the credential it does
- [000048-filter-dialog](history/000048-filter-dialog.md) — The `f` filter dialog is a direct row editor with real values and a live match count
- [000049-query-variables](history/000049-query-variables.md) — Saved SQL datasets take named `:name` variables with defaults, bound as parameters in the CLI and the TUI
- [000050-mcp-server](history/000050-mcp-server.md) — `datacow mcp` serves read-only dataset tools over stdio, with an audit log and one-command install
- [000051-agent-skill](history/000051-agent-skill.md) — The binary embeds an agent skill that installs with `datacow skill install` and serves through MCP
- [000052-query-file-datasets](history/000052-query-file-datasets.md) — Datasets can point at `.sql` files with `query_file:`, or be discovered from a `queries_dir:`
- [000053-server-only-datasource](history/000053-server-only-datasource.md) — A datasource URL with no database name connects server-only and lists qualified tables across databases (MySQL) and schemas (Postgres)
- [000054-schema-groups](history/000054-schema-groups.md) — The table list groups qualified tables under expandable database/schema roots, filters across them, and scopes to one database with the `d` picker
- [000055-config-init](history/000055-config-init.md) — `datacow config init` writes a starter `datacow.yaml`, template-only or with a probed first datasource and its first tables as datasets
- [000056-export-from-schema-browser](history/000056-export-from-schema-browser.md) — Pressing `x` in the schema browser exports the selected dataset to CSV or Excel without opening the row browser
- [000057-schema-size-sort](history/000057-schema-size-sort.md) — Pressing `s` in the schema browser sorts tables by on-disk size, largest first, with the size on each row; `s` again returns to name order
- [000058-db-size-sort](history/000058-db-size-sort.md) — With tables across databases/schemas, pressing `s` also sorts the database groups largest-first by summed size, shows the sum on each group root and the scoped banner, and `s` again restores load order
- [000059-server-info](history/000059-server-info.md) — Datacow asks the server about itself: a one-line summary in MCP tool descriptions and `datasources describe --connect`, and a full Server Info screen on `I` in the TUI
- [000060-richer-schema-info](history/000060-richer-schema-info.md) — Describe now reports storage engine, row format, collation, access method, tablespace, and partitioning where the catalog has them, plus index type, visibility, expression, and partial predicate
- [000061-dataset-description](history/000061-dataset-description.md) — Datasets carry a description (YAML `description:`, SQL `-- description:` preamble, then catalog comment) in MCP list and describe, and describe returns the saved SQL for SQL datasets
