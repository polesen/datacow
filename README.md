# Datacow

Zero-config terminal database explorer. Connect with a single connection string and immediately navigate tables, drill through foreign key relationships, filter, sort, and export — no SQL required.

Like [k9s](https://github.com/derailed/k9s) or [lazygit](https://github.com/jesseduffield/lazygit), but for databases.

[![Latest release](https://img.shields.io/github/v/release/polesen/datacow?sort=semver&logo=github)](https://github.com/polesen/datacow/releases/latest)
[![Homebrew](https://img.shields.io/badge/brew-polesen%2Ftap%2Fdatacow-FBB040?logo=homebrew&logoColor=white)](https://github.com/polesen/homebrew-tap)
[![CI](https://img.shields.io/github/actions/workflow/status/polesen/datacow/ci.yml?branch=main&logo=github&label=CI)](https://github.com/polesen/datacow/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/github/license/polesen/datacow)](LICENSE)

```bash
brew install polesen/tap/datacow
```

---

> **Experiment in progress**
>
> A deliberate exploration of how far vibe coding can go with current AI tooling. Every line of code, architecture, tests, and documentation were produced by AI agents (OpenCode and Claude Code) — no code written by hand. The guidance comes from years of hands-on experience across languages, architecture, and testing.
>
> The tool is real and usable. The experiment is ongoing.

---

## Features

- **Zero-config** — point at a connection string, auto-discovers all tables and views
- **Keyboard-driven TUI** — navigate entirely without a mouse
- **FK drill-down** — follow foreign key relationships between tables interactively
- **Filter and sort** — filter rows by column value, sort by any column
- **Export** — save to CSV or Excel directly from the browser
- **Query log** — see every SQL query executed, with timing
- **Cell viewer** — inspect long values and save cell contents to file
- **Schema explorer** — browse the full schema tree (tables, columns, types)
- **Multi-datasource** — switch between multiple databases in one session
- **Custom datasets** — define named views as saved SQL queries via YAML config
- **PostgreSQL, MySQL and SQLite** — full support for all three; MSSQL, Oracle planned

---

## Usage

### Zero-config (quickest way to start)

```bash
datacow --connection-string="postgres://user:pass@localhost/mydb"
datacow --connection-string="mysql://user:pass@localhost/mydb"
datacow --connection-string="sqlite:///path/to/app.db"
```

All tables and views are auto-discovered as datasets. No configuration required.

### With a config file

```yaml
# datacow.yaml
query_log: ~/.datacow/queries.jsonl

datasources:
  - name: production
    connection_string: postgres://user:pass@prod-host/mydb
  - name: analytics
    connection_string: mysql://user:pass@analytics-host/reports
  - name: local
    connection_string: sqlite:///Users/you/app.db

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

```bash
datacow --config datacow.yaml
```

A `sql:` dataset can reference `:name` variables, always bound as parameters. A
`variables:` entry gives one a default; `--param name=value` overrides it on the
command line, and a value with no default and no `--param` is prompted for on a
terminal. The TUI shows a prompt when a `:name` query is opened, with declared
defaults prefilled so they can be accepted or edited.

A datasource can name where its password comes from instead of embedding it:

```yaml
datasources:
  - name: production
    connection_string: postgres://datacow@prod-host/mydb
    password_env: PROD_DB_PASSWORD        # one environment variable
    # password_file: ~/.datacow/prod.pw   # 0600 file, one line
    # password_keyring: datacow/prod      # service/account in the OS keychain
    # credential_helper: ["op", "read", "op://Eng/prod-db/password"]
```

Set at most one per datasource. A source that is set is authoritative: if the
variable is unset, the file is missing or readable by anyone else, the keychain
item is absent, or the helper fails, datacow reports that instead of trying
another source. A password already in `connection_string` wins over all of them.
`datacow` writes the config file with mode `0600`, and never writes to the
keychain, so create that item yourself with Keychain Access or `secret-tool`. The
keychain is best-effort on macOS, Linux, and Windows; only macOS is tested here.

Encryption is configured the same way for both vendors:

```yaml
datasources:
  - name: production
    connection_string: postgres://datacow@prod-host/mydb
    tls:
      mode: verify-full            # disable | require | verify-full
      root_cert: ~/certs/prod-ca.pem
      # client_cert: ~/certs/client.pem
      # client_key: ~/certs/client-key.pem
      # server_name: db.internal
```

Without a `tls` block datacow leaves the driver defaults alone, which means
Postgres may negotiate unverified TLS or fall back to plaintext, and MySQL is
plaintext. `require` encrypts without verifying the certificate; `verify-full`
checks the chain and the host name. The block wins over `sslmode` or `tls`
parameters in the connection string.

Every key, the password precedence rules, keychain setup commands, and
troubleshooting live in [docs/CONFIGURATION.md](docs/CONFIGURATION.md). Run
`datacow config check` to see which credential source resolves for each
datasource, and `datacow config check --connect` to try the connection. Neither
prints a password.

### Query log file

`datacow --query-log ~/.datacow/queries.jsonl` (or `query_log:` in the config
file) appends one JSON line per completed database operation, mode `0600`. Each line
records the timestamp, datasource, duration, row count, error, and the real SQL
sent to the database, schema introspection included. A leading `~` is expanded.
The log is append-only, so restarting datacow keeps the existing file. Read the
system queries with `jq`:

```bash
jq -r 'select(.kind == "system") | .queries[].sql' ~/.datacow/queries.jsonl
```

Bound arguments are recorded, so the file can contain database values. The
`0600` mode keeps it private to the account that ran datacow.

### Headless / scripting

Commands are grouped by resource. They never start the TUI and reuse the same
config and read-only connections. Diagnostics go to stderr.

```
datacow datasources list
datacow datasources describe <name> [--connect]
datacow datasets list
datacow datasets describe <name>
datacow schema list
datacow schema describe <table>
datacow schema indexes <table>
datacow schema fks <table>
datacow schema stats <table>
datacow query [<dataset>]
datacow export [<dataset>] --to <path>
```

```bash
# What is configured, and how one datasource would connect
datacow datasources list
datacow datasources describe production
datacow datasources describe production --connect

# Every name query accepts, with its kind and parent table
datacow datasets list --config datacow.yaml

# Describe any name query accepts: table, view, perspective, or dataset
datacow datasets describe users --connection-string="$DATACOW_DSN"
datacow datasets describe recent_orders --config datacow.yaml -o json

# The physical catalog: list tables and views, then describe one
datacow schema list --connection-string="$DATACOW_DSN"
datacow schema describe users --connection-string="$DATACOW_DSN"

# Indexes and foreign keys as JSON, for a script
datacow schema indexes users --connection-string="$DATACOW_DSN" -o json
datacow schema fks users --connection-string="$DATACOW_DSN" -o json \
  | jq -r '.[] | "\(.column) -> \(.references_table).\(.references_column)"'

# Catalog statistics: row estimate, sizes, last analyze/vacuum (not SQLite)
datacow schema stats users --connection-string="$DATACOW_DSN" -o json

# Two columns and five rows, as a table on a terminal
datacow query users --connection-string="sqlite:///path/app.db" --limit 5 --columns id,email

# JSON lines when piped, so jq can read it
datacow query orders --connection-string="$DATACOW_DSN" \
  --filter 'status=shipped' --sort total_amount:desc --limit 100 | jq .

# A saved dataset from the config, on a named datasource
datacow query recent_orders --config datacow.yaml --datasource production

# The name can also come from a flag or the environment
datacow query --dataset recent_orders --config datacow.yaml
DATACOW_DATASET=recent_orders datacow query --config datacow.yaml

# CSV for a spreadsheet, TSV for a pipeline
datacow query orders --connection-string="$DATACOW_DSN" -o csv > orders.csv
datacow query orders --connection-string="$DATACOW_DSN" -o tsv | awk -F'\t' 'NR>1 {n++} END {print n}'

# Write a file without redirecting stdout; the extension picks the format
datacow export orders --connection-string="$DATACOW_DSN" --to orders.csv
datacow export orders --connection-string="$DATACOW_DSN" --to out.jsonl
datacow query orders --connection-string="$DATACOW_DSN" --export out.xlsx
```

`--filter` takes `column=value`, `column>value`, `column<value`,
`column>=value`, `column<=value`, or `'column like value'`, and repeats. Values
are always bound parameters. `--sort` takes `column` or `column:desc` and
repeats. `--columns` selects and orders the output. `-o` picks `table`, `json`,
or `jsonl` for query, the listings, and the schema commands. `datasources
describe` prints the driver, address, database, user, password source, and TLS
mode, never the password. `query` also takes `csv`, `tsv`, and `xlsx`.

`export --to PATH` writes a file in every output format, and `query --export`
does the same from the query command. The format comes from `-o` when set,
otherwise from the extension (`.csv`, `.tsv`, `.xlsx`, `.json`, `.jsonl`,
`.ndjson`); a path with any other extension and no `-o` is a usage error. CSV and
TSV go through the same writer as the TUI export, so the bytes match. Files are
written beside the destination and renamed into place, so a failed or
interrupted run leaves an existing file untouched. On a terminal a finished
export prints `exported N rows to PATH` on stderr; a piped run stays silent, and
stdout is always empty. Ctrl-C removes the partial file and exits non-zero.

On a terminal the default output is a table capped at 100 rows. When stdout is
piped the default is one JSON object per line with no cap. `--limit N` overrides
the cap, and `--limit 0` means unlimited. A file export is never capped on a
terminal, because a truncated file is a broken file. A piped run never prompts
for a password; it fails with the password sources it tried.

Name lookup runs in this order: configured datasets, then tables and views
discovered in the database, then saved perspectives. A configured SQL dataset
resolves without a catalog scan, so it shadows a table of the same name. A
perspective applies its saved columns, filters and sort before the flags; a flag
filter replaces the saved filter on the same column and keeps the others.

| Selection | Precedence |
|---|---|
| Connection | `--connection-string` > `--datasource` > `DATACOW_DATASOURCE` > the only configured datasource |
| Dataset | positional argument > `--dataset` > `DATACOW_DATASET` |

A positional argument or a flag is never replaced by an environment value.
Passing both a dataset argument and `--dataset` is a usage error.

`datasets describe <name>` resolves a name exactly like `query`: a configured
dataset first, then a physical table or view, then a perspective. A table or view
reports its catalog kind, columns, primary key, indexes, and outbound foreign
keys. A perspective reports `kind: perspective` and its parent table, with the
catalog sections from the parent. A configured SQL dataset reports the columns
its query returns, with types empty and nullability unknown, and `null` for the
primary key, index, and foreign-key sections. An unknown or ambiguous name exits
3 with a suggestion.

`schema list` and the other `schema` commands read the physical catalog only.
They never resolve a configured dataset or a perspective, so `schema describe
<table>` describes the table even when a configured dataset shadows that name;
`datasets describe` is how you see the shadowing dataset instead. A name that
exists only as a configured dataset or perspective exits 3 from `schema describe`
and names the verb that resolves it. `schema indexes` and `schema fks` take a
physical table and print one row per index or outbound foreign key. An unknown
name exits 3 with a suggestion when a nearby name exists.

`schema stats <table>` reports the catalog's row estimate, byte sizes,
description, last analyze and vacuum, creation time, engine, and next
auto-increment. A field the driver cannot report is `null`, never `0`. The
command exits 1 for a view, because statistics are for tables, and on SQLite,
which does not implement them (`statistics not available`). The other commands
work on every driver.

Every `datasets describe` and `schema` command accepts `-o table`, `-o json`, or
`-o jsonl`, plus `--datasource`. A terminal defaults to a table and a pipe to
JSON lines, matching `query`, and the name is case-insensitive. The JSON shapes
are stable: `schema list`, `schema indexes`, and `schema fks` are arrays;
`datasets describe` and `schema stats` are single objects. In a describe object,
`null` for `primary_key`, `indexes`, or `foreign_keys` means the name is a SQL
dataset, where the catalog cannot answer; `[]` means a catalog-backed table or
view that has none. `kind` is the object's catalog kind, so a configured
`table:` alias to a view says `view`, and a perspective says `perspective`.

Exit codes are stable for scripts:

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | query or runtime failure |
| 2 | usage or flag error |
| 3 | unknown dataset, table, or datasource |
| 4 | connection or authentication failure |

### For AI agents

Datacow ships the skill an agent needs to use it well. Print it with
`datacow skill show`. Install it into a project with:

```bash
datacow skill install
datacow skill install --scope user
```

The project install is the default. It writes `.agents/skills/datacow/SKILL.md`
and `.claude/skills/datacow/SKILL.md`. Use `--harness claude` to write only the
Claude Code location, and repeat `--harness` (or comma-separate the names) for
any other harness. After upgrading datacow, rerun `datacow skill install` to
update the copy. `datacow skill check` reports whether an installed copy still
matches the binary. `datacow skill install --dry-run` previews the writes
without doing them. `datacow commands list -o json` names every command and
flag for discovery. Register the MCP server with a harness by running
`datacow mcp install --harness claude --datasource sample`; a host that
supports the MCP skills extension also picks the skill up from the server
itself. See `docs/MCP.md`.

### Keybindings

| Key | Action |
|-----|--------|
| `↑` / `↓` / `j` / `k` | Move cursor |
| `←` / `→` / `h` / `l` | Move / go back / select |
| `Enter` | Open dataset / drill into FK |
| `f` | Query filter |
| `/` | Local search / filter tables |
| `=` | Quick-filter the focused cell |
| `s` / `S` | Sort / sort manager |
| `x` | Export (CSV / Excel) |
| `r` | Refresh view |
| `v` | Open cell viewer |
| `L` | Toggle query log |
| `,` / `.` | Previous / next page |
| `g` / `G` | First / last row |
| `N` | Page size |
| `C` | Column picker |
| `>` / `<` | Drill forward / reverse FK |
| `i` | Table info |
| `z` | Maximize focused pane |
| `tab` / `shift+tab` | Next / previous pane |
| `1` / `2` / `3` | Focus tables / browser / SQL |
| `?` | Help |
| `Esc` | Back |
| `ctrl+p` | Fuzzy goto |
| `ctrl+r` | Refresh schema |
| `P` | Save perspective |
| `E` | Edit dataset SQL |
| `q` / `Q` / `Ctrl+C` | Quit |

---

## Installation

### Homebrew (macOS / Linux)

```bash
brew install polesen/tap/datacow
```

Upgrade later with `brew upgrade datacow`.

> Datacow is a **build-from-source** formula: Homebrew installs the Go toolchain
> as a build-only dependency, verifies the release tarball against the SHA256
> pinned in the formula, and compiles it locally. Because the binary is built on
> your machine it is never quarantined and needs no Apple signing/notarization.

### From source

```bash
git clone https://github.com/polesen/datacow
cd datacow
make doctor
make build
```

Go 1.27 or later required. `make doctor` checks the rest of the host tooling and
prints install hints for anything missing.

---

## Development

Datacow runs on the host; there is no devcontainer.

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

Agent workflow is pstack plus [`AGENTS.md`](AGENTS.md). OpenCode is the main
driver; Claude Code is supported through the same pstack setup. Work is scoped as
stories in [`plan/stories/`](plan/stories/); shipped work is recorded in
[`docs/HISTORY.md`](docs/HISTORY.md).

---

## Architecture

Three layers, one binary — core library used by both TUI and HTTP server (planned):

```
TUI app          HTTP server (planned)
    \               /
     [Core library]       ← all business logic
            |
       DB drivers
```

The TUI does not go through an HTTP API — it uses the core library directly. This keeps it fast, standalone, and zero-dependency.

```
/cmd                     # Entry point
/internal
  /core
    /db                  # DB connection + driver abstraction
    /schema              # Schema introspection
    /dataset             # Dataset resolution + query execution
    /export              # CSV, Excel export
    /config              # YAML config loading
  /tui                   # Bubble Tea TUI
    /views               # Panel components
    /keys                # Keybinding registry
```

---

## Status

Early development. Core TUI is functional and usable against PostgreSQL, MySQL and SQLite. No stable release yet.

**Implemented:** TUI, PostgreSQL + MySQL + SQLite drivers, filter/sort/export, FK drill-down, query log, cell viewer, schema explorer, multi-datasource, YAML config + custom datasets.

**Planned:** HTTP API, web app, natural language filtering via LLM.

---

## Contributing

Contributions are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). For security
issues, please follow [SECURITY.md](SECURITY.md) and report privately.

## License

[MIT](LICENSE) © Per Olesen.
