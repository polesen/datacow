# MCP server

Direction document for datacow as a Model Context Protocol server. Phase 1 ships
in this repo now. Phase 2 stays a plan until `datacow serve` exists.

## What MCP is

MCP is a JSON-RPC standard that connects an LLM application to external data
and functions. A host (OpenCode, Claude Desktop, an IDE) runs one client per
server. The server exposes capabilities. The model never speaks the protocol
directly. The host mediates every call and can ask the user for approval.

A session starts with an `initialize` request. Client and server negotiate a
protocol version and declare capabilities. Normal calls follow. The session
ends at shutdown.

Servers expose three kinds of capability:

- Tools are functions the model calls during a conversation. Each tool has a
  name, a description, and a JSON Schema for its inputs.
- Resources are readable data addressed by URI. The application or the user
  attaches a resource as context.
- Prompts are parameterized message templates. The user invokes a prompt from
  a menu.

Two transports are standard. In stdio transport the host launches the server
as a subprocess and exchanges newline-delimited JSON-RPC on stdin and stdout.
In Streamable HTTP transport the server runs as an independent process behind
one `/mcp` endpoint. The HTTP transport is the one that carries authentication.

## Where datacow fits

Datacow has one core library and several adapters over it. The MCP server is
the fourth adapter. It sits next to the TUI and the CLI commands. It holds no
business logic and no SQL.

```
TUI ──────┐
CLI ──────┼──► core: db.Client, schema, dataset.Executor ──► drivers
MCP ──────┘
```

This placement matters for one reason. The TUI and the CLI reach the database
through `dataset.Executor`, which whitelists every column and sort name
against the schema and binds every filter value as a parameter. The MCP
adapter calls the same executor. An MCP caller gets the same injection
protection as a human at the CLI, with no extra code.

## Phase 1: stdio server

Phase 1 is one new command:

```
datacow mcp [--datasource NAME] [--connection-string DSN] [--config PATH] [--audit-log PATH]
```

The command uses the persistent flags the other headless commands use. It
resolves its connection target the same way `datacow query` does. The host
launches the process. The process serves until the host closes stdin.

A typical client configuration looks like this:

```json
{
  "mcp": {
    "datacow": {
      "type": "local",
      "command": ["datacow", "mcp", "--connection-string", "postgres://datacow@127.0.0.1:5432/datacow_sample"]
    }
  }
}
```

Phase 1 exposes four tools:

| Tool | Input | Returns |
|---|---|---|
| `list_datasets` | none | Every addressable dataset with its kind, backing table, and description when one is known |
| `describe_dataset` | `name` | Description when known, columns, primary key, indexes, outbound foreign keys, and tables that reference this one. A saved SQL dataset also returns its `sql` text |
| `query_dataset` | `name`, `page`, `pageSize`, `filters`, `sort`, `columns`, `params` | One page of rows plus pagination totals |
| `table_stats` | `name` | Row estimate, byte sizes, and other catalog statistics for a table-backed dataset |

The tool set mirrors what a person does in the TUI. List what exists. Describe
one dataset. Read a page, then the next. `describe_dataset` resolves names the
same way `datacow datasets describe` and `datacow query` do, so configured SQL
datasets, tables, views, and perspectives share one name space.

`query_dataset` applies a perspective preset the same way the CLI does. A
filter passed in the call replaces the preset filter on the same column. Other
preset filters stay in force.

`table_stats` takes a table-backed dataset name and returns the same catalog
statistics as `datacow schema stats`. It is available in every mode.

With `--schema-only`, or a datasource with `schema_only: true` in config, the
server drops `query_dataset`. `list_datasets` carries `schemaOnly: true` in
this mode, and describing a saved SQL dataset fails because it needs a probe
query.

Limits and connection rules for phase 1:

- `pageSize` defaults to the executor default of 50 and the server rejects
  values above 200. The model gets an error that names the cap and can retry
  with a smaller page.
- Filter and parameter values arrive as JSON values. Integral numbers bind as
  integers. Integers past the exact float64 range round during decoding and
  the server cannot recover the original value.
- The server never prompts for a password. Stdout carries protocol messages,
  so an interactive prompt has nowhere to go. Credentials come from the DSN,
  the config credential sources, or the environment, as they do for headless
  CLI runs. A miss fails fast and names the sources tried.
- The model never supplies a connection string. The connection is fixed when
  the host launches the process. A later phase may accept a datasource name,
  validated against the configured allowlist. It will never accept a raw DSN
  as a tool argument, because row data can contain instruction-shaped text.
- Every tool carries read-only and idempotent annotations and a closed-world
  annotation. Annotations are hints for the host approval prompt. The
  enforcement is the read-only session that `db.Connect` opens.

