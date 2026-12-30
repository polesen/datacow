# Datacow

Zero-config database explorer for people and AI agents. Connect with a single connection string and navigate tables, drill through foreign key relationships, filter, sort, and export. No SQL required.

Like [k9s](https://github.com/derailed/k9s) or [lazygit](https://github.com/jesseduffield/lazygit), but for databases.

[![Latest release](https://img.shields.io/github/v/release/polesen/datacow?sort=semver&logo=github)](https://github.com/polesen/datacow/releases/latest)
[![Homebrew](https://img.shields.io/badge/brew-polesen%2Ftap%2Fdatacow-FBB040?logo=homebrew&logoColor=white)](https://github.com/polesen/homebrew-tap)
[![CI](https://img.shields.io/github/actions/workflow/status/polesen/datacow/ci.yml?branch=main&logo=github&label=CI)](https://github.com/polesen/datacow/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/github/license/polesen/datacow)](LICENSE)

> **Experiment in progress.** Every line of code and documentation was produced by AI agents (OpenCode and Claude Code), guided by years of hands-on experience. The tool is real and usable. The experiment is ongoing.

---

## Features

- **Zero-config.** Point datacow at a connection string. It discovers every table and view at once.
- **Keyboard-driven TUI.** Browse, filter, sort, and export without a mouse. Follow foreign keys in both directions.
- **Read-only everywhere.** Connections open read-only at the driver level on PostgreSQL, MySQL, and SQLite. There is no write path.
- **Custom datasets.** Save named SQL queries in YAML config, with `:name` variables bound as parameters.
- **Headless CLI.** List datasources and datasets, describe schema, query rows, and export files without the TUI. A terminal gets a table. A pipe gets JSON lines.
- **MCP server.** `datacow mcp` serves `list_datasets`, `describe_dataset`, and `query_dataset` over stdio. The tools reuse the dataset executor, so filter values stay bound parameters and there is no raw SQL tool.
- **Embedded agent skill.** `datacow skill install` writes the skill that matches your binary into an agent harness. The MCP server serves the same skill through the MCP skills extension.

---

## Installation

### Homebrew (macOS and Linux)

```bash
brew install polesen/tap/datacow
```

Upgrade later with `brew upgrade datacow`.

> The formula builds from source. Homebrew installs the Go toolchain as a build-only dependency, verifies the release tarball against the pinned SHA256, and compiles on your machine. The binary needs no signing or notarization.

### From source

```bash
git clone https://github.com/polesen/datacow
cd datacow
make doctor
make build
```

Go 1.27 or later is required. `make doctor` checks the rest of the host tooling and prints install hints for anything missing.

---

## Usage

### Terminal UI

```bash
datacow --connection-string="postgres://user:pass@localhost/mydb"
datacow --connection-string="mysql://user:pass@localhost/mydb"
datacow --connection-string="sqlite:///path/to/app.db"
```

Drop the database name (`mysql://user:pass@localhost/` or a native MySQL DSN with no `/dbname`) to connect to the server only: MySQL then lists every database's tables as `database.table` and can query and join across them. A Postgres URL with no database lands on the `postgres` database and lists all user schemas, with non-`public` tables qualified as `schema.table`.

All tables and views are auto-discovered as datasets. No configuration is required.

Press `?` in the TUI for the full keybinding reference. The reference lives in the app because it changes with the binding map. It is not copied here.

### Configuration

Config is optional. Generate a starter file instead of writing one by hand:

```bash
$ datacow config init
Add a first datasource now? [y/N]: y
Database type [postgres/mysql/sqlite]: postgres
Host [localhost]: 
...
Password: 
Store password in [env/embed/none] [env]: 
wrote ./datacow.yaml
config search order:
  1. --config <path>
  2. ./datacow.yaml
  3. ~/.config/datacow/config.yaml
```

On a terminal, init asks for a first datasource and probes it read-only, adding its first three tables as datasets. After writing, it prints `wrote <path>` and the config search order: the `--config` path, `./datacow.yaml`, then the canonical per-user config path (`$XDG_CONFIG_HOME/datacow/config.yaml` when that variable is set to an absolute path on any OS, default `~/.config/datacow/config.yaml` on Linux and macOS, `%APPDATA%\datacow\config.yaml` on Windows). On macOS the search then falls back to `~/Library/Application Support/datacow/config.yaml`. A password is offered an env-var home by default and is never printed; a failed probe still writes the file with a redacted note. Decline the questions, or run without a terminal, and init writes a commented template with a Postgres, MySQL, and SQLite example instead. With `--connection-string` it writes that datasource directly. Init refuses to overwrite an existing file without `--force`; `--dry-run` prints the template to stdout and the would-write path plus the search order to stderr, and writes nothing.

Or write a minimal file by hand. It names datasources and saved datasets:

```yaml
datasources:
  - name: production
    connection_string: postgres://datacow@prod-host/mydb

datasets:
  - name: recent_orders
    datasource: production
    sql: "SELECT * FROM orders WHERE created_at > now() - interval '7 days'"
  - name: orders_by_status
    datasource: production
    sql: "SELECT * FROM orders WHERE status = :status"
    variables:
      - name: status
        default: shipped
```

Run `datacow --config datacow.yaml` to use it.

A `sql:` dataset can reference `:name` variables. The CLI takes `--param name=value` and prompts on a terminal for a value with no default. The TUI prompts when the dataset is opened, with declared defaults prefilled.

A large query can live in a `.sql` file instead of YAML. Point a dataset's `query_file:` at a file, or set `queries_dir:` at the top level or on a datasource and every `.sql` file in that directory becomes a dataset named after the file (top-level datasets are unscoped, per-datasource ones only appear on that datasource). Relative paths resolve against the config file's directory, a leading `~` expands to your home directory, and editing a file-backed dataset in the TUI saves back to the `.sql` file.

Passwords can come from an environment variable, a `0600` file, the OS keychain, or a credential helper instead of the connection string. TLS is configured in a `tls:` block per datasource. [docs/CONFIGURATION.md](docs/CONFIGURATION.md) is the reference for every key, the precedence rules, troubleshooting, and how to create the keychain item on each platform. Run `datacow config check` to see which config file it loaded (the first line of the report) and which credential source and TLS mode each datasource resolves. Neither that command nor `--connect` prints a password.

### Headless and scripting

Headless commands never start the TUI. They reuse the same config and read-only connections. Diagnostics go to stderr and exit codes are stable for scripts.

```bash
datacow datasets list --connection-string="$DATACOW_DSN"
datacow schema describe users --connection-string="$DATACOW_DSN"
datacow query users --connection-string="$DATACOW_DSN" \
  --filter 'status=shipped' --sort id:desc --limit 100 -o json
datacow export users --connection-string="$DATACOW_DSN" --to users.csv
datacow commands list -o json
```

On a terminal, `query` prints a table capped at 100 rows. When stdout is piped, it prints one JSON object per line with no cap. `-o` also accepts `csv`, `tsv`, `jsonl`, and `xlsx` where the command allows it. `datacow <command> --help` lists the flags for one command. `datacow commands list -o json` lists every command and flag in machine-readable form.

### For AI agents

Datacow ships two ways for an agent to work with a database. The embedded skill teaches the workflow. The MCP server gives the agent bounded read access through tools.

Install the skill into a project or a user profile.

```bash
datacow skill install
datacow skill install --scope user --harness claude
datacow skill show
datacow skill check
```

The default project install writes `.agents/skills/datacow/SKILL.md` and `.claude/skills/datacow/SKILL.md`. Repeat `--harness` to target other harnesses. `skill check` reports whether an installed copy still matches the binary. Rerun `skill install` after upgrading datacow to update the copy. `skill show` prints the skill text to stdout.

Register the MCP server with an agent tool, then point the agent at a configured datasource.

```bash
datacow mcp install --harness claude --datasource sample
datacow mcp install --harness opencode --harness claude --datasource sample --dry-run
datacow mcp --datasource sample
```

`mcp install` runs the harness's own `mcp add` command once per `--harness` value (`opencode`, `claude`, `codex`, or `pi`). `--dry-run` prints the command or snippet and writes nothing. Project scope refuses `--connection-string`, so a secret is never written into a repo file. Prefer `--datasource` with a named config entry.

Set `description:` on that datasource to tell the model what the database holds. The MCP server puts that text in every tool description and in the `list_datasets` output. See [Tell the model what this datasource holds](docs/MCP.md#tell-the-model-what-this-datasource-holds).

The server exposes four read-only tools. `list_datasets` names every addressable dataset. `describe_dataset` returns columns, keys, indexes, and foreign keys for one name. `query_dataset` reads one bounded page of rows, capped at 200 rows per page. `table_stats` returns catalog sizes and a row estimate for one table. There is no raw SQL tool. An agent works through dataset names, exactly as a person does in the TUI. Add `--audit-log PATH` to record metadata-only session and tool-call events, with no filter values and no row data.

The MCP server also serves the embedded skill through the MCP skills extension, for hosts that support it. [docs/MCP.md](docs/MCP.md) documents the tools, the install scopes, and the security rules in full.

#### Schema-only mode for agents

Pass `--schema-only` to expose only the schema of a datasource. An agent can learn tables, columns, keys, relationships, and catalog sizes, and can never read row data. Set `schema_only: true` on a datasource in the config file for the same behavior on every run that names that datasource, with no flag needed.

```yaml
datasources:
  - name: sample
    connection_string: postgres://datacow@127.0.0.1:5432/sample
    schema_only: true
    schema_query_interval: 100ms
```

In schema-only mode `query` and `export` refuse with exit 2 and `export` creates no file. The TUI shows `schema-only` in the header and refuses to open the row browser. The MCP server drops `query_dataset`, states in its tool descriptions that row data is not available, and carries `schemaOnly: true` in `list_datasets` output. `table_stats` stays available in both modes. `datasets list`, `datasets describe`, the `schema` commands (including `schema stats`), and the TUI table info overlay keep working. Describing a saved SQL dataset fails in this mode because it needs a probe query.

Catalog reads when a datasource opens can be spaced by `schema_query_interval` on the datasource or `--schema-query-interval`, as a Go duration such as `100ms`. The flag wins over the YAML value. An explicit `0s` from either disables pacing, and when neither is set there is no spacing and catalog reads run at full speed.

**Query log.** `--query-log PATH`, or `query_log:` in the config file, appends one JSON line per completed database operation to a `0600` file. Each line records the real SQL sent to the database and any bound values, so treat the file as private data.

---

## Architecture

Three adapters sit on one core library. Each adapter holds presentation logic only. Business logic and SQL live in core.

```
TUI ─────────┐
CLI ─────────┼──► core library ──► DB drivers
MCP server ──┘      PostgreSQL, MySQL, SQLite
```

```text
/cmd                      Cobra CLI entry point and every headless command
/internal
  /core
    /db                   Client interface and the PostgreSQL, MySQL, and SQLite drivers
    /schema               Schema introspection
    /dataset              Dataset resolution and query execution
    /export               CSV, TSV, Excel, and JSON export
    /config               YAML config loading
    /agent                Embedded skill text, rendering, and install targets
    /render               Table, JSON, and JSON-lines output writers
  /mcp                    MCP stdio server and skills extension. No SQL of its own
  /tui                    Bubble Tea TUI. Uses core directly
```

The TUI, the CLI, and the MCP server all reach data through `dataset.Executor`. The executor whitelists every column and sort name against the schema and binds every filter value as a parameter. An MCP caller gets the same injection protection as a person at the CLI.

`datacow serve` is a stub that prints `serve: not yet implemented`. The HTTP API and the web app are planned work in [`plan/later/`](plan/later/). Phase 2 of the MCP design attaches the same server to `datacow serve` once it exists. See [docs/MCP.md](docs/MCP.md).

---

## Development

Datacow runs on the host. There is no devcontainer.

```bash
make doctor                                  # check tools, print install hints
docker compose -f docker-compose.dev.yml up -d
make seed                                    # load sample databases

make test                                    # gotestsum
make test-race                               # with the race detector
make run ARGS='--connection-string="postgres://datacow:datacow@127.0.0.1:5432/datacow_sample"'
make run ARGS='--connection-string="sqlite://.tmp/datacow_sample.db"'
make build
```

Agent workflow is pstack plus [`AGENTS.md`](AGENTS.md). OpenCode is the main driver. Claude Code is supported through the same pstack setup. Work is scoped as stories in [`plan/stories/`](plan/stories/). Shipped work is recorded in [`docs/HISTORY.md`](docs/HISTORY.md).

---

## Status

**Implemented.** TUI, headless CLI, MCP server over stdio, embedded agent skill, PostgreSQL, MySQL, and SQLite drivers, filter, sort, export, foreign key drill-down in both directions, saved perspectives, custom datasets with variables, YAML config with credential sources and TLS.

**Planned.** HTTP API and web app (`datacow serve` is a stub), natural language filtering through an LLM, MSSQL and Oracle drivers.

---

## Contributing

Contributions are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md). For security issues, follow [SECURITY.md](SECURITY.md) and report privately.

## License

[MIT](LICENSE) © Per Olesen.
