# Server info from the database itself

- **Shipped:** 2026-12-30
- **PR:** [#152](https://github.com/polesen/datacow/pull/152)

> **TL;DR** — Datacow now asks the database server about itself. A one-line
> summary (version, database, timezone, encoding, extension names) appears in
> MCP tool descriptions and in `datasources describe --connect`, and pressing
> `I` in the TUI opens a scrollable Server Info screen with the full
> headline fields, extensions, and settings.

## Outcome

An MCP client learns which database it is talking to before its first tool
call, even from a bare connection string. A person in the TUI can check the
server version and timezone without leaving the app or writing SQL.

## Why

Before this, datacow knew only the static dialect compiled into each driver
and the facts parsed offline from the DSN (`db.Inspect`). It never queried
the server for its version, `pg_settings`/`SHOW GLOBAL VARIABLES` values,
timezone, or installed extensions, so a zero-config MCP server described
itself to the model as nothing at all.

## In scope

- `db.ServerInfoProvider`, an optional interface beside `StatsProvider`,
  returning `db.ServerInfo` from static read-only catalog queries per
  driver: Postgres `pg_settings`/`pg_extension`/`pg_database`, MySQL
  `@@` variables plus `SHOW GLOBAL VARIABLES` and the `ENGINES`/`PLUGINS`
  catalogs, SQLite `sqlite_version()`, read-form pragmas, table-valued
  pragma lists, and `pragma_module_list` (minus `pragma_*` pseudo-modules).
- Per-section degradation: a failed settings or extensions section returns
  empty and the headline facts still succeed; only the headline query is
  fatal. `ErrServerInfoUnsupported` is the sentinel for clients that
  cannot report.
- The `LoggingClient`, `RateLimitedClient`, and `SchemaOnlyClient`
  wrappers forward the provider; the shared conformance suite requires it
  from every driver on a read-only client.
- `ServerInfo.Summary()`: one line with version/variant, database (base
  name only for file paths), timezone, encoding, and at most eight
  extension names. It never includes the current user or any setting
  values, so paths and credential-like values cannot leak through it.
- MCP: fetched once at startup under a 5s timeout, best-effort with a
  stderr warning; only the summary string enters tool descriptions.
- CLI: `datasources describe --connect` prints the summary as its
  `server` field.
- TUI: `I` opens the Server Info overlay from split view — headline rows,
  extensions, then settings — scrolling with Up/Down and page keys, sized
  correctly on terminal resize.

## Out of scope / What NOT to change

- An MCP tool returning full server info or settings. Recorded as a
  future possibility in `plan/later/server-info-settings-tool.md`, with
  the decisions that must precede it: which values to hide (filesystem
  paths, hosts, credential-like values), allowlist versus blocklist, and
  reconfirming the core shape and any identity/settings fetch split.
- A raw-SQL path for reading settings, in MCP or anywhere else. SQL for
  server info stays static literals in `internal/core/db`.
- Changing the short summary in tool descriptions when a settings tool
  eventually ships; it supplements, not replaces.

## Acceptance criteria

- Each driver returns a non-empty version and database through the
  conformance suite on a read-only connection; SQLite also matches
  `sqlite_version()` exactly and reports UTF-8 encoding.
- MCP tool descriptions carry the summary and nothing else from
  `ServerInfo`: no current user, no setting names or values, no file
  paths (`TestMCPToolsStateServerInfoSummary`,
  `TestMCPToolsSummaryOnlyIdentity`). Startup proceeds when the fetch
  fails or is unsupported.
- `datasources describe --connect` shows the `server` row and offline
  describe does not (`TestAC_CLI11_Datasources`, CLI golden).
- `I` opens the Server Info screen from split view, scrolling reaches the
  last setting, and the rendered height never exceeds the terminal
  (`TestApp_ServerInfo_OpensWithShiftI`, `TestServerInfoModel_*`,
  `TestE2E_ServerInfo` against the real binary).

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
