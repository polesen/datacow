# No datasource password reaches the screen, an error, or a readable file

- **Shipped:** 2026-12-12
- **PR:** [#79](https://github.com/polesen/datacow/pull/79)

> **TL;DR** — One redaction function covers every DSN shape datacow accepts, and
> the config file is written `0600`. The status bar, the connect error, and
> `datacow config check` all pass through it.

## Outcome

A password in a connection string never reaches the screen, an error message, or
a file other users can read.

## Why

Three measured leaks: the status-bar label for a native MySQL DSN, the error
from a malformed `mysql://` DSN, and `config.Save`, which rewrote the file `0644`
whenever a perspective or a dataset SQL was saved. This had to land before any
new credential source, because every source adds a place a secret can be
rendered.

## What shipped

- `db.RedactDSN` handles URL forms, native MySQL DSNs, bare paths, and garbage
  input, replacing the password with a fixed marker.
- `parseConnLabel` uses it, including the branch that previously returned the
  raw string.
- The `Connect` error wrapping uses it, so a `url.Parse` failure no longer
  echoes the password.
- `config.Save` writes `0600` and tightens an existing looser file.
- `inspect` redacts too, which is what made `config check` safe later.

## Verification

`redact_test.go` sweeps DSN shapes with a unique marker in the password and
asserts no output path contains it. A config-mode test proves `0600` survives
`AppendPerspective` and `UpdateDatasetSQL` under umask `022`.
