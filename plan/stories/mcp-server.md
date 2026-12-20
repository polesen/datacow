# Ask an AI client about a database through datacow's own tools

- **slug:** `mcp-server` · **branch:** `story/mcp-server` · **depends on:** none
- **size:** M — a judgement about whether this fits **one session**
- **touches:** core (two extracted helpers), a new `internal/mcp` adapter, `cmd`, docs

> **TL;DR.** An MCP client such as OpenCode or Claude Desktop can list datacow
> datasets, describe one, and read its rows without the user writing SQL. The
> server reuses the dataset executor, so filters stay parameterized and column
> names stay whitelisted. Stdio is the only transport in this story.

Direction and rationale live in [`docs/MCP.md`](../../docs/MCP.md). This story
scopes phase 1 only.

## Outcome

A user adds `datacow mcp` to an MCP client config and asks the client questions
about a database. The client lists datasets, describes them, and queries them
through datacow tools.

## Why

Datacow's promise is that a person without SQL can explore a database. An LLM
client reaches the same data through the same core, so the promise extends to
people who would rather ask a question than navigate tables. The adapter model
also keeps one implementation of dataset access serving the TUI, the CLI, and
now the MCP server.

## In scope

- `datacow mcp` subcommand over stdio, using the official Go SDK
  (`github.com/modelcontextprotocol/go-sdk`).
- `internal/mcp` adapter package with three tools: `list_datasets`,
  `describe_dataset`, `query_dataset`.
- Connection resolution identical to the headless CLI commands
  (`--connection-string`, then `--datasource`, then `DATACOW_DATASOURCE`, then
  a single configured datasource). No password prompt in MCP mode.
- Dataset variables through the `params` argument. A missing variable with no
  default is an error that names the variable.
- Perspective presets applied to `query_dataset` with the same overlay rules
  as `datacow query`.
- Page size default 50, hard cap 200 enforced by the adapter.
- `internal/architecture` presentation-layer guards extended to
  `internal/mcp`.
- `docs/MCP.md` direction document, FEATURES.md rows, one acceptance test.

## Out of scope / What NOT to change

- No raw SQL tool, and no change to the executor's validation rules.
- No Streamable HTTP transport, no `datacow serve` work. The serve command is
  a stub and stays one in this story.
- No resources or prompts. Tools only.
- No multi-datasource tool argument. One connection per server process.
- No `get_related` tool. The related-rows path is not in core yet.
- No changes to TUI behaviour, keybindings, or screens.
- No arbitrary SQL behind a flag. That decision belongs to phase 2 in
  `docs/MCP.md`.

## Acceptance criteria

- `datacow mcp --connection-string=sqlite:///...` answers `initialize`,
  `tools/list`, and `tools/call` over stdio. Nothing except protocol messages
  reaches stdout.
- `tools/list` shows `list_datasets`, `describe_dataset`, and `query_dataset`,
  each marked read-only.
- `describe_dataset` on a table returns its columns, primary key, indexes,
  outbound foreign keys, and the tables that reference it.
- `query_dataset` with a filter returns only matching rows. A filter on an
  unknown column returns a tool error. An injection-shaped filter value
  returns zero rows instead of all rows.
- `query_dataset` with `pageSize` above 200 returns a tool error that names
  the cap.
- A missing database password fails the command before the first protocol
  message, with the credential sources named. No prompt appears.
- `make test`, `make test-race`, `make lint`, and `make staticcheck` pass.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
