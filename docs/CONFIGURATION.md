# Configuration

datacow runs with no config file at all. This page is the reference for when you
want one, and for working out why a connection is not doing what you expect.

`datacow config check` prints the loaded config file first, then the resolved
settings for every datasource without connecting, and
`datacow config check --connect` also tries the connection. Neither ever prints
a password.

## Where the file lives

datacow looks for, in order:

1. the path given with `--config`
2. `./datacow.yaml`
3. the canonical per-user config path:
   - any OS, when `XDG_CONFIG_HOME` is set to an absolute path:
     `$XDG_CONFIG_HOME/datacow/config.yaml`
   - Linux and macOS, otherwise: `~/.config/datacow/config.yaml`
   - Windows, otherwise: `%APPDATA%\datacow\config.yaml`
4. macOS only, after the canonical path:
   `~/Library/Application Support/datacow/config.yaml`. datacow reads this
   file only when no earlier path qualifies.

A relative or empty `XDG_CONFIG_HOME` is ignored. Without `--config`, the
first file that contains a datasource or a dataset wins. There is no fallback
to `~/.datacow/config.yaml`; move a config from there if you have one. datacow
writes the file with mode `0600`. A config loaded from the macOS fallback
keeps saving back to that file, while a save with no loaded config file goes
to the canonical per-user path.

## Generating a starter file

`datacow config init` writes `./datacow.yaml` (or the `--config` path) with mode
`0600`. It refuses to overwrite an existing file unless `--force` is set. After
writing, it prints `wrote <path>` and the config search order (`--config` path,
`./datacow.yaml`, then the per-user paths above). With `--dry-run`, stdout
is the template only and `dry-run: would write <path>` plus the same search
order go to stderr; nothing is written.

- With no connection to add, the file is a commented template: a Postgres, a
  MySQL, and a SQLite datasource example, plus commented dataset, TLS,
  credential-source, `queries_dir`, and `schema_only` examples. It loads as an
  empty config.
- On a terminal it asks whether to add a first datasource. The questions are
  database type, host, port, database, user, a hidden password, where that
  password lives, and a TLS mode (a file path only for SQLite). The default
  home for a password is `password_env` (default name
  `DATACOW_<NAME>_PASSWORD`); embedding it in the connection string and keeping
  it probe-only are the other choices. A password for probing is never printed.
  `--no-ask`, or a run with no terminal, never prompts.
- `--connection-string` writes that datasource under `--name` (default `main`)
  instead of asking. `--password-env VAR` adds a `password_env` line and the
  probe reads the password from it, and `--tls-mode disable|require|verify-full` adds a `tls`
  block.

When a datasource is known, init probes it read-only (ping plus table list,
10s timeout) unless `--no-probe` is set. On success the first three tables
become active `datasets:` entries. On failure the datasource is still written,
a redacted note says why no datasets were added, and the command exits 0. The
written file is checked with the same loader `datacow` uses.

## Schema

A JSON Schema for this file ships embedded in the binary. `datacow skill install`
writes it as `config.schema.json` beside `SKILL.md` in each harness skills
directory, and the MCP server serves the same bytes at
`skill://datacow/config.schema.json`.

Point an editor at the installed file to get completion and checking while
you write config. In VS Code, with the YAML extension:

```json
"yaml.schemas": {
  "/path/to/.agents/skills/datacow/config.schema.json": "datacow.yaml"
}
```

The schema is stricter than the runtime loader by design. Unknown keys are an
error in the editor and ignored at runtime, and a datasource without `name` or
`connection_string` is flagged in the editor while the loader stays lenient.
`Load` remains the only validator: a file the editor accepts can still fail to
load, and a file it rejects can still load.

## Top level

```yaml
query_log: ~/.config/datacow/queries.jsonl   # optional

datasources:                          # named connections
  - name: production
    connection_string: postgres://datacow@db.internal:5432/app
    queries_dir: prod_queries         # optional: .sql files scoped to this datasource

datasets:                             # optional named views
  - name: recent_orders
    datasource: production
    table: orders
```

## Datasets

Each dataset names exactly one source: a `table:`, an inline `sql:`, or a
`query_file:` holding the SQL in a file. Setting more than one is a config error.

