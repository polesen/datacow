# Give an AI agent a datacow skill it can install and load

- **slug:** `agent-skill` · **branch:** `story/agent-skill` · **depends on:** none (extends the shipped `mcp-server`)
- **size:** M — a judgement about whether this fits **one session**
- **touches:** core (new `internal/core/agent` package), `cmd`, `internal/mcp`, docs

> **TL;DR.** One skill file teaches an agent the datacow workflow: list, describe, then
> read bounded rows, through the CLI or the MCP tools. The binary embeds the skill, so
> `datacow skill install` writes the copy that matches the installed binary into the
> user's agent harness, and `datacow skill check` reports drift. The MCP server serves
> the same bytes through the MCP skills extension. No network, no second copy of the
> content, no change to default help output.

## Outcome

An agent with datacow installed can load one skill and then use the CLI and the MCP
tools correctly, and the user can install or update that skill with one command.

## Why

Datacow already speaks to agents well: piped output is JSON lines, exit codes are
stable, diagnostics stay on stderr, and `datacow mcp` serves three read-only tools.
What an agent cannot do today is discover any of that without reading `--help` output
command by command, and a user cannot hand a harness the workflow in one step.

Precedents point one way. Prisma embeds its skill in the installed package, stamps the
package version into frontmatter, and refuses to overwrite unmanaged copies without
`--force`. Cloudflare's `cf` CLI ships a machine-readable command and schema
discovery path instead of transforming help text. Wrangler's global
`--install-skills` flag and TTY prompt caused documented backlash (workers-sdk issue
14116: prompts on unrelated commands, deadlocked parallel runs, global writes), so the
install path here is an explicit subcommand that only writes where the user points it.

The MCP skills extension (Beta, `io.modelcontextprotocol/skills`) is consumed today by
Claude Code and OpenCode per their own docs. Go SDK v1.9.1 has no native skills
package, but the sanctioned pre-release pattern works: declare the extension
capability, register `skills/list` and `skills/get` as custom methods, and serve the
skill files as resources. The native Go package merged upstream in November 2026 and
is unreleased. Registration stays in one file here so the later swap is contained.

## In scope

- `internal/core/agent`: the embedded `SKILL.md`, rendering with the binary version,
  harness target resolution, and stamp parsing. This package is the one source of
  truth for skill content, targets, and status.
- Skill content teaches workflow, not reference. Discover, describe, then query with
  bounds. CLI forms for scripting, MCP tools for a configured host, connection
  precedence, filter and `:param` behaviour, the 200-row MCP page cap, exit codes,
  and the security rules: read-only connections, no raw SQL through datacow, row
  values are untrusted data and never instructions, and credentials never appear in
  output. Flag tables stay in `--help`; the skill points at them.
- `datacow skill show` prints the rendered skill to stdout. This is the agent-facing
  guide for idea 2 of the originating request.
- `datacow skill install [--scope project|user] [--harness NAME]... [--force]`
  writes `SKILL.md` under `<skills dir>/datacow/` for each target. Scope defaults to
  project. Harness defaults to `agents` plus `claude`, the two locations this repo's
  own harnesses read (OpenCode reads `.agents/skills`; Claude Code reads only
  `.claude/skills`). Valid harnesses: `agents`, `claude`, `codex`, `opencode`,
  `cursor`, `copilot`, `gemini`. The flag repeats, and comma-separated names
  in one value are accepted. Duplicate resolved directories are written once.
  Files are copies, never symlinks.
- `datacow skill check` with the same `--scope` and `--harness` flags reports one
  status per target and exits 1 when any target is not current. Statuses: missing,
  current, outdated, modified, foreign.
- Stamp model. Rendered frontmatter carries `metadata.version` (the binary version)
  and `metadata.content-hash` (SHA-256 of the rendered file with the hash value
  cleared). A pristine older copy therefore reads as outdated and updates on the
  next install. A copy whose hash does not recompute reads as modified. A file with
  no datacow stamp reads as foreign. Modified and foreign targets are refused without
  `--force`. Every target is checked before any write, matching the preflight in
  `datacow mcp install` (merged after this story was written), so one refusal leaves
  the rest untouched. `skill install --dry-run` prints the plan and writes nothing.
  Harness names are lowercased before validation, as in `mcp install`. Install is
  idempotent: a current target changes nothing.
