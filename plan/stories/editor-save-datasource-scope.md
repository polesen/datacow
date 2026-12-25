# Editing a dataset saves to the file for the datasource you opened it on

- **slug:** `editor-save-datasource-scope` · **branch:** `story/editor-save-datasource-scope` · **depends on:** per-datasource `queries_dir` (PR #139, merged)
- **size:** M — one session. The shape is decided below; the work is threading
  one field through three layers and updating the tests that pin the save path.
- **touches:** core | tui | docs

> **TL;DR** — Since PR #139, two datasources can each have a `report.sql` in
> their own `queries_dir`, and each only lists its own. But pressing `E` on
> either one in the TUI now fails, because the save path finds datasets by
> name alone and refuses to guess. This story makes the save follow the
> datasource the dataset was opened on, so editing works again and can never
> overwrite the other datasource's file.

## Outcome

Open `report` on staging, press `E`, edit, and save: staging's `report.sql`
changes and prod's file is untouched. The same in reverse.

## Why

PR #139 made same-stem datasets on different datasources legitimate and
visible in the right places, but left the TUI editor save name-only.
`config.UpdateDatasetSQL` now returns an ambiguity error for same-name
entries that write to different targets, so neither file can be edited from
the TUI at all. Editing a file-backed dataset with `E` is a shipped promise
(000052), so the feature is half-finished until the save knows which
datasource the dataset belongs to. The safety property must not regress:
an edit opened on one datasource must never land in another's file.

## In scope

- `dataset.Dataset` gains a field carrying the config scope of the entry it
  came from (the datasource name, `""` for unscoped config entries and for
  auto-discovered tables). `Resolver.Resolve` and `dataset.Lookup`
  (`scopedEntries`) populate it from `DatasetConfig.Datasource` when they
  build config-derived entries.
- `SQLEditorModel` captures that scope when constructed from the dataset
  (`NewSQLEditorModel` already receives the whole `dataset.Dataset`; the
  `OpenSQLEditorMsg` path in `app.go` needs no new plumbing if the field
  rides along). Trace how the row browser's dataset is built before assuming
  no app change is needed.
- `config.UpdateDatasetSQL` becomes scope-aware. Resolution rule when
  several same-name SQL-bearing entries exist: an entry whose `Datasource`
  exactly matches the editor's scope wins; otherwise an unscoped entry
  matches; otherwise nothing matches and the save errors without writing.
  If the winning tier still holds entries writing to different targets,
  keep the current ambiguity error and write nothing.
- Migrate the signature and every caller/test in the same change. There is
  one production caller (the editor's `confirm`) plus config tests. Do not
  keep a name-only wrapper around the new logic.
- Tests at the behaviour level:
  - config: same-name scoped `query_file` entries on two datasources save
    to the matching file in both directions (update the existing
    `TestUpdateDatasetSQL_AmbiguousPerDatasourceWritesNeither` case into
    scoped success cases, and keep an ambiguity case for duplicate
    same-scope entries with different targets);
  - config: inline-SQL same-name entries scoped per datasource edit only
    the matching YAML entry;
  - config: unscoped `query_file` and discovered datasets still save from
    any scope (existing tests, updated to the new signature);
  - tui: an editor built from a `Dataset` scoped to staging saves through
    its confirm path to staging's file, prod's file unchanged. Drive the
    editor model, do not only call the config helper.
- `docs/FEATURES.md` file-backed datasets row and the save paragraph in
  `docs/CONFIGURATION.md` gain a clause that the save follows the
  datasource the dataset was opened on.

## Out of scope / What NOT to change

- No config format or YAML changes. Discovery, the overlap skip rule, and
  per-datasource scoping from PR #139 are frozen.
- No CLI, API, or MCP behaviour changes. `Lookup` and `Resolve` return the
  same datasets as today; the new field is additive information.
- No editor UX changes: no new keys, no disambiguation prompt, no rename
  flow. `E`, confirm, cancel, and the `DatasetSQLSavedMsg` reload behave as
  they do today.
- Do not weaken the ambiguity guard into first-match-wins. When scope
  cannot identify exactly one target, failing the save is correct.
- No changes to `AppendPerspective` matching, which already takes a
  datasource.

## Acceptance criteria

- Two datasources, `prod` and `staging`, each with a `queries_dir`
  containing `report.sql` with different SQL. Opening `report` on staging
  in the TUI, editing, and saving updates staging's file only; prod's file
  is byte-identical afterwards. Repeating from prod updates prod's file
  only. The config order must not matter (test with staging second).
- Two inline-SQL datasets named `report`, scoped to `prod` and `staging`
  with different SQL: editing on prod changes only prod's entry in the
  YAML; staging's SQL is unchanged on disk.
- An unscoped `query_file` dataset opened on either datasource still saves
  back to its file, and a top-level `queries_dir` discovered dataset still
  saves from any datasource.
- A config with two entries of the same name and the same scope pointing
  at different files still fails the save with an error, and neither file
  changes.
- After a successful save the row browser reloads with the new SQL and the
  dataset list still shows each datasource's own datasets.
- `scripts/verify-tui.sh` passes (this changes TUI behaviour) and the
  relevant `TestAC_*` editor test is added or updated.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