```yaml
queries_dir: queries            # optional: one dataset per .sql file below

datasets:
  - name: recent_orders
    datasource: production
    description: Orders placed in the last 30 days, newest first.
    table: orders
  - name: shipped_last_week
    datasource: production
    sql: SELECT * FROM orders WHERE shipped_at > now() - interval '7 days'
  - name: big_report
    query_file: queries/big_report.sql
    variables:
      - { name: region, default: eu }
```

A `query_file:` loads once when the config loads. A missing file, or a file
that is empty apart from whitespace, fails the load with an error naming the
dataset. Relative `query_file:` and `queries_dir:` paths resolve against the
directory holding the config file, not the working directory. A leading `~`
expands to your home directory.

`queries_dir:` adds one dataset per `.sql` file in the directory. The dataset
name is the file stem, files are read in sorted order, and dotfiles, other
extensions, and subdirectories are skipped. The walk is not recursive.
Discovered datasets from the top-level `queries_dir:` carry no `datasource:`,
so they are available on every connection. A datasource may set its own
`queries_dir:`, and files discovered that way are scoped to that datasource,
so they are only listed and accessible there. An explicit dataset with the
same name wins where the two overlap in scope, and the file is skipped.
When a command names a dataset and no datasource is selected, datacow lists
only the datasources that have that dataset in its error.

Keep one query per file. datacow wraps dataset SQL as a subquery, so a file
holding two statements fails at the database, while one trailing `;` is fine.
Use `:name` variables as with inline SQL, not `$1` or `?`. Variables are
allowed on `sql:` and `query_file:` datasets only. Perspectives stay
table-only.

Treat a config and its `queries_dir:` as code you trust. Opening a dataset
runs its file's SQL on the connected database, within the read-only session,
and saving an edit writes the file it points at.

Saving the config never writes a discovered dataset to YAML and never inlines
file SQL into YAML; the `query_file:` reference is all that lands in the file.
Pressing `E` to edit a file-backed dataset in the TUI writes the `.sql` file
itself, for explicit and discovered datasets alike.

### Telling the model what a dataset holds

