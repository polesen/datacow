---
when: Verifying a user-visible datacow TUI change end to end.
extends:
---

# Datacow verify

Use this after the implementation and before opening a PR when the story changes
what a user sees or does in the TUI.

1. Run `scripts/verify-tui.sh`. It builds the real binary, connects to
   `datacow_sample`, drives the smoke flow, and writes evidence to
   `.tmp/verify-tui/<timestamp>.log`.
2. Read the evidence, not just the exit code. Confirm the screens and strings
   named in [`docs/FEATURES.md`](../../docs/FEATURES.md) for the feature you
   changed.
3. If the change touches a flow the smoke script does not cover, extend
   `scripts/verify-tui.exp` and `docs/FEATURES.md` in the same PR.
4. Report the log path and the exact screens/strings you observed in the PR's
   Verification section. "Tests pass" is not a substitute for running the app.
