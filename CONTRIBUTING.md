# Contributing to Datacow

Thanks for your interest in Datacow! Contributions are welcome — bug reports,
feature ideas, docs, and code.

> **Note on this project's origins:** Datacow is an experiment in AI-driven
> development — historically every line was produced by AI agents under human
> direction. Human-written contributions are very welcome and do not need to
> follow that constraint. PRs are reviewed normally.

## Getting started

```bash
git clone https://github.com/polesen/datacow
cd datacow
go build ./cmd
```

You need **Go 1.27+** (see `go.mod`). Check the rest of the host tooling and start
the test databases:

```bash
make doctor
docker compose -f docker-compose.dev.yml up -d
```

`make doctor` checks for the tools the repo expects and prints install hints for
anything missing. It never installs them. There is no devcontainer.

## Development workflow

1. **Fork** the repo and create a branch off `main`.
2. Make your change. Follow the conventions in [`AGENTS.md`](AGENTS.md) — it is
   the source of truth for architecture, layering, naming, and SQL-safety rules.
3. Prefer a test for any behaviour you add or fix. TDD is available through
   pstack's `tdd` skill and works well for bugs with a cheap local test, but it
   is not mandatory.
4. Run the checks below until green.
5. Open a pull request against `main` with a clear description.

Agents should start non-trivial work with pstack's `poteto-mode` and run the
[`finish` playbook](.agents/playbooks/finish.md) before opening the PR. OpenCode
is the main driver; Claude Code is supported through the same pstack setup. Work is
scoped as stories in [`plan/stories/`](plan/stories/); shipped work is recorded in
[`docs/HISTORY.md`](docs/HISTORY.md).

## Before you open a PR

```bash
make doctor
make fmt
go build ./...
make lint
make staticcheck
make test
make test-race
```

CI runs the same checks against PostgreSQL and MySQL. PRs from forks run CI
without access to repository secrets — that is expected and safe.

## Ground rules

- **SQL safety is non-negotiable.** Always use parameterized queries; never
  interpolate user input, column names, or table names into SQL. Dynamic
  identifiers must be validated against the known schema. See the "SQL Security"
  section of `AGENTS.md`.
- **No business logic in the TUI or API layers** — it belongs in `internal/core`.
- **New user-visible TUI actions need a keybinding and a help entry.**
- Keep commits focused and write descriptive commit messages.

## Releasing (maintainers)

Releases are cut by pushing a semver tag — everything else is automated. Cut
the tag with the release script, never by hand:

```bash
scripts/release.sh patch --dry-run
scripts/release.sh patch
```

The argument is a bump kind — `patch` for fixes, `minor` for features, `major`
for breaking changes — or an explicit version such as `0.3.0-rc1` for a
prerelease. No file edits are needed: every version surface (the binary version
through `scripts/version.sh` and the Makefile ldflags, the tarball name, the
Homebrew formula, and the README badge) derives from the tag. The
[release playbook](.agents/playbooks/release.md) has the full steps, including
the preflight refusals the script enforces.

On a `v*` tag, the [release workflow](.github/workflows/release.yml) automatically:

1. Builds a reproducible source tarball and attests its SLSA build provenance.
2. Publishes a GitHub Release with auto-generated notes.
3. **For stable tags only** — regenerates the Homebrew formula and pushes it to
   [`polesen/homebrew-tap`](https://github.com/polesen/homebrew-tap), so
   `brew install polesen/tap/datacow` picks up the new version.

Prereleases (e.g. `v0.2.0-rc1`) publish a Release but **skip** the tap bump, so
they never reach `brew` users — handy for a dry run.

Notes:

- The formula is rendered by [`scripts/gen-formula.sh`](scripts/gen-formula.sh).
  To change how datacow is packaged, edit that script — never hand-edit the tap,
  which is overwritten on every release.
- The tap push needs the `HOMEBREW_TAP_GITHUB_TOKEN` secret (a fine-grained PAT
  with `Contents: write` on the tap). If it expires, the Release still publishes
  but the "Update Homebrew tap" step fails — rotate the PAT and re-run that job.
- Verify a release end to end:

  ```bash
  brew install polesen/tap/datacow && datacow --version
  gh attestation verify datacow-<version>.tar.gz --repo polesen/datacow
  ```

## Reporting bugs / requesting features

Use the issue templates. For anything security-related, **do not open a public
issue** — see [`SECURITY.md`](SECURITY.md).

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE).
