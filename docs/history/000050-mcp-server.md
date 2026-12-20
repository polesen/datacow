# Ask an AI client about a database through datacow's own tools

- **Shipped:** 2026-12-20
- **PR:** [#123](https://github.com/polesen/datacow/pull/123),
  [#125](https://github.com/polesen/datacow/pull/125),
  [#126](https://github.com/polesen/datacow/pull/126)

> **TL;DR** — `datacow mcp` serves three read-only tools over stdio.
> `list_datasets`, `describe_dataset`, and `query_dataset` call the same
> dataset executor as the TUI and the CLI, so column names stay whitelisted
> and filter values stay bound parameters. `datacow mcp install` registers
> the server in an agent tool.

## Outcome

A user adds `datacow mcp` to an MCP client and asks the client questions
about a database. The client lists datasets, describes one, and reads
bounded pages of rows without the user writing SQL.

## Why

Datacow already lets a person without SQL explore a database. An LLM client
reaches the same data through the same core, with the same read-only
connection and the same executor validation. No raw SQL tool exists, because
a raw SQL tool would bypass both.

## What shipped

- `datacow mcp` over stdio, using the official Go SDK. Stdout carries
  protocol messages only. A missing password fails before the first protocol
  message and names the credential sources tried.
- `internal/mcp` with `list_datasets`, `describe_dataset`, and
  `query_dataset`. Page size defaults to 50 and the server rejects values
  above 200. Perspective presets apply as they do in `datacow query`.
- Dataset variables through the `params` argument. A missing variable with
  no default is an error that names the variable.
- `--audit-log PATH`, appended with mode `0600`. Records are metadata only.
  Filter values and row data never appear in the log
  ([PR #125](https://github.com/polesen/datacow/pull/125)).
- `datacow mcp install --harness <tool>`, which runs that tool's own
  `mcp add` command once per harness. Project scope refuses
  `--connection-string`, so no secret lands in a repo file. Every tool
  description states the served datasource and its config `description:`
  ([PR #126](https://github.com/polesen/datacow/pull/126)).
- [docs/MCP.md](../MCP.md) documents the tools, the security rules, and the
  phase 2 direction.

No HTTP transport, no `datacow serve` work, no resources or prompts in this
phase, and no multi-datasource tool argument. One connection serves one
server process.

## Verification

- `TestAC_MCPToolsListAndQuery` in `internal/mcp/server_test.go` covers the
  three tools over stdio, including an injection-shaped filter value.
- `TestAC_MCPNoConnectionFailsBeforeProtocol` covers the start failure with
  an empty stdout.
- Audit log and `mcp install` tests cover metadata-only records, dry runs,
  and the project scope refusal.