Any dataset may set `description:`. One or two sentences on what the dataset
contains and when to use it is enough. The MCP server returns it in
`list_datasets` and `describe_dataset`. See
[Tell the model what each dataset holds](MCP.md#tell-the-model-what-each-dataset-holds).

A SQL dataset may instead, or as well, start with a description comment:

```sql
-- description: Orders shipped in the last week, by region.
SELECT * FROM orders WHERE shipped_at > now() - interval '7 days'
```

The comment may run over several `-- description:` lines. They join with one
space. Other leading comments and blank lines are allowed before and between
them. The scan stops at the first line of SQL, so a description after the query
is ignored. The comment stays in the SQL. Every supported dialect ignores it,
and a `:variable` named only inside it is not a query variable.

`description:` in YAML wins over the comment. The comment wins over a catalog
comment on the backing table. A table with a catalog comment and no authored
text uses that comment, on Postgres and MySQL. SQLite tables have no catalog
comments. A perspective carries its parent dataset's description.

| Key | Required | Meaning |
|---|---|---|
| `name` | yes | Dataset name used to address it in queries. |
| `description` | no | One or two sentences on what this dataset holds. See above. |
| `datasource` | no | Datasource this dataset belongs to. Omit for every datasource. |
| `table` | one of `table`, `sql`, `query_file` | Physical table, optionally schema-qualified. |
| `sql` | one of `table`, `sql`, `query_file` | Inline SQL. Use `:name` placeholders for variables. |
| `query_file` | one of `table`, `sql`, `query_file` | Path to a file holding the SQL. |
| `variables` | no | Named variables. `sql:` and `query_file:` datasets only. |
| `perspectives` | no | Saved column, filter, and sort presets. Table datasets only. |

## Datasource keys

| Key | Required | Meaning |
|---|---|---|
| `name` | yes | Shown in the picker, the header, and `datasets[].datasource`. |
| `description` | no | One or two sentences on what the database holds. The MCP server states it in every tool description and in the `list_datasets` output. See [Tell the model what this datasource holds](MCP.md#tell-the-model-what-this-datasource-holds). |
| `connection_string` | yes | Driver and endpoint. See the accepted forms below. |
| `queries_dir` | no | Directory of `.sql` files discovered as datasets scoped to this datasource. Relative paths resolve against the config file's directory. |
| `schema_only` | no | Schema-only mode for this datasource: schema and catalog statistics only, no row data. |
| `schema_query_interval` | no | Minimum spacing between schema-read queries, as a Go duration such as `250ms`. Zero or greater only. |
| `password_env` | no | Name of one environment variable holding the password. |
| `password_file` | no | Path to a file holding only the password. Mode must be `0600` or tighter. |
| `password_keyring` | no | `service/account` of an OS keychain item. datacow only reads. |
| `credential_helper` | no | Argv list; the first line of stdout is the password. |
| `tls` | no | Transport policy. See [TLS](#tls). |

At most one of the four password keys may be set. Two at once is a config error
that names both.

Accepted `connection_string` forms:

```
postgres://user@host:5432/db
postgresql://user@host/db?sslmode=disable
mysql://user@host:3306/db
user@tcp(host:3306)/db
sqlite:///path/app.db
file:app.db?mode=ro
/path/app.db
```

A password embedded in the string still works and wins over every other source.
Prefer one of the named sources so the file can be shared.

## How a password is chosen

| Order | Source | Per datasource |
|---|---|---|
| 1 | a password in `connection_string` | yes |
| 2 | `password_env` | yes, one variable per entry |
| 3 | `password_file` | yes, one file per entry |
| 4 | `password_keyring` | yes, one item per entry |
| 5 | `credential_helper` | yes, one command per entry |
| 6 | the terminal prompt | yes, asked once |
| 7 | the sources your database client already uses | only Postgres can serve several datasources this way |

A source that is configured is authoritative. If the variable is unset or empty,
the file is missing or too permissive, the keychain item is absent, or the helper
fails, the connection stops with an error naming that source. datacow does not
fall through to another one, because a stale variable silently connecting as a
different account is worse than a clear failure.

When nothing supplies a password and a terminal is attached, datacow asks once
with echo off. `--no-ask` disables that; a run without a terminal never prompts and
instead reports the sources it tried.

`datacow` also reads the credential sources your database client already uses, so
an existing setup keeps working. `datacow config check` shows which source won. The
README does not teach those formats, because the two vendors' files behave
differently.

### Environment variable

```yaml
password_env: PROD_DB_PASSWORD
```

An empty variable counts as unset.

### Password file

```yaml
password_file: ~/.config/datacow/prod.pw
```

One line, no quotes. A mode looser than `0600` is refused with an error naming the
path and the mode. A leading `~` is expanded.

### Keychain

```yaml
password_keyring: datacow/prod
```

The format is `service/account`.
For `datacow/prod`, the service is `datacow` and the account is `prod`.
Datacow only reads the item.
Create the item yourself with your OS tool.
Do not type the password as a command argument.
Each command below prompts for the password instead.

#### macOS

Run:

```bash
security add-generic-password -U -s datacow -a prod -w
```

`-w` last and with no value prompts for the password.
`-U` updates the item when it already exists.

Or create it in Keychain Access.
Open the login keychain.
Add a new Password Item.
Set name to the service and account to the account.
For this example, set name to `datacow` and account to `prod`.

Remove the item with:

```bash
security delete-generic-password -s datacow -a prod
```

#### Linux

Linux works only with a running, unlocked Secret Service provider in a desktop
session. GNOME Keyring and KWallet are examples.

Run:

```bash
secret-tool store --label='datacow prod' service datacow username prod
```

From a tty, `secret-tool` prompts for the password.
Run the same command again to update the item.
Remove the item with:

```bash
secret-tool clear service datacow username prod
```

On a headless run, use `password_file` or `credential_helper` instead.

#### Windows

Run:

```cmd
cmdkey /generic:datacow:prod /user:prod
```

Omit `/pass` so Windows prompts for the password.
Or create it in Credential Manager.
Open Credential Manager, then Windows Credentials, then Add a generic
credential.
Set Internet or network address to `datacow:prod` and user name to `prod`.

Credential Manager may list the entry as `LegacyGeneric:target=datacow:prod`.
Remove the item with:

```cmd
cmdkey /delete:datacow:prod
```

#### Verify

On every platform, run:

```bash
datacow config check --connect
```

It names the password source and never prints the password.

The keychain is best-effort: a missing backend is reported as unavailable, and
the other sources still work. Only macOS is covered by the test suite.

### Credential helper

```yaml
credential_helper: ["op", "read", "op://Engineering/prod-db/password"]
```

datacow runs the command and takes the first line of stdout. A non-zero exit is an
error and includes the helper's stderr. The config file is trusted input, the same
way git treats a credential helper.

## TLS

```yaml
tls:
  mode: verify-full            # disable | require | verify-full
  root_cert: ~/certs/prod-ca.pem
  client_cert: ~/certs/client.pem
  client_key: ~/certs/client-key.pem
  server_name: db.internal
```

| Field | Effect |
|---|---|
| `mode: disable` | No TLS. |
| `mode: require` | Encrypted, certificate not verified. |
| `mode: verify-full` | Chain and host name verified. `root_cert` defaults to the system roots. |
| `root_cert` | CA bundle. Only valid with `verify-full`. |
| `client_cert`, `client_key` | Client certificate pair. Set both or neither. |
| `server_name` | Override the host name used for verification. |

The block wins over `sslmode` or `tls` parameters in the connection string. With no
block, driver defaults apply: Postgres may negotiate unverified TLS or fall back to
plaintext, and MySQL is plaintext. datacow does not warn about that; add a block
when it matters. SQLite rejects the block.

`verify-ca` is not offered for MySQL because the driver has no clean equivalent;
`verify-full` or `require` covers the real cases.

## Checking a configuration

```bash
datacow config check
datacow config check --config ./datacow.yaml
datacow config check --connect
datacow config check --connection-string 'postgres://datacow@db.internal/app'
```

The first line names the config file that was loaded (`config: <path>`). With
`--connection-string` it reads `config: none (--connection-string)`, and when no
default file qualifies it reads `config: none (searched: ...)` listing the
default paths it searched.

Example output:

```
config: ./datacow.yaml
production
  driver:   postgres
  address:  db.internal:5432
  database: app
  user:     datacow
  password: password_env PROD_DB_PASSWORD
  tls:      verify-full
  connect:  ok
```

`--connect` pings the server and reports a failure inline. The command exits
non-zero if a source is missing or a connection fails, so it works as a preflight
step.

## Debug log

```bash
datacow --debug-log ~/.config/datacow/debug.log --config ./datacow.yaml
```

Lines are appended with mode `0600` and name only the source, never a value:

```
2026-12-12T09:14:03Z production: credential: password_env PROD_DB_PASSWORD
2026-12-12T09:14:03Z production: tls: verify-full
```

This is the way to find out which source won when a connection succeeds but with
the wrong account. Nothing is written unless the flag is set.

## Troubleshooting

| Message | What it means |
|---|---|
| `password_env X is empty or not set` | The variable is unset or empty. Export it, or change the key. |
| `password_file ... has mode 0644, want 0600 or tighter` | Run `chmod 600` on the file. |
| `password_file ... is empty` | The file has no content, or only a newline. |
| `no keychain item for service ...` | Create the item first (see [Keychain](#keychain) above), or correct `service/account`. |
| `keychain unavailable on ...` | On Linux, no unlocked Secret Service session is available. Unlock it or run in a desktop session, or use `password_file`, `password_env`, or a helper. |
| `no password for ... and no terminal to ask on` | A script or headless run. Configure a source, or use `--no-ask` and expect the failure. |
| `server does not support SSL` | `tls.mode` is `require` or `verify-full` but the server has no TLS. |
| `failed to verify certificate` | Wrong CA, wrong host, or `server_name`; check `root_cert`. |
| `permission denied for table ...` | The credential worked. The database user lacks a grant. |

Run `datacow config check --connect` first; it separates a resolution problem from
an authentication or permission problem.
