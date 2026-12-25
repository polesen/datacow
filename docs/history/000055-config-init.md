# `datacow config init` writes a starter config a first-run user can run with

- **Shipped:** 2026-12-25
- **PR:** [#142](https://github.com/polesen/datacow/pull/142)

> **TL;DR** — One command turns a blank directory into a working
> `datacow.yaml`. Skip the questions and you get a commented template with an
> example per supported database. Answer them (or pass
> `--connection-string`) and the file gets your datasource plus datasets for
> its first tables, with the cleverer features shown commented. Passwords are
> offered an env-var home by default, never silently embedded.

## Outcome

A new user runs `datacow config init`, answers a few optional questions (or
none), and immediately has a valid config that `datacow` picks up from
`./datacow.yaml`.

## Why

Config is optional and zero-config is the pitch, but the moment a user wants
saved datasets, named datasources, or agents, they hand-write YAML. A
generated, commented starting point teaches the format by example and removes
the blank-page problem.

## In scope

- `datacow config init` subcommand under the existing `config` noun.
- Writes `./datacow.yaml` by default, or the `--config` path; mode `0600`,
  parents created, atomic write.
- Refuses to overwrite an existing file unless `--force`. `--dry-run` prints
  the would-be file and writes nothing.
- No connection asked for (non-terminal run, or the user declines): the file
  is a commented template — Postgres, MySQL, and SQLite datasource examples,
  plus commented dataset, TLS, credential-source, `queries_dir`, and
  perspective examples. It loads as an empty config.
- A first datasource is optional and can come from questions on a terminal
  (database type, host, port, database, user, password, TLS mode; a path
  only for SQLite) or from the existing `--connection-string` flag.
  `--name`, `--password-env`, and `--tls-mode` cover the scripted path.
- When a datasource is known, datacow probes it read-only (ping + table
  list, `--no-probe` to skip). On success the first three tables become
  active `datasets:` entries. On failure the datasource is still written,
  datasets stay commented, and a redacted note says why.
- Passwords: interactive runs ask where the password lives (`password_env`
  by default, embed in the string, or defer to the runtime prompt). A
  prompted password used only for probing is never written.
- README gains a prominent get-started block; `docs/CONFIGURATION.md` and
  `docs/FEATURES.md` document the command.

## Out of scope / What NOT to change

- No TUI surface. CLI only, per the request.
- No config-format change, no new keys, no core template package.
- No second datasource, no datasource picker, no editing of an existing
  config (init only creates; `--force` regenerates from scratch).
- No changes to `config check`, loaders, or drivers.

## Acceptance criteria

- `datacow config init` in an empty directory writes a `0600` file that
  `config.Load` accepts and `datacow config check` reads as zero datasources.
- The template-only file shows a commented example for each of Postgres,
  MySQL, and SQLite, and commented examples of a `sql:` dataset with a
  variable, a `query_file:` dataset, a perspective, and credential/TLS keys.
- With a reachable `--connection-string` (SQLite file with tables), the
  written file has that datasource active and datasets naming real tables;
  `datacow datasets list --config <file>` shows them.
- Existing file + no `--force` fails and leaves the file untouched;
  `--dry-run` writes nothing.
- No password asked for probing ever appears in the file or in command
  output (env-var and defer choices).
- Interactive prompts never run without a terminal; a piped run writes the
  template-only file.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