With `--audit-log PATH`, the server appends one JSON object per line to PATH,
creating it with mode 0600 if needed. Each line is one event, either a
`session_start` with the client name, client version, and protocol version,
or a `tool_call` with the tool name, the dataset name where the tool takes
one, the outcome, the duration, and a row or dataset count on success.
Records are metadata only. Error text from a failed call is recorded, because
it names the problem, such as an unknown column. Argument values, filter
values, and row data are never recorded. When the flag is absent, no audit
file is written, and if PATH cannot be opened the server warns on stderr,
disables the audit log, and keeps serving.

### Installing into an agent tool

```
datacow mcp install --harness claude [--harness opencode] [--scope user|project]
                    [--name ENTRY] [--datasource NAME] [--dry-run] [--audit-log PATH]
```

`mcp install` registers this server with an agent tool by running that
tool's own `mcp add` command, once per `--harness` value (`opencode`,
`claude`, `codex`, or `pi`). The persistent `--config`, `--datasource`,
and `--connection-string` flags select which datasource the installed
entry serves. With `--dry-run` it prints the would-be command or file
snippet instead, and writes nothing.

| Tool | User scope (default) | Project scope |
|---|---|---|
| `claude` | `claude mcp add --scope user` | `claude mcp add --scope project`, writes `.mcp.json` |
| `opencode` | `opencode mcp add --global` | `opencode mcp add`, writes project `opencode.json` |
| `codex` | `codex mcp add`, writes `~/.codex/config.toml` | No project command exists, so datacow appends a snippet to `.codex/config.toml` |
| `pi` | `pi mcp add`, writes `~/.pi/agent/mcp.json` | `pi mcp add -l`, writes `.pi/mcp.json` |

The Codex project file loads only for trusted projects, so trust the
repo in Codex before relying on it. A project entry in Claude Code also
needs a one-time approval prompt before its first use. Pi's default
codemode exposure means its tools are callable from codemode scripts
rather than declared directly.

Install one entry per datasource. The entry name defaults to
`datacow-<datasource>` with the datasource name sanitized, and `--name`
overrides it. Point each entry at a configured datasource with
`--datasource`; that is preferred over a connection string. Project
scope refuses `--connection-string`, because a project entry lives in a
repo file and a secret must never be written there. At user scope a
connection string is accepted. The entry records the absolute config
path its datasource resolved from (omitted only for a project scope
`datacow.yaml`, which the server finds from the repo root), so the
server finds its config from any working directory.

### Tell the model what this datasource holds

Set `description:` on the datasource in config. It tells the model what
the database holds before the model calls any tool. It also helps the
model tell one datasource from another when you install one MCP entry
per datasource.

```yaml
datasources:
  - name: sample
    description: Sample shop orders and customers
    connection_string: postgres://datacow@127.0.0.1:5432/sample
```

The MCP server states the description in two places:

- Every tool description starts with a sentence such as
  `Serves the "sample" datasource.` Your text follows that sentence. The
  server adds a trailing period when your text does not end with one.
- `list_datasets` returns your text in its `description` field, alongside
  the `datasource` name and the datasets.

The server also appends a one-line summary of the database server itself
when it can fetch one at startup, covering the server version, database,
timezone, encoding, and extension names. For a named datasource it reads
`Serves the "sample" datasource (PostgreSQL 16.4, database app, timezone
UTC, encoding UTF8; extensions: pgcrypto).` Full server settings are
never included in a tool description, and neither is the current user.

Write one or two sentences. Name the subject area and the main things the
database holds. Add a time period when the data covers one, such as
`description: Shop orders and customers from 2020 onward`.

`description:` is optional. Omit it and the tool descriptions state only
the datasource name.

The description applies only to a named datasource from config. Point the
entry at the config with `--datasource`, or run the server with the sole
configured datasource. A bare `--connection-string` has no name and no
description. No flag and no environment variable sets one.

Do not put credentials or secrets in `description:`. The server sends the
text to the MCP client in `tools/list`, so the host and the model can read
it.

### Tell the model what each dataset holds

Set `description:` on a dataset in config, one or two sentences on what the
dataset contains and when to use it. The server returns it per dataset in
`list_datasets` and `describe_dataset`, so the model can choose between
datasets that look alike by name and columns alone.

```yaml
datasets:
  - name: shipped_last_week
    datasource: production
    description: Orders shipped in the last week, by region.
    sql: SELECT * FROM orders WHERE shipped_at > now() - interval '7 days'
```

A SQL dataset may carry the same text as a comment at the top of its SQL
instead. This is the only place a discovered `queries_dir:` dataset can hold
one, because it has no YAML entry:

