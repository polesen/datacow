# Keep large custom queries in .sql files, not YAML

- **slug:** `query-file-datasets` · **branch:** `story/query-file-datasets` · **depends on:** none
- **size:** M — this fits **one session**
- **touches:** core | docs

> **TL;DR** — A dataset can point at a .sql file instead of carrying SQL inline in YAML, and a directory setting can turn every .sql file in a folder into a dataset. Large saved queries stay readable, diffable, and editable in a plain text editor. The TUI editor saves back to the file for file-backed datasets.

## Outcome

A user with a large custom query keeps it in a .sql file in their project and references it from datacow.yaml, or drops a folder of .sql files into a directory datacow watches.

## Why

Inline YAML is the wrong place for a long query. It escapes poorly, diffs badly, and fights indentation. A .sql file edits, reviews, and versions like any other source file. Discovery covers the common shape where a project already keeps one query per file, so naming each one in YAML is busywork.

## In scope

- `query_file:` per dataset. The file loads at config load and its content becomes the dataset SQL. Relative paths resolve against the config file's directory. A leading `~` expands to the home directory.
- `queries_dir:` at the top level. Every `.sql` file in the directory becomes a dataset named after the file stem, in sorted order. Dotfiles, non-`.sql` names, and subdirectories are skipped. Discovered datasets are unscoped.
- An explicit dataset wins over a discovered file with the same stem.
- Saving config never writes discovered datasets to YAML and never inlines file SQL into YAML. Editing a file-backed dataset in the TUI writes the .sql file.
- Dataset SQL wrapped as a subquery tolerates a trailing terminator followed by comments, and a trailing line comment cannot swallow the wrapper's closing paren.
- `:name` variables work on file-backed datasets exactly as on inline SQL. Perspectives stay table-only.

## Out of scope / What NOT to change

- No recursive directory walking, no subdirectory-per-datasource scoping, no frontmatter or sidecar metadata for discovered files.
- No SQL fragment includes, templating, or placeholder linting. One query per file, because datacow wraps the SQL as a subquery.
- No comment-only file detection beyond empty-after-trim, no file watching or live reload.
- No TUI changes. The existing editor save path routes through the config layer.
- No resolver or lookup changes. Hydrated SQL is indistinguishable from inline SQL downstream.
- No strict YAML decoding.

## Acceptance criteria

- A dataset with `query_file:` runs the file's SQL, resolved against the config file's directory, with `~` expansion.
- A missing or empty-after-trim query file fails the config load with an error naming the dataset.
- Setting more than one of `table`, `sql`, `query_file` is a config error naming `query_file`.
- `queries_dir:` adds one unscoped dataset per `.sql` file, named by stem, sorted, skipping dotfiles and other names. A missing directory is a load error naming `queries_dir`.
- An explicit dataset shadows a discovered file with the same stem.
- Saving config writes only explicit datasets, keeps `query_file:` as a reference, and never inlines file SQL.
- Editing a file-backed or discovered dataset saves the new SQL to its .sql file and leaves YAML unchanged.
- Variables are allowed on `query_file` datasets and rejected on table datasets, as before.
- A trailing terminator followed by a line or block comment still runs. Two statements still fail at the database.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
