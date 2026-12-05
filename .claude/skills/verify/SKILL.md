---
name: verify
description: Run datacow's real-binary TUI smoke test and report the evidence
---

Run `scripts/verify-tui.sh` from the repo root. It builds the real binary,
connects to `datacow_sample`, drives the TUI through the smoke flow, and writes a
log under `.tmp/verify-tui/`.

Then read the log. Confirm the screens and strings in `docs/FEATURES.md` for the
feature you changed. If the change touches a flow the script does not cover,
extend `scripts/verify-tui.exp` and `docs/FEATURES.md` in the same change.

Report the log path and the exact screens/strings you observed. A passing unit
test is not a substitute for running the app.
