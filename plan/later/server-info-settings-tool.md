# MCP server info settings tool (future)

Notes, not a commitment. Move to `plan/stories/` when scoped, with observable
acceptance criteria and a size that fits one session.

## What shipped first

Datacow now learns what the database server reports about itself in core
(`db.ServerInfoProvider` and `db.ServerInfo` in `internal/core/db`, implemented
by the Postgres, MySQL/MariaDB, and SQLite drivers), covering version,
variant, database, current user, encoding, collation, time zones, extensions,
and the full settings list with a scope per setting.

Only a short curated line leaves core today:

- MCP tool descriptions carry `ServerInfo.Summary()` (version, database,
  timezone, encoding, capped extension names; never the current user or any
  setting values).
- `datacow datasources describe --connect` prints the same summary as its
  `server` field.
- The TUI Server Info screen (`I`) shows the full headline fields,
  extensions, and settings locally, on request.

There is no MCP tool that returns server info or settings today.

## Possible future tool

An MCP `server_info` tool could return the normalized `ServerInfo` so a
model can answer version, encoding, timezone, and extension questions
without a raw SQL path. That is the only shape worth considering here. A
tool that runs caller-supplied SQL to read settings stays out of scope,
consistent with the no raw SQL tool rule in `docs/MCP.md`.

## Decisions deferred to that story

Decision 4, what to hide. Exposing full settings to an MCP client needs an
explicit answer before any tool ships:

- Which names or values must never leave the server: filesystem paths such
  as Postgres `data_directory` or MySQL `datadir`, hostnames, `user@host`
  forms from `CURRENT_USER()`, and credential-like values.
- Allowlist of safe names versus blocklist of dangerous ones, and who
  maintains the list per driver.
- Token cost: Postgres reports a few hundred settings. Returning all of
  them on every call is expensive context for a rare question.
- Audit: whether calls are recorded in the audit log, and what the record
  contains (tool name and outcome only, as today).

Decision 5, core shape confirmation. Reconfirm the shipped
`ServerInfo`/`ServerSetting` shape and the `Scope` semantics per driver
(global, server, compile, database) before exposing them over
MCP. In particular, check whether MySQL engines and active plugins belong
in the same `Extensions` list as Postgres extensions, and whether SQLite
compile options should be exposed at all.

- Whether to split a cheap identity fetch (headline fields only, for the
  summary) from the full settings fetch remains open for that story.
  Current shape: one `ServerInfo` method, with per-section degradation so
  a settings or extensions failure returns an empty section.

## Out of scope / What NOT to change

- No raw SQL tool, and no settings tool that accepts a caller-supplied
  query, setting name pattern with SQL semantics, or connection string.
- The one-line summary in tool descriptions stays as it is. A settings
  tool supplements it; it does not replace it.
- Settings values that are paths, hosts, or credential-like must not reach
  MCP output by default, whatever the final allowlist or blocklist says
  about the rest.

## Acceptance sketch for the future story

- A model can ask for server info through the tool and gets version,
  database, timezone, encoding, and extensions for the served datasource.
- No setting whose value is a path, hostname, or credential-like string
  appears in tool output, proven by a test against a fixture that carries
  such values.
- Startup still never fails when server info cannot be fetched, and tool
  descriptions keep the short summary only.
