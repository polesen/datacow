# See why a connection uses the credential it does

- **Shipped:** 2026-12-12
- **PR:** [#86](https://github.com/polesen/datacow/pull/86)

> **TL;DR** — `datacow config check` reports the driver, address, database,
> user, credential source and TLS mode for each datasource, `--connect` pings,
> and `--debug-log` records each credential decision with no value. A reference
> page explains every key.

## Outcome

I can run one command and see which credential source, TLS mode and identity
datacow will use for each datasource, and read one page that explains every key.

## Why

After the credential work, error messages covered the configured-but-missing
case, but a successful resolution was invisible. Debugging "why is it connecting
as the wrong user" meant reading `internal/core/db`, and the README was an
example with no precedence table or TLS mapping.

## What shipped

- `docs/CONFIGURATION.md` documents file locations, every datasource key, the
  credential precedence table, keychain commands for macOS and Linux, the TLS
  block and its vendor mapping, troubleshooting, and the diagnostics commands.
- `datacow config check` prints the per-datasource report and exits non-zero
  when a configured source is missing. `--connect` pings and reports inline.
- `--debug-log FILE` appends one line per credential decision and TLS mode, mode
  `0600`, never a value, wired for both the TUI and CLI connect paths.
- `db.Inspect` is the shared resolver view, so the report and the real
  connection use one precedence implementation.

## Verification

Tests assert the report never contains a secret for any source, that a missing
source fails the command and names the source, that the trace names the source
without the value, and that inspection is correct per driver.
