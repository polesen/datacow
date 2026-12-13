# Connect without a password in the config file

- **Shipped:** 2026-12-12
- **PR:** [#80](https://github.com/polesen/datacow/pull/80)

> **TL;DR** — A datasource names where its password comes from instead of
> containing it: an environment variable, a `0600` file, or a credential helper.
> Vendor ambient files resolve underneath, so an existing `psql` or `mysql`
> setup keeps working without teaching the asymmetry between them.

## Outcome

I can point datacow at a database with no password in the YAML, using one
mechanism that works the same for every database.

## Why

Postgres and MySQL differ in what they read and in whether one file can serve
several datasources. `~/.pgpass` matches per host, port, database and user,
while `~/.my.cnf [client]` holds a single credential. Documenting either as the
primary path would export that asymmetry to the user.

## What shipped

- `DatasourceConfig` gains `password_env`, `password_file` and
  `credential_helper`; setting more than one is a validation error naming both.
- One resolver with one signature for every vendor. The vendor branch decides
  how to apply a value, never what the user must configure.
- `password_file` refuses a file looser than `0600`, naming the path and mode.
- `credential_helper` runs the argv list and reads the first line of stdout.
  The config file is trusted input, as it is for git.
- The password is injected into the parsed driver config
  (`pgconn.Config.Password`, `mysql.Config.Passwd`), never re-emitted into a DSN.
- Vendor ambient resolution is a silent fallback: `~/.pgpass` needs no code, and
  MySQL got a small reader for `MYSQL_PWD` and `~/.my.cnf [client]` with no new
  dependency.
- A configured source is authoritative. An unset variable, a missing or loose
  file, or a failing helper is an error naming the key, never a fallback.

## Verification

Acceptance tests run every source against the seeded Postgres and MySQL, plus
fallback tests that run the real `psql` and `mysql` binaries with the same
environment to prove the ambient path agrees.
