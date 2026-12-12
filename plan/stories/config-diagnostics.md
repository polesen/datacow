# See why a connection uses the credential it does

- **slug:** `config-diagnostics` · **branch:** `story/config-diagnostics` · **depends on:** none
- **size:** M (one session)
- **touches:** core, docs, infra

> **TL;DR** — The README explains the common config path but there is no reference
> page and no way to see which credential source actually won. A user whose
> connection succeeds as the wrong account has to read the code. This adds a user
> reference, a `datacow config check` report, and an opt-in debug log, none of
> which print a secret.

## Outcome

I can run one command and see which credential source, TLS mode, and identity
datacow will use for each datasource, and read one page that explains every key.

## Why

After the credential work, the error messages cover the configured-but-missing
case, but a successful resolution is invisible. The README is an example, not a
reference: it has no precedence table, no TLS mapping, and no keychain commands.
Debugging "why is it connecting as the wrong user" currently means reading
`internal/core/db`.

## In scope

- `docs/CONFIGURATION.md`: file locations, every datasource key, the credential
  precedence table, keychain commands for macOS and Linux, the TLS block and its
  vendor mapping, troubleshooting, and the diagnostics commands.
- `datacow config check`: driver, address, database, user, credential source by
  name, and TLS mode per datasource. `--connect` pings and reports the result.
  Exit non-zero when a configured source is missing or a connection fails.
- `--debug-log FILE`: append one line per credential decision and the TLS mode,
  mode `0600`, never a value. Wired for the TUI and the CLI connect paths.
- `db.Inspect` as the shared resolver view, so the report and the real connection
  use the same precedence.
- Tests: the report never contains a secret, a missing source fails the check, the
  trace names the source without the value, and per-driver inspection.

## Out of scope / What NOT to change

- No diagnostics screen in the TUI. The report is a command, and a live pane would
  need its own scrolling and redaction story.
- No credentials in the query log. It records SQL and arguments, not connection
  material.
- No global `--verbose` to stderr. In the TUI it would corrupt the screen; the file
  and the report are the surfaces.
- No keychain writes. The keychain stays read-only.
- Do not print a password, a file's contents, or a helper's stdout anywhere.

## Acceptance criteria

- `datacow config check` lists every configured datasource with its driver,
  address, database, user, credential source, and TLS mode.
- The report and the debug log never contain a password, whether the password is
  in the DSN, an environment variable, a file, the keychain, or a helper.
- A configured source that is missing makes the command exit non-zero and names
  the source.
- `--connect` reports a ping failure inline and exits non-zero.
- `--debug-log` creates a `0600` file, appends across runs, and names only the
  source and TLS mode.
- The README links to the reference page, and the reference matches the keys and
  rules the code enforces.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
