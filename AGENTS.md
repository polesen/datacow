# Datacow — agent contract

Datacow is a zero-config database explorer — "like k9s or lazygit, but for databases."

Connect with a single connection string and immediately navigate tables, drill through
foreign key relationships, filter, sort, and export — no SQL knowledge required.

Two interfaces, one binary:

- **TUI** — terminal app, works standalone, keyboard-driven, scriptable
- **Web app** — served via `datacow serve`, talks to embedded HTTP API

Agents do nearly all the work here; a solo owner reviews. Follow these rules.

If `CONTEXT.local.md` exists in the repo root, read it. It contains context that is
not committed to git.

## Harness and workflow

OpenCode is the main driver. Claude Code is supported when needed. The workflow layer
is **pstack** (poteto's skill stack) in both harnesses; the repo rules in this file and
in stories apply on top of it.

- **OpenCode** — `opencode.jsonc` loads the native plugin, pinned to a full commit.
  Skills are registered as `pstack-<name>`. Start non-trivial work with
  `pstack-poteto-mode` (or `/poteto-mode`). Run `opencode run --auto "<prompt>"` for a
  non-interactive run.
- **Claude Code** — `.claude/settings.json` registers the `pstack-claude` marketplace
  and enables `pstack@pstack-claude` with `autoUpdate: false`. Install once per
  machine with `claude plugin install pstack@pstack-claude --scope project`. Skills
  are namespaced, for example `/pstack:poteto-mode`.
- **Pstack chooses the playbook** — feature, bug-fix, refactoring, shipping, and so
  on. Do not invent a parallel process here.
- **Before opening a PR**, run the project playbook
  [`.agents/playbooks/finish.md`](.agents/playbooks/finish.md). It runs the repo
  quality gates. Pstack's **Opening a PR** playbook decides the PR body and flow.
- **Verify the change.** For user-visible TUI changes, run the `verify` skill
  (`scripts/verify-tui.sh`) and read the captured log. It drives the real binary
  against `datacow_sample`, not just teatest.
- **Match the diff to the reliability checklist.** Run the relevant items in
  [`docs/RELIABILITY.md`](docs/RELIABILITY.md); usually 3–10 apply. Record each
  command and its result. The user-visible map is
  [`docs/FEATURES.md`](docs/FEATURES.md).
- **TDD is a tool, not a gate.** Use pstack's `tdd` skill when it fits: a bug with a
  cheap local test, or behaviour worth locking down. There is no test-first mandate.
  Prefer a test for any behaviour you add or fix. Skip it when the test path is
  expensive, integration-heavy, or not requested, and say why in the PR.
- **Models** — pstack routes each role to a model. Override the defaults per
  machine in `~/.config/opencode/pstack-models.md` for OpenCode, or the pstack
  model sheet for Claude. Keep model choices out of the repo unless they become
  project policy.
- **Pinning** — `opencode.jsonc` pins pstack to a full commit. `make pstack-check`
  reports a newer upstream commit; update the SHA deliberately in a PR after reading
  the upstream diff. Do not track `main`.
- **Hard guards** — `opencode.jsonc` and `.claude/settings.json` deny reading or
  editing secrets, editing `go.sum` directly, force-pushing, and pushing to `main`.
  These are fast feedback, not a security boundary. Tests, CI, and branch protection
  are the enforcement.
- **Encode repeated mistakes.** If the same layer or SQL mistake happens twice, run
  pstack's `correct` skill and turn it into a test in `internal/architecture` or a
  lint. Update this file last.

If you learn something that should persist across sessions and harnesses, update this
file and commit it. Local-only config or secrets belong in `CONTEXT.local.md`
(gitignored, never commit).

## Product Reference

Full product definition is in `PRODUCT.md`. Read it. Key points:

- `datasource` = a database connection (connection string)
- `dataset` = a named view — either a plain table or a saved SQL query
- Zero-config mode: `datacow --connection-string=...` auto-discovers all tables as datasets
- YAML config (`datasources.yaml`, `datasets.yaml`, `users.yaml`) is the optional persistent layer
- Read-only — connections are opened read-only at the driver/session level where supported; no INSERT/UPDATE/DELETE

## Tech Stack

| Concern | Choice | Reason |
|---|---|---|
| Language | Go | Single binary, no runtime, cross-platform |
| TUI | Bubble Tea (charmbracelet/bubbletea) | Industry standard, used by k9s-style tools |
| TUI styling | Lip Gloss (charmbracelet/lipgloss) | Pairs with Bubble Tea |
| CLI/commands | Cobra | Standard Go CLI framework, completions support |
| DB abstraction | Go `database/sql` + drivers | Standard interface, pluggable drivers |
| HTTP server | Go `net/http` (stdlib) or Chi router | Lightweight, no heavy frameworks |
| Web UI | TBD — decide before building | See Web UI section below |

## Architecture

Three layers, one binary — **core library used by both TUI and HTTP server**:

```
TUI app          HTTP server (datacow serve)
    \               /
     \             /
      [Core library]       ← ALL business logic lives here
            |
       DB drivers
```

**The TUI does NOT go through the HTTP API.** It uses the core library directly.
This keeps the TUI fast, standalone, and zero-dependency.

The HTTP server uses the same core library and also serves the embedded web app.

Layer imports and raw SQL in the presentation layers are checked mechanically by
`internal/architecture`; `make test` runs those guardrails.

## Project Structure

Follow the lazygit/k9s pattern — strict 3-layer separation:

```
/cmd
  └─ main.go                  # Minimal entry point, delegates immediately

/internal
  ├─ /core                    # ALL business logic — no TUI dependencies allowed here
  │   ├─ /db                  # DB connection, driver abstraction
  │   │   ├─ client.go        # Interface definition
  │   │   ├─ postgres.go
  │   │   └─ mysql.go
  │   ├─ /schema              # Schema introspection (tables, columns, FKs)
  │   ├─ /dataset             # Dataset resolution, query execution, pagination
  │   ├─ /export              # CSV, Excel export
  │   └─ /config              # YAML config loading (datasources, datasets, users)
  │
  ├─ /tui                     # TUI layer — depends on core, NOT on http
  │   ├─ app.go               # Bubble Tea application root
  │   ├─ /context             # Panel contexts (table list, row browser, etc.)
  │   ├─ /views               # View components
  │   └─ /keys                # Keybinding definitions
  │
  ├─ /api                     # HTTP server — depends on core, NOT on tui
  │   ├─ server.go
  │   └─ /handlers
  │
  └─ /web                     # Embedded web app assets (go:embed)
      └─ dist/                # Built web app output (gitignored, built at compile time)
```

## Web UI

Not decided yet. Requirements:

- Fast iteration cycle: edit → save → see change in browser (hot reload)
- Embedded in Go binary via `go:embed` for production
- During development, served from disk (env var or build tag to switch)

Candidates: Svelte/SvelteKit (lightweight, fast HMR), React + Vite.
**Decide and document here before building the web UI milestone.**

## Database Drivers

Must support (v1): PostgreSQL, MySQL, SQLite
Should support: MSSQL, Oracle

All drivers implement the same `core/db.Client` interface. Every connection is opened
read-only: SQLite sets `query_only(1)`, PostgreSQL sets
`default_transaction_read_only=on`, and MySQL sets `transaction_read_only=ON`. A new
driver applies the equivalent session setting when the vendor supports one. Tests that
need to write create their fixtures through `db.ConnectWritable`; application code must
use `db.Connect`.

Adding a new DB = a driver
file in `/internal/core/db/`, its `PrimaryKeyColumns` catalog query, a fixture in the
shared conformance suite, and the docs that list supported vendors.

## Development Setup

Everything runs on the host. There is no devcontainer.

```bash
make doctor                                    # check tools; prints install hints
docker compose -f docker-compose.dev.yml up -d # test Postgres + MySQL
make seed                                      # sample DBs; includes .tmp/datacow_sample.db

make run ARGS='--connection-string="postgres://datacow:datacow@127.0.0.1:5432/datacow_sample"'
make test                                      # gotestsum
make test-race                                 # gotestsum with -race
make build                                     # produce ./datacow
```

`make doctor` does not install anything. If a tool is missing it prints the install
command and exits non-zero for required tools. Optional tools (LSP, debugger, MCP
runners, Claude Code) are warnings only.

`make test` exports default `TEST_POSTGRES_DSN` and `TEST_MYSQL_DSN` pointing at the
local Docker Compose databases. Override either in the environment. Tests skip the
DB-backed cases when the variables are unset.

## AI Integration (planned, not v1)

Pluggable LLM provider (Anthropic, OpenAI, Ollama). Provider configured via YAML or env var.

Priority features:

1. Natural language filtering → SQL WHERE clauses
2. Natural language → dataset (generates SQL, developer reviews)
3. Data Q&A — ask questions about visible data

LLM abstraction layer lives in `/internal/core/ai/`. Not built yet — defer until core data layer is solid.

## MCP Servers (optional)

MCP servers are configured per machine, not per repo. One is useful when working on
this codebase:

- **context7** — live, version-accurate docs for Bubble Tea, Lip Gloss, pgx, Cobra,
  and other dependencies. Prefer it over training data for third-party APIs.

context7 is committed for OpenCode and is available as a Claude plugin. It needs
`npx`. Remove or disable it if that is not available. Add extra servers with
`opencode mcp add` or `claude mcp add`.

Postgres access is `psql`, not an MCP server. Query the sample database directly:

```bash
PGOPTIONS='-c default_transaction_read_only=on' \
  psql -X -q -A -F'|' -P pager=off \
  "postgres://datacow:datacow@127.0.0.1:5432/datacow_sample" -c 'select ...'
```

`datacow_sample` holds the seeded data. `datacow` is the fixture database that tests
create and drop their own tables in, so it looks empty outside a test run. Drop the
`PGOPTIONS` prefix only when a statement needs to write.

## Go Tooling

`make doctor` checks all of these on the host. Install hints:

| Tool | Install | When to use |
|---|---|---|
| `go` | `brew install go` (1.27+) | Build and test |
| `gotestsum` | `go install gotest.tools/gotestsum@latest` | Always use instead of `go test` |
| `staticcheck` | `go install honnef.co/go/tools/cmd/staticcheck@latest` | After lint: `make staticcheck` |
| `golangci-lint` | `brew install golangci-lint` | `make lint` |
| `gofumpt` | `go install mvdan.cc/gofumpt@v0.12.0` | `make fmt` |
| `gopls` | `go install golang.org/x/tools/gopls@latest` | LSP, go-to-definition |
| `dlv` | `go install github.com/go-delve/delve/cmd/dlv@latest` | Debug instead of print statements |
| `gomodifytags` | `go install github.com/fatih/gomodifytags@latest` | Edit struct tags |
| `psql` / `pg_isready` | `brew install postgresql@16` | Postgres client |
| `mysql` / `mysqladmin` | `brew install mysql-client` | MySQL client |
| `gh` | `brew install gh` then `gh auth login` | Push branches and open PRs |
| `docker` | Docker Desktop or colima | Test databases |
| `python3` | `brew install python` | Generate sample SQL (`make seed`) |
| `opencode` | `curl -fsSL https://opencode.ai/install | bash` | Main driver |
| `claude` | `curl -fsSL https://claude.ai/install.sh | bash` | Optional second driver |
| `npx` | Node.js | Optional context7 MCP |

`go.sum` is generated. Run `go mod tidy`; do not edit it by hand. `make fmt` is the
formatting step and `make fmt-check` is the CI gate that fails on unformatted files;
there is no auto-format hook.

## SQL Security

SQL injection is the most critical security concern in this codebase. Apply these rules everywhere, without exception:

- **Always use parameterized queries or prepared statements** — never interpolate user input, column names, table names, filter values, or AI-generated content directly into SQL strings
- This applies to:
  - Internal datacow queries (schema introspection, dataset execution, pagination)
  - User-supplied filters and sort parameters passed to `QueryOptions`
  - AI-generated SQL queries used as dataset definitions
  - Any dynamic SQL constructed at runtime
- Column names and table names cannot be parameterized in SQL — if they must be dynamic, validate them strictly against a whitelist of known schema names before use
- Prefer `database/sql` parameterized queries (`$1`, `?`) over any form of string building
- When reviewing or generating code that touches SQL, actively look for injection vectors and flag or fix them before finishing. Use the `sql-security-reviewer` agent for an independent pass when the diff touches SQL.
- `internal/architecture` mechanically catches raw SQL in `internal/tui`/`internal/api` and SQL built with `fmt.Sprintf`. Those are the easy cases; the reviewer handles the rest.

## Testing

Follow the testing-by-layer guidance below. TDD is available through pstack's `tdd`
skill when it fits; it is not mandatory.

- **`core/`** — table-driven tests with `gotestsum`, real databases via `TEST_POSTGRES_DSN` / `TEST_MYSQL_DSN`
- **`tui/`** — two levels, both useful:
  - **View unit tests**: call `View()` directly with controlled state and assert on the output string (`strings.Contains`, `lipgloss.Height`). Use this for rendering invariants: required fields always present, layout arithmetic correct, error states rendered, ordering labels shown. These run in 0ms with no infrastructure. A `stubClient` wrapping `db.NewLoggingClient` is the right way to populate a `QueryLog` without a real DB — see `internal/tui/views/testhelpers_test.go` for the pattern.
  - **App integration tests**: use `github.com/charmbracelet/x/exp/teatest` for whole-app state transitions — screen changes, key sequences that cross component boundaries, window resize propagation. Every distinct path to a screen (every key or combination that opens it) needs at least one smoke test asserting the screen renders non-empty content. Assert on the rendered screen via `frames.ScreenMapped`, never on the raw output stream: Bubble Tea v2 writes a diff, so text is split across cursor moves and `strings.Contains` over the bytes is unreliable.
  - **Rendered frames**: `internal/tui/frames.Screen(stream, w, h)` replays an output stream through a terminal emulator (`charm.land/cvt`) and returns the screen as plain text. `Screen` replays verbatim, for a program in raw mode that keeps its column across a bare LF; `ScreenMapped` supplies the CR, for a renderer that assumed newline mapping, which is what teatest's non-tty input produces. `frames.Cursor` returns where the emulator left the terminal cursor, so a test can assert the real cursor position. `TestE2E_SmokeFlow` drives the real binary on a pseudo-terminal and writes every frame to `.tmp/frames/`, so a reviewer or an agent can read exactly what a user sees. Run it with `scripts/verify-tui.sh`.
- **`api/`** — use `net/http/httptest` for handler tests against real core logic
- **`web/`** — API integration tests via HTTP; frontend component tests if complexity warrants it

Tests own their fixtures. Create tables in test setup via
`client.Query(ctx, "CREATE TABLE IF NOT EXISTS ...")` and drop them in `t.Cleanup`.
Never seed via CI workflow steps or rely on tables left by other test packages. See
`internal/core/db/postgres_test.go` for the pattern.

Acceptance tests are named `TestAC_*` and map to a story's acceptance criteria. They
are a useful trace, not a counting game: add or update one when the story changes
user-visible behaviour, and keep the existing ones green.

## Branching and Stories

Never commit to `main`. Each story runs on its own `story/<slug>` branch and one PR.
Pstack's playbooks own branch, worktree, commit, and PR mechanics;
`scripts/run-task.sh` only creates the branch when you are on `main`, then hands the
work to the agent.

Work lives in `plan/`:

- **`plan/stories/`** — scoped, ready to hand to an agent; start from `_template.md`
- **`plan/later/`** — parked ideas, not commitments
- **`docs/HISTORY.md`** — append-only record of shipped stories; detail in
  `docs/history/`. A story created and implemented in the same PR lands
  directly in `docs/history/` as that PR's last commit. `plan/stories/` holds
  only stories no PR has shipped yet.

A story is a self-contained brief. Include acceptance criteria and an explicit
**What NOT to change** section. Update the story when the implementation diverges
from it. See `plan/stories/README.md` for the template and scoping rules.

## Definition of Done

Run [`.agents/playbooks/finish.md`](.agents/playbooks/finish.md), then pstack's
**Opening a PR** playbook.

## Releasing

Releases go through [`.agents/playbooks/release.md`](.agents/playbooks/release.md)
and `scripts/release.sh` only. Never hand-tag. Never add a hardcoded version
string — the git tag is the single source, and `scripts/version.sh`/ldflags, the
tarball, the formula, and the README badge all derive from it.

## Conventions

- **No business logic in TUI or API layers.** If you're writing a DB query in a view, move it to core.
- **Interfaces first.** Define `db.Client` interface before implementing postgres/mysql.
- **Table-driven tests** for core logic. No mocks for DB — use test containers or real DBs.
- **No global state.** Pass dependencies explicitly (factory pattern, like gh CLI).
- **Keybindings configurable** — don't hardcode key handlers, route through a keybindings registry.
- **New TUI features get a keybinding and a help entry.** When adding any user-visible action: add a `key.Binding` to `keys.Map`, wire it through `Update()`, and add it to the relevant group in `views/helpoverlay.go`. Do not add actions that are only reachable by reading the source code.
- **New TUI screens and inputs are registered for verification.** A new `screen` constant goes in `allScreens` and `screenCursorCases` (`internal/tui/app_cursor_test.go`) and in `screenVerifications` (`internal/architecture/verification_test.go`); a new `InputCursor` model goes in `inputCursorCases` (`internal/tui/views/cursor_test.go`). `make test` fails with the file and entry to add when one is missing.
- **Active view state belongs in the pill bar, not the status line.** Anything that changes what data is visible — filters, sort order, column projection — must be shown as a pill immediately above the table (see `renderActivePills()` in `rowbrowser.go`). The bottom status bar is too far from the data and too easy to miss. The status line (`StatusLine()`) is for transient messages (page info, export progress, search text) — not for persistent state the user needs to notice.

## Go Idioms

Rules sourced from [Effective Go](https://go.dev/doc/effective_go) and [Code Review Comments](https://go.dev/wiki/CodeReviewComments). These are the rules most likely to be violated without an explicit reminder.

### Optional / absent values

- **No sentinel integers.** Don't use `-1`, `0`, or `""` to mean "not present". Use `*T` for optional struct fields (`nil` = absent, non-nil including zero = present-and-known). Use `(value, ok bool)` for optional function returns.
- The `*time.Time`, `*int64` pattern in this codebase is correct. Apply it consistently.

### Errors

- Error strings must be **lowercase and have no trailing punctuation** — they get wrapped: `fmt.Errorf("connect: %w", err)` not `"Connect failed."`.
- **Error path first, normal path continues** — avoid `else` after a `return`/`continue`/`break`:
  ```go
  if err != nil {
      return err
  }
  // normal code here, not in else
  ```
- No `panic` for normal error handling. Only in truly unrecoverable situations.
- **Discarded errors need a comment.** When discarding an error with `_`, add a brief comment explaining why it is structurally impossible: `// error only if coords ≤ 0, never the case here`. Silent discards look like oversights.

### Naming

- **Initialisms are all-caps:** `URL`, `HTTP`, `ID`, `SQL` — never `Url`, `Http`, `Id`, `Sql`.
- **Receiver names:** 1–2 letter abbreviation, consistent across all methods of a type. Never `self` or `this`.
- **No `Get` prefix on getters:** `Owner()` not `GetOwner()`. Setter is `SetOwner()`.
- **One-method interfaces** take the method name + `-er`: `Reader`, `Writer`, `Closer`, `Stringer`.
- **Avoid package names** like `util`, `common`, `misc`, `types`, `helpers`.

### Interfaces

- Define interfaces in the package that **uses** values, not the package that implements them.
- Don't define interfaces before there is a concrete use for them.
- **Always add a compile-time satisfaction check** in the same file as the implementation:
  ```go
  var _ Client = (*postgresClient)(nil)
  ```
  This catches broken implementations at compile time rather than at first use.

### Receivers

- **Default to pointer receivers.** Use a value receiver only for small, naturally immutable types (e.g. a type wrapping a single `int`).
- **Never mix pointer and value receivers on the same type.** Pick one and apply it to all methods. For Bubble Tea models specifically, use all value receivers — Bubble Tea passes models by value and `Update` returns a new copy.
- Must use pointer receiver if the method mutates state or the struct contains a `sync` type.

### Concurrency

- `context.Context` is always the **first parameter**, never stored in a struct.
- Make goroutine lifetimes explicit — document when and how they exit.
- Prefer synchronous functions; let callers add concurrency if they need it.

### Zero values

- Design types so the zero value is useful and ready to use (like `sync.Mutex`, `bytes.Buffer`).
- Prefer `var s []string` over `s := []string{}` for empty slices — nil slice is idiomatic unless you need non-nil for JSON encoding.

## Current Status

See `plan/ROADMAP.md` and `docs/HISTORY.md`.
