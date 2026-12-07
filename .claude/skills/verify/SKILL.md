---
name: verify
description: Run datacow's real-binary TUI smoke test and report the evidence
---

Run `scripts/verify-tui.sh` from the repo root. It builds the real binary,
runs it on a pseudo-terminal against `datacow_sample`, and writes one rendered
frame per step to `.tmp/frames/`.

Then read the frames. Each file is the terminal screen a user would see, as
plain text. Confirm the screens and strings in `docs/FEATURES.md` for the
feature you changed. If the change touches a flow the smoke test does not cover,
add a step to `TestE2E_SmokeFlow` and update `docs/FEATURES.md` in the same
change.

Report the frame paths and the exact screens you observed. A passing unit test
is not a substitute for running the app.
