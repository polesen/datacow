# TLS settings in the datasource config

- **Shipped:** 2026-12-12
- **PR:** [#83](https://github.com/polesen/datacow/pull/83)

> **TL;DR** — A datasource can state how to encrypt its connection with one
> neutral block that maps to both vendors. It makes the insecure defaults
> fixable without changing them.

## Outcome

I can require and verify an encrypted connection from the config file, and see
when a connection is unencrypted.

## Why

pgx's default `prefer` sets `InsecureSkipVerify` and silently falls back to
plaintext; `go-sql-driver` defaults to no TLS at all. A read-only browser
shipping a password-bearing DSN over an unverified channel is the threat this
closes.

## What shipped

- A `tls:` block per datasource with `mode`, `root_cert`, `client_cert`,
  `client_key` and `server_name`.
- Neutral modes `disable`, `require` and `verify-full`. `verify-ca` is left out
  because MySQL has no clean Go equivalent.
- Applied by setting `pgconn.Config.TLSConfig` and `mysql.Config.TLS`, with no
  query-string editing. An `sslmode` inside `connection_string` still works as a
  vendor escape hatch, and the block wins when both are present.
- A `postgres-tls` service in `docker-compose.dev.yml` with a checked-in
  self-signed certificate, alongside the plaintext service.
- A `tls` block on SQLite is a validation error. Existing configs connect with
  driver defaults and print no new warning.

## Verification

`tls_acceptance_test.go` proves `verify-full` succeeds with the fixture CA,
fails with the wrong CA on a certificate-verification error, fails on a hostname
mismatch, and that `require` succeeds against a self-signed server.
