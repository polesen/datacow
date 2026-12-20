# Parameterize saved SQL datasets with named variables

- **Shipped:** 2026-12-19
- **PR:** [#112](https://github.com/polesen/datacow/pull/112)

> **TL;DR** — A saved `sql:` dataset can reference `:name` variables with
> optional YAML defaults. Values bind as real SQL parameters on every
> backend, through `--param` in the CLI and a prompt in the TUI when a
> dataset with variables is opened.

## Outcome

One saved query answers many questions. Changing a year or a plan name no
longer means editing the SQL in the config file.

## Why

Saved queries were frozen. The only way to vary one was to rewrite its SQL,
so a report such as "last year's orders" had to be edited every year.
Binding values as parameters keeps the injection guarantee intact. The
query author fixes the structure. Only values vary.

## What shipped

- `:name` references in `sql:` datasets, replaced by the driver placeholder
  and bound as parameters on PostgreSQL, MySQL, and SQLite. The scanner
  skips strings, quoted identifiers, comments, and Postgres `::` casts.
- A `variables:` block in the config. Each entry has a name and an optional
  default, and the default keeps its YAML type when applied unedited.
- CLI `--param name=value` on `query` and `export`. A variable with no
  value and no default prompts on a terminal and fails by name when piped
  or with `--no-ask`.
- A TUI prompt before the first query of a `sql:` dataset that references
  variables. Declared defaults are prefilled and editable. `Enter` runs the
  query and `Esc` returns to the table list.

No positional or template syntax, no variables on `table:` datasets, and no
text interpolation of any value into SQL.

## Verification

- `internal/core/dataset/variables_test.go` covers substitution, defaults,
  and injection-shaped values.
- `TestE2E_VariablesPrompt` drives the real binary through the prefilled
  prompt and checks the terminal cursor position.
- `scripts/verify-cli.sh` covers `--param` override, default, missing
  value, and injection cases against the real binary.
