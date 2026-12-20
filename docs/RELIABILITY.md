# Reliability checklist

Read this before opening a PR. Match the diff to the triggers below and run the
checks that apply, usually 3–10 of them. Record the command and the decisive
output in the PR's Verification section. A check you deliberately skip keeps a
one-line `skip: <reason>`.

Each row cites the story or incident that motivated it. Add a row only after a
real miss: it needs a trigger visible in a diff and a check that would have
caught it. Remove rows whose bug class can no longer happen.

## How to use

```bash
git diff --name-only origin/main...HEAD
```

1. Select the rows whose trigger matches the changed paths or behaviour.
2. Run the check. Quote the command and the result, not just "verified".
3. If a check reveals a real miss, fix it and encode the rule in
   `internal/architecture`, a lint, or a test. Use pstack's `correct` skill;
   update prose here last.

## Checklist

| # | Trigger | Check | Source |
|---|---|---|---|
| 1 | `internal/core/db/connect.go`, DSN parsing, a new driver | Postgres, MySQL and SQLite DSNs, `sslmode`, special characters in the password, IPv6, a missing SQLite file, in-memory rejection, the read-only session setting, context cancellation, `Ping`, `Close`, and readable errors | 000002, 000018, 000035 |
| 2 | `internal/core/db/*.go` `Query` / `Describe` / `ForeignKeys` / `Indexes` | `NULL`, `[]byte`, `time.Time`, numeric and duplicate-column values, empty result, `rows.Err`, every driver | 000002, 000013 |
| 3 | `internal/core/dataset/executor.go`, `QueryOptions` | Filter values are parameters, identifiers are whitelisted, operators are the closed set, page/page-size defaults, offset/limit arithmetic, `SkipCount`/`OnlyCount`, count/data concurrency | 000003, 000026, 000031 |
| 4 | `internal/core/schema` | Cache refresh, zero tables, permission denied, views, FK/index errors, driver differences, virtual tables | 000012, 000015, 000035 |
| 5 | `internal/core/config` | Atomic save, missing file, unknown fields, invalid dataset, YAML round-trip, zero-config fallback, `UpdateDatasetSQL`, `AppendPerspective` idempotency | 000010, 000030, 000032 |
| 6 | `internal/core/export` | CSV quoting/round-trip, formula-like prefixes (`=`, `+`, `-`, `@`) — decide whether to preserve or neutralise them and assert the choice, Excel cell limits, `nil`/`[]byte`, cancellation, partial file on error, more than 500 rows | 000007, 000013, 000017 |
| 7 | `internal/core/dataset/resolver.go` | Table/view discovery, YAML dataset names, duplicate names, SQL vs table, perspectives, multi-datasource, no tables | 000003, 000010, 000011, 000030 |
| 8 | `cmd/main.go` and flags | `--connection-string` precedence, single datasource auto-connect, no datasource error, `--config`, missing config, `--version`, error text | 000001, 000010 |
| 9 | `internal/tui/keys/keys.go` or key handling in `app.go` | Every action has a binding, an `Update` path, and a help entry; no hardcoded keys; filter input captures keys; global keys blocked while typing; shift+tab; maximize; focus; resize | 000004, 000019, 000024, 000028 |
| 10 | `internal/tui/views` rendering | Zero/negative width, 80×24 and 120×40, wide/unicode characters, zero rows, error state, pagination labels, persistent state in the pill bar, transient state in the status line | 000006, 000023, 000025 |
| 11 | `internal/tui/views/rowbrowser.go` FK and pagination | Forward/reverse FK, no FK, self-referential, composite keys, missing referenced table, back navigation, page size, first/last, empty table | 000008, 000026, 000027, 000033 |
| 12 | Cell viewer and save-to-file | Long/binary values, empty cell, cancel, save path, file permissions | 000013, 000017 |
| 13 | SQL editor and dataset config | Bad SQL error, save to config, completions, cancel, no mutation of other datasets | 000032 |
| 14 | Multi-datasource picker | Multiple datasources, connection error, switch, dataset reload, active label | 000011 |
| 15 | `.github/workflows` | actionlint, least privilege, pinned actions, no secrets in logs, Postgres/MySQL services (SQLite needs none), race step | CI and release workflow |
| 16 | `go.mod` / `go.sum` | `go mod tidy`, a line in the PR justifying any new dependency, license/vulnerability check, no hand edits to `go.sum` | supply chain |
| 17 | `opencode.jsonc`, `.claude/settings.json` | Deny rules still cover secrets, `go.sum`, force-push, `main`, and `gh pr merge`; no overmatching; `make doctor` passes | setup migration |
| 18 | User-facing docs, README, `--help`, error messages | README carries no keybinding table (the in-app `?` reference from `keys.go` is the source), `docs/FEATURES.md` is current, no stale `make preflight` or `/done` commands | setup migration |
| 19 | `internal/architecture` rules | New package/layer, DB import in TUI/API, raw SQL, `fmt.Sprintf` SQL; `go test ./internal/architecture` passes | 000016, 000018 |

## Related gates

- `make test` runs the architecture and property tests.
- `scripts/verify-tui.sh` runs the real-binary TUI smoke test and writes a
  rendered frame per step to `.tmp/frames/`.
- `sql-security-reviewer` is the independent SQL-injection pass.
- `docs/FEATURES.md` is the user-visible map used by the verify skill.
