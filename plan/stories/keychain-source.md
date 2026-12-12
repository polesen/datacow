# Read a password from the OS keychain

- **slug:** `keychain-source` · **branch:** `story/keychain-source` · **depends on:** `credential-sources` (merged)
- **size:** S (one session)
- **touches:** core, docs

> **TL;DR** — `password_keyring: datacow/prod` tells datacow to read the secret from
> the OS keychain instead of a file or a variable. datacow only reads and never
> writes, so the item is created once by hand. On a platform or machine with no
> usable keychain the connection fails with "keychain unavailable" rather than
> pretending the password was wrong.

## Outcome

I can store a production password once in Keychain Access or `secret-tool`, and no
secret appears in YAML, an environment variable, or a file datacow reads.

## Why

Measured in [credential handling](../../docs/design/credential-handling.md), spike 9.
macOS `/usr/bin/security` round-trips a generic password in about 20 ms, and
`zalando/go-keyring` on darwin execs exactly that binary with no cgo. The keychain is
also the only source that keeps the secret out of the process environment, which is
inherited by every child process.

## In scope

- Add `zalando/go-keyring` at a pinned version. It is cgo-free on darwin and covers
  Linux and Windows.
- `DatasourceConfig` gains `password_keyring`, parsed as `service/account`, and it
  joins the mutually-exclusive group with `password_env`, `password_file`, and
  `credential_helper`.
- The resolver looks up the item at the point in the precedence table the design doc
  gives: after `password_file`, before the helper.
- A configured item that does not exist fails the connection with an error naming
  `service/account`, per the hard-error decision.
- A missing or unusable backend (no `secret-tool`, headless Linux, no session) is
  reported as "keychain unavailable" with the platform named, not as a missing item.
- README states the keychain is best-effort on macOS, Linux, and Windows, and that
  only macOS is covered by tests here.
- Tests use a fixed test item and skip with `t.Skip` when the backend is unavailable,
  so a headless runner stays green and says why.

## Out of scope / What NOT to change

- No writes. No create, update, or delete calls on any keychain API. A `--remember`
  story can add them later.
- No listing or enumerating keychain items.
- No retry when the keychain is locked. Report it and stop.
- Do not fall through to another source when a keychain item is configured but
  missing.
- Do not change the resolver's signature. This story adds one branch.

## Acceptance criteria

- `password_keyring: datacow/test-db` connects against the seeded Postgres when the
  item exists.
- A missing item fails with an error naming `datacow/test-db` and does not fall
  through to `password_env` or the prompt.
- On a machine with no usable backend, the error says the keychain is unavailable
  and names the platform, and the message does not suggest the password was wrong.
- No keychain write call appears anywhere in the diff.
- The test suite passes on a runner without a keychain by skipping the keychain
  cases with a reason.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
