# Give an AI agent a datacow skill it can install and load

- **Shipped:** 2026-12-20
- **PR:** [#128](https://github.com/polesen/datacow/pull/128)

> **TL;DR** — The binary embeds one skill that teaches an agent the datacow
> workflow. `datacow skill install` copies the version that matches the
> binary into agent harness directories, `datacow skill check` reports
> drift, and the MCP server serves the same bytes through the MCP skills
> extension.

## Outcome

An agent with datacow installed can load one skill and then use the CLI and
the MCP tools correctly. A user installs or updates that skill with one
command.

## Why

Datacow already spoke to agents through JSON lines output, stable exit
codes, and the MCP tools. An agent still had to discover that surface by
reading `--help` output command by command, and a user had no one step to
hand a harness the workflow.

## What shipped

- `internal/core/agent` as the one source for the embedded skill text,
  rendering with the binary version and a content hash, harness target
  resolution, and stamp parsing.
- `datacow skill show`, `datacow skill install`, and `datacow skill check`.
  Install defaults to project scope and the `agents` and `claude` harnesses.
  Every target is checked before any write, so one refusal leaves the rest
  untouched. `--dry-run` prints the plan and writes nothing. Modified or
  foreign copies refuse without `--force`.
- `datacow commands list -o json`, generated from the Cobra tree. It names
  every command path, its one-line summary, and its deduped flags.
- The MCP skills extension in `datacow mcp`. The server declares
  `io.modelcontextprotocol/skills` with `directoryRead: true` and serves
  `skill://datacow/SKILL.md` with a manifest digest computed from the
  rendered bytes at startup.
- Root help names the headless commands, `datacow mcp`, and
  `datacow skill show`.

No global install flag, no prompt on unrelated commands, no env-based agent
detection, no repo copy of the skill under `skills/`, and no new MCP tools.

## Verification

- `TestSkillShow`, `TestSkillInstallDefaultsAndCheck`, and
  `TestCommandsListJSON` cover the CLI surface against the rendered skill.
- `internal/mcp/skills_test.go` covers `skills/list`, `skills/get`, the
  directory resource, and the unknown URI error.
- `scripts/verify-cli.sh` covers the skill commands on the real binary.
