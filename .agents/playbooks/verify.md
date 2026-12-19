---
when: Verifying a user-visible datacow TUI change end to end.
extends:
---

# Datacow verify

Use this after the implementation and before opening a PR when the story changes
what a user sees or does in the TUI.

1. Run `scripts/verify-tui.sh`. It builds the real binary, runs it on a
   pseudo-terminal against `datacow_sample`, and writes one rendered frame per
   step to `.tmp/frames/`.
2. Read the frames, not just the exit code. Each file is the terminal screen a
   user would see, as plain text. Confirm the screens and strings named in
   [`docs/FEATURES.md`](../../docs/FEATURES.md) for the feature you changed.
3. If the change touches a flow no real-binary test covers, add or extend a
   `TestE2E_*` test and update `docs/FEATURES.md` in the same PR;
   `scripts/verify-tui.sh` runs every `TestE2E_` test.
4. Report the frame paths and the exact screens you observed in the PR's
   Verification section. "Tests pass" is not a substitute for running the app.