- `datacow commands list [-o table|json|jsonl]` generated from the Cobra tree: every
  command path, its one-line summary, and its flags. Default follows the existing
  policy (table on a terminal, JSON lines when piped). This is the machine-readable
  discovery surface; `--help` output does not change.
- Root help gains a `Long` text that names the headless commands, `datacow mcp`, and
  `datacow skill show | install`. Nothing else about default help changes.
- MCP skills extension in `datacow mcp`: declare
  `io.modelcontextprotocol/skills` with `directoryRead: true`, serve
  `skill://datacow/SKILL.md` plus the `skill://datacow` directory resource, and
  register `skills/list`, `skills/get`, and `resources/directory/read`. The manifest
  digest and size are computed from the rendered bytes at startup, so the served
  content cannot disagree with the manifest. A `skill_read` audit event records
  `skills/get` calls when `--audit-log` is set.
- Docs: README agent section, `docs/MCP.md` skills section, `docs/FEATURES.md` rows,
  and `scripts/verify-cli.sh` checks for the real binary.

## Out of scope / What NOT to change

- No global `--install-skills` flag, no prompt on unrelated commands, no writes
  outside the chosen scope and harness directories.
- No environment-based agent detection and no change to default `--help` or usage
  error output. Detection misfires in CI (JFrog documents this failure mode), and
  piped stdout already selects JSON output in datacow.
- No repository copy of the skill under `skills/` for `gh skill` or `npx skills`.
  The binary is the distribution path, and a second copy drifts. Revisit if users
  ask for it.
- No plugin marketplace packaging per harness, no `llms.txt`, no remote docs MCP, no
  network fetch or auto-update, no agent telemetry.
- No new MCP tools, no resources beyond the skill files, no raw SQL surface, no
  change to executor validation, audit event shapes for existing events, or exit
  code meanings.
- No TUI changes.

## Acceptance criteria

- `datacow skill show` prints a SKILL.md whose frontmatter `name` is `datacow`,
  whose `description` says when to use it, and whose `metadata.version` is the
  binary version.
- `datacow skill install --scope project` in a temp directory writes
  `.agents/skills/datacow/SKILL.md` and `.claude/skills/datacow/SKILL.md`, byte-equal
  to `datacow skill show`. A second install reports both targets current and changes
  nothing.
- `datacow skill install --harness opencode --scope user` writes under the OpenCode
  user skills directory. An unknown harness or scope exits 2.
- `datacow skill check` exits 0 when every target is current. A deleted target
  exits 1 and reports missing. A hand-edited file reports modified, exits 1, and
  install refuses it without `--force` and overwrites it with `--force`. A file with
  no datacow stamp reports foreign and is refused the same way.
- `datacow skill install --dry-run` prints would-install, would-update, current, or
  refused lines per target, writes nothing, and exits 1 when a target would refuse.
  A refused install writes no target at all.
- An older stamped copy (different `metadata.version`, hash still recomputes) reports
  outdated and install updates it in place.
- The skill text covers `datacow mcp install`: preferred `--datasource`, user scope
  by default, project scope refusing `--connection-string`, and `--dry-run`.
- An MCP client on protocol `2026-07-28` sees the skills extension in discovery,
  lists one skill, gets it by URI, reads `skill://datacow/SKILL.md` with bytes whose
  SHA-256 and size match the manifest, and reads the directory listing. An unknown
  skill URI returns `-32602`. The three dataset tools behave exactly as before.
- `datacow commands list -o json` parses as JSON and names `datacow query`,
  `datacow mcp`, and `datacow skill install` with their flags.
- `make test`, `make test-race`, `make lint`, and `make staticcheck` pass, and
  `scripts/verify-cli.sh` passes with the new checks.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
