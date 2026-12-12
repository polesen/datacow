# Connect without a password in the config file

- **slug:** `credential-sources` · **branch:** `story/credential-sources` · **depends on:** `credential-leaks` (merged)
- **size:** M (one session, tightly scoped)
- **touches:** core, docs

> **TL;DR** — A datasource entry can name where its password comes from instead of
> containing it. Three flat keys cover an environment variable, a `0600` file, and a
> credential helper, and vendor ambient files resolve underneath so an existing
> `psql` or `mysql` setup keeps working without the README teaching the asymmetry.
> The keychain is the fourth source and lands in its own story, because it adds a
> dependency and three platforms to the test surface.

## Outcome

I can point datacow at a database with no password in the YAML, using one mechanism
that works the same for every database, and I never have to learn a vendor-specific
credential file to get there.

## Why

Measured in [credential handling](../../docs/design/credential-handling.md), spikes
1, 2, 3, 1b, and 11. Postgres and MySQL differ in what they read and in whether one
file can serve several datasources: `~/.pgpass` matches per host, port, database,
and user, while `~/.my.cnf [client]` holds a single credential. Teaching either as
the primary path would export that asymmetry to the user. Credentials must be
injected into the parsed driver config, not re-emitted into a DSN string.

## In scope

- `DatasourceConfig` gains `password_env`, `password_file`, and
  `credential_helper` (argv list). Setting more than one is a validation error.
- A resolver in core with the precedence table from the design doc: DSN password,
  then `password_env`, then `password_file`, then helper, then vendor ambient, with
  the keychain and the prompt added by later stories.
- The resolver is one function with one signature for every vendor. The vendor
  branch chooses how to apply the value, never what the user must configure.
- `password_file` reads only a file whose mode is `0600` or tighter and refuses a
  looser file with an error naming the path and the mode. On a platform without
  POSIX modes, check what the platform does expose and skip the mode gate when it
  exposes nothing.
- `credential_helper` runs the argv list and reads the first line of stdout. The
  config file is trusted input, the same way git's credential helper is, and the
  README says so in one sentence.
- Applying a resolved password to the parsed config. For Postgres set
  `pgconn.Config.Password`; for MySQL set `mysql.Config.Passwd`. No string
  surgery.
- Vendor ambient as a silent fallback, not the documented path. Postgres needs no
  code. MySQL gets a ~30-line reader for `MYSQL_PWD` and `~/.my.cnf [client]`, no
  new dependency.
- A source configured in the file is authoritative. An unset variable, a missing or
  loose file, or a failing helper is an error naming the key and the problem, never
  a fallback.
- When no source yields a value, the connection error names the neutral sources
  first and the vendor files second, in one list.
- Acceptance tests against the seeded Postgres and MySQL for every source in this
  story, plus fallback tests that run the `psql` and `mysql` binaries with the same
  environment.

## Out of scope / What NOT to change

- No keychain. That is `keychain-source`.
- No interactive prompt. That is `password-prompt`.
- No TLS block. That is `tls-config`.
- Never write to any credential store.
- Do not expand `${VAR}` anywhere in the config file. The design doc records why.
- Do not change the `db.Client` interface. Only the connect path gains options.
- Do not add a password field to the YAML. A literal password stays in
  `connection_string`.

## Acceptance criteria

- `password_env` works when the variable is set and fails with an error naming the
  variable when it is not.
- `credential_helper` connects using a stub script on `PATH` that prints the
  password, and a non-zero exit is an error naming the command.
- `password_file` connects from a `0600` file and refuses a `0644` file with an
  error naming the path and the mode.
- A configured source that yields nothing is an error, not a prompt: an unset
  `password_env` fails the connection even on a pty.
- A DSN password wins over every other source.
- Two credential-source keys set at once fail config validation with a message that
  names both.
- Fallback coverage: a Postgres datasource with no password and only `~/.pgpass`
  connects, and the test proves `psql` connects with the same environment.
- Fallback coverage: a MySQL datasource with no password and only
  `~/.my.cnf [client]` connects, and the test proves `mysql` connects with the same
  environment.
- The "no credential found" error lists every source that was tried, neutral
  sources first.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
