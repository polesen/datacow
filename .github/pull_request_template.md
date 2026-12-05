## What & why

<!-- What does this PR change, and why? Link any related issue (e.g. Closes #12). -->

## How was it tested?

<!-- New/updated tests, manual steps, databases exercised (Postgres / MySQL). -->

## Checklist

- [ ] `make fmt` and `go build ./...` pass
- [ ] `make lint` and `make staticcheck` pass
- [ ] `make test` and `make test-race` pass
- [ ] Tests added/updated for behaviour changes where practical
- [ ] Follows the conventions in `AGENTS.md` (layering, SQL safety, naming)
- [ ] New user-visible TUI actions have a keybinding and a help entry
- [ ] Ran the relevant items in `docs/RELIABILITY.md`
- [ ] TUI change: ran `scripts/verify-tui.sh` and read the evidence
- [ ] Ran the finish playbook (`.agents/playbooks/finish.md`)
