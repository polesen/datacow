---
when: Finishing a datacow task, running the repo quality gates, and preparing a PR.
extends:
---

# Datacow finish

Use this after the implementation is done and before opening a PR. It runs the
gates that are specific to this repo. Pstack's **Opening a PR** playbook decides
the PR body and flow; this playbook does not.

A step you deliberately skip stays in the list with a `skip: <reason>` line.

1. Run `make doctor`. Fix anything it reports as missing before continuing.
2. Run `make fmt`. It writes gofumpt formatting over the tree.
3. Run `go build ./...`.
4. Run `make wait-for-db`. If the databases are not up, start them with
   `docker compose -f docker-compose.dev.yml up -d`.
5. Run `make test`.
6. Run `make test-race`.
7. Run `make lint`.
8. Run `make staticcheck`.
9. Layer guardrails run as part of `make test` (`internal/architecture`): DB
   access outside `internal/core`, raw SQL in the presentation layers, and SQL
   built with `fmt.Sprintf`. If you changed a rule, update that test. Otherwise
   there is no separate review step here.
10. If the diff touches SQL, get an independent SQL-injection review. Use the
    `sql-security-reviewer` agent (Claude) or the `sql-security-reviewer`
    subagent (OpenCode), passing the changed Go files. Fix any real finding.
11. Run the reliability checklist. Start with
    `git diff --name-only origin/main...HEAD`, select the matching triggers in
    [`docs/RELIABILITY.md`](../../docs/RELIABILITY.md), and run each check.
    Record the command and its result. A deliberate skip keeps a
    `skip: <reason>` line.
12. If the diff changes user-visible TUI behaviour, run
    `scripts/verify-tui.sh`. Read the frames under `.tmp/frames/` and confirm
    the screens/strings in [`docs/FEATURES.md`](../../docs/FEATURES.md). Add or
    extend a `TestE2E_*` test and update `docs/FEATURES.md` if the change
    touches a flow no real-binary test covers; `verify-tui.sh` runs every
    `TestE2E_` test, and `internal/architecture` checks each screen names one
    in `screenVerifications` or its unit test.
13. Run the acceptance tests: `make test-ac`. If the story added or changed
    user-visible behaviour, add or update the matching `TestAC_*` test. There is
    no hard count; use judgement.
14. If the story came from `plan/stories/`, compare it with what was built. Update
    it when it diverged. Land it in history within this same PR, as the last
    commit before merge: move it to `docs/history/<NNNN-slug>.md` with a
    Shipped/PR header (fill the PR number in after `gh pr create`) and append
    one line to `docs/HISTORY.md`. A shipped story never stays in
    `plan/stories/` after merge, and no agent runs after merge to move it.
15. Run pstack's **Opening a PR** playbook. Let pstack choose the PR body,
    review flow, and merge-readiness steps.
