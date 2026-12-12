# TLS settings in the datasource config

- **slug:** `tls-config` · **branch:** `story/tls-config` · **depends on:** none (can run before or after `credential-sources`)
- **size:** M (one session)
- **touches:** core, infra, docs

> **TL;DR** — A datasource can say how to encrypt its connection with one small
> block that maps to both vendors, instead of an `sslmode` buried in a query string.
> Postgres today defaults to opportunistic TLS that does not verify the certificate
> and silently falls back to plaintext; MySQL defaults to plaintext. The block makes
> that fixable without breaking local development.

## Outcome

I can require and verify an encrypted connection from the config file, and I can see
when a connection is unencrypted.

## Why

Source-verified in [credential handling](../../docs/design/credential-handling.md), spike 12.
pgx's default `prefer` sets `InsecureSkipVerify` and falls back to plaintext;
`go-sql-driver` defaults to no TLS at all. A read-only browser shipping a
password-bearing DSN over an unverified channel is the threat this closes.

## In scope

- `tls:` block per datasource with `mode`, `root_cert`, `client_cert`,
  `client_key`, `server_name`, mapped per the table in the design doc.
- Neutral modes: `disable`, `require`, `verify-full`.
- Apply by setting the parsed config fields (`pgconn.Config.TLSConfig`,
  `mysql.Config.TLS`). No query-string editing.
- A TLS-enabled Postgres service in `docker-compose.dev.yml` with a checked-in
  self-signed certificate, so the paths are testable. Keep the existing plaintext
  service for the rest of the suite.
- Tests: `verify-full` succeeds against the fixture with its CA, fails with the
  wrong CA, fails on hostname mismatch, and `require` succeeds with an untrusted
  cert.

## Out of scope / What NOT to change

- No certificate generation or management UI.
- No `verify-ca` in the neutral mode set. Postgres supports it natively; MySQL has
  no clean Go equivalent and two modes cover the real cases.
- Do not change defaults for existing configs. Adding a `tls` block is the only
  behavior change, and datacow prints no warning about the default.
- Do not add `sslmode` handling inside `connection_string`. It keeps working as a
  vendor escape hatch, but the `tls` block wins when both are present.

## Acceptance criteria

- A datasource with `mode: verify-full` and the fixture CA connects and reports an
  encrypted session.
- The same datasource with the wrong CA fails with an error naming certificate
  verification, not a generic connection failure.
- `mode: require` connects to a server with a self-signed certificate.
- A `postgres://` datasource on a non-loopback host with no `tls` block connects
  with driver defaults and produces no new output or warning.
- A `tls` block on SQLite is a validation error.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