```sql
-- description: Orders shipped in the last week, by region.
SELECT * FROM orders WHERE shipped_at > now() - interval '7 days'
```

Several `-- description:` lines join with one space. The comment stays in
the SQL that runs. A `:variable` named only inside it is not a query
variable.

When more than one source offers text, the first one wins:

1. `description:` in YAML.
2. The `-- description:` preamble.
3. The catalog comment on the backing table (`COMMENT ON` in Postgres, the
   table comment in MySQL). SQLite tables carry none.

A perspective carries its parent dataset's description. In schema-only mode
`list_datasets` still carries descriptions, while describing a saved SQL
dataset still fails because it needs a probe query.

`describe_dataset` on a saved SQL dataset also returns the dataset's `sql`
text verbatim. The model can read its `:variables` and filters from the
text instead of guessing. No tool accepts SQL as input, and nothing the
server returns is ever executed. The text goes to the MCP client, so keep
secrets and credentials out of saved SQL and descriptions, as with the
datasource description above.

## Skills extension (Beta)

The server also declares the MCP skills extension
(`io.modelcontextprotocol/skills`) with `directoryRead: true`, and declares
the `resources` capability the extension depends on. It serves one embedded
skill, `datacow`, at `skill://datacow/SKILL.md`, plus the `skill://datacow`
directory resource. The skill bundle also carries `config.schema.json`, the
JSON Schema for `datacow.yaml`, served at
`skill://datacow/config.schema.json` and listed as a directory child beside
`SKILL.md`. The skill is datacow-authored and version-stamped: the
manifest entry carries the rendered frontmatter verbatim and one resource per
bundle file whose SHA-256 digest and size are computed from the rendered
bytes at startup, so the manifest cannot disagree with the served content. Row data
keeps the security rules below unchanged.

The extension methods are `skills/list` (one skill, never paginated),
`skills/get` (the same entry by URI), and `resources/directory/read` (the
children of `skill://datacow`). An unrecognised skill or directory URI
returns `-32602` naming the URI. Every result sets `resultType: complete`,
`ttlMs`, and `cacheScope` explicitly. Because go-sdk v1.9.1 has no native
skills package, the methods are registered as custom methods in
`internal/mcp/skills.go`; when the native `extensions/skills` package
releases, registration swaps to it in that one file. With `--audit-log` set,
a successful `skills/get` records a `skill_read` event naming the skill.
The same bytes install to disk with `datacow skill install` and print with
`datacow skill show`. Pair the two installs: `mcp install` registers the
server in a harness, and `skill install` puts the workflow instructions
next to it for harnesses that read skills from disk instead.

## Security rules that carry into every phase

1. No raw SQL tool. A `run_sql` tool would bypass the executor whitelist and
   the parameter binding. It would also change the product boundary. Datacow
   users navigate and filter. They do not write SQL. Configured SQL datasets
   stay available because an owner authored them in config. `describe_dataset`
   returns that authored text so the model can read it. Returning text is not
   executing it, and no tool input accepts SQL.
2. Tool input schemas are guidance for the model, not validation. The server
   validates at its boundary, then core validates again. Column names must
   exist in the dataset schema. Filter values travel as parameters.
3. Returned row values are untrusted text. A cell can contain text shaped like
   an instruction. The server returns values as structured data and caps page
   size. The host owns how the model treats that text.
4. Stdout belongs to the protocol in stdio mode. The `mcp` command writes
   nothing to stdout except MCP messages. Diagnostics go to stderr or to the
   existing log files.

## Phase 2 direction

Phase 2 attaches the same server to `datacow serve`, which is currently a
stub. The HTTP transport adds three things stdio does not need:

- Authentication and per-datasource authorization, so a shared server can
  scope named datasources to named callers.
- A resource for each dataset schema, addressed as
  `datacow://{datasource}/dataset/{name}/schema`, so a user can attach a
  schema to a conversation by URI.
- Server-sent events for long calls, if a future tool needs them.

Two additions need core work before any adapter work:

- A related-rows lookup in core. The TUI can already drill along a foreign
  key. A `get_related` tool needs that path as a core function that takes a
  key value and returns the related page. Until core owns it, the adapter
  stays at four tools.
- A decision on arbitrary read-only SQL. If datacow ever offers it, it ships
  behind an explicit launch flag, with a SELECT-only check, a statement
  timeout, and the same row cap as `query_dataset`. The read-only session
  stops writes. It does not stop expensive scans or reads of columns a
  configured dataset would have hidden.

Until those land, the HTTP server and the web app in `plan/later/` stay the
route for shared access. MCP phase 2 builds on that work rather than around it.
