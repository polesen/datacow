# Read a password from the OS keychain

- **Shipped:** 2026-12-12
- **PR:** [#81](https://github.com/polesen/datacow/pull/81)

> **TL;DR** — `password_keyring: datacow/prod` reads the secret from the OS
> keychain. datacow only reads, so the item is created once by hand. A machine
> with no usable backend says so, instead of implying the password was wrong.

## Outcome

I can store a production password once in Keychain Access or `secret-tool`, and
no secret appears in YAML, an environment variable, or a file datacow reads.

## Why

The keychain is the only source that keeps the secret out of the process
environment, which every child process inherits. `zalando/go-keyring` is
cgo-free on darwin and execs `/usr/bin/security` directly.

## What shipped

- `password_keyring`, parsed as `service/account`, joins the mutually exclusive
  group with the other sources.
- Resolution order is `password_file`, then the keychain, then the helper.
- A missing item is a hard error naming `service/account`; it does not fall
  through to another source or to the prompt.
- An unavailable backend reports "keychain unavailable" and names the platform.
- `zalando/go-keyring` pinned at v0.2.8. No write call exists anywhere in the
  diff.

## Verification

`keychain_acceptance_test.go` skips with a reason when no backend is present, so
a headless runner stays green and says why.
