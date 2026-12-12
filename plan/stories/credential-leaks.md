# Stop leaking datasource passwords

- **slug:** `credential-leaks` · **branch:** `story/credential-leaks` · **depends on:** none
- **size:** S (one session)
- **touches:** core, tui, docs

> **TL;DR** — Three places expose a datasource password today: the status bar for
> native MySQL DSNs, the error from a malformed `mysql://` DSN, and the config file,
> which is rewritten `0644` whenever a perspective or dataset SQL is saved. The fix
> is one redaction function and one file mode, with a test that sweeps DSN shapes.

## Outcome

A password in a connection string never reaches the screen, an error message, or a
file other users can read.

## Why

These are measured defects, not hypotheticals. See
[credential handling](../../docs/design/credential-handling.md), spikes 4, 5, and 6. They
must land before any new credential source is added, because every source increases
the number of places a secret can be rendered.

## In scope

- `db.RedactDSN(string) string` in `internal/core/db`, returning a DSN with the
  password replaced by a fixed marker. It must handle URL forms, native MySQL DSNs,
  bare paths, and garbage input.
- Use it in `parseConnLabel` (`internal/tui/app.go:1203`), including the fallback
  branch that currently returns the raw string.
- Use it in the `Connect` error wrapping (`internal/core/db/connect.go:31`) so a
  `url.Parse` failure does not echo the password.
- `config.Save` writes `0600` and tightens an existing file.
- Tests: a table over DSN shapes asserting the secret never appears; a config mode
  test at `0600` under umask `022`.

## Out of scope / What NOT to change

- No new credential sources, no YAML keys, no prompt, no TLS block. Those are
  separate stories.
- Do not change how `connection_string` is parsed or connected.
- Do not strip the username, host, or database from a label. Only the password.
- Do not add redaction to the query log. It records SQL and arguments, not DSNs,
  and argument values are the user's data, not datacow's secret.

## Acceptance criteria

- A datasource configured with `datacow:secret@tcp(127.0.0.1:3306)/app` renders a
  status label with no `secret` in it.
- A garbage connection string `bogus secret string` renders without the trailing
  text that looks like a password, or with the whole string replaced by a marker.
- `db.Connect("mysql://datacow:secret@127.0.0.1:notaport/app")` returns an error
  whose text does not contain `secret`.
- A `0600` config with a password stays `0600` after `AppendPerspective` and after
  `UpdateDatasetSQL`.
- A test enumerates every DSN form `connect.go` accepts, injects a unique marker as
  the password, and asserts no output path contains it.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
