# Parameterize saved SQL datasets with named variables

- **slug:** `query-variables` · **branch:** `story/query-variables` · **depends on:** none
- **size:** L (split across two implementation slices, one PR)
- **touches:** core | tui | cli | docs

> **TL;DR** — A saved `sql:` dataset can reference named variables (`:year`) that
> are bound as real SQL parameters at execution, with optional YAML defaults. The
> CLI accepts `--param name=value` and prompts for anything still missing on a
> terminal; the TUI prompts for missing values when the query is opened. Defaults
> are used automatically when no value is supplied.

## Outcome

A user can write `WHERE year = :year` in a saved query, give `year` a default of
`2026` in the config, and run it from the CLI or TUI — overriding the default
with `--param year=2025` or an interactive prompt — and every backend binds the
value as a parameter, never as SQL text.

## Why

Saved queries today are frozen. The only way to vary them is to edit the SQL, so
a "last year's orders" report has to be rewritten each year. Named variables with
defaults make one dataset answer many questions, and binding them as parameters
keeps the hard SQL-injection guarantee intact (the query author fixes the
structure; only values vary).

## In scope

- `:name` variables in `sql:` datasets, bound as parameters on PostgreSQL, MySQL,
  and SQLite (and any future driver via the existing `Placeholder(n)` method).
- `variables:` block in the dataset config, each with a `name` and optional
  `default`.
- CLI: `--param name=value` (repeatable) on `query` and `export`; interactive
  prompt for variables with no default and no value, only on a terminal.
- TUI: prompt for missing variables when a `sql:` dataset is opened.
- Defaults applied automatically when no value is supplied.

## Out of scope / What NOT to change

- No new SQL text interpolation anywhere — values are always bound parameters.
- No variables on `table:` datasets or perspectives (validation rejects it).
- No editing variables/overriding a default *after* a dataset is already open in
  the TUI (re-open the dataset to change a value). The SQL editor is unchanged.
- No positional (`$1`/`?`) or template (`{{ … }}`) syntax.
- No type inference or coercion of variable values; defaults carry their YAML
  type (write `2026`, not `"2026"`, for a numeric column), CLI/TUI values are
  strings — the same semantics the existing `--filter` already has.
- No variable support in the `schema`/`datasets describe` catalog output beyond
  what falls out of the executor change.
- No new global keybinding/help entry — the variable prompt is a gate before
  opening a dataset, not a key-triggered action.

## Acceptance criteria

- A config `sql:` dataset with `:plan` and a `variables: [{name: plan, default: free}]`
  runs with the default when no value is given, on SQLite, PostgreSQL, and MySQL.
- `datacow query orgs_by_plan --param plan=paid` returns only the matching rows;
  the value is a bound parameter (an injection-shaped `--param` value matches
  nothing and errors nowhere).
- `datacow query orgs_by_plan` with no `--param` and no default prompts on a
  terminal and errors with a clear message naming the variable when piped or
  `--no-ask` is set.
- Opening a `sql:` dataset with any `:name` variable in the TUI shows the prompt
  before the first query, with declared defaults prefilled and editable so they
  can be overridden; Enter proceeds with the entered values, Esc returns to the
  table list. Accepting an unedited default keeps its declared YAML type.
- A variable default written as a YAML scalar (`2026`, `true`) binds with that
  type; `default: "2026"` binds as text.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.

---

## Design (contract for implementers)

### Placeholder syntax — `:name`

`WHERE year = :year` references variable `year`. The scanner replaces each
reference with the driver's `Placeholder(n)` (`$1` for Postgres, `?` for
MySQL/SQLite) and appends the value to the argument list, so values are always
bound parameters. The scanner is a pure byte-level state machine over the SQL
with states: normal, single-quoted string, double-quoted identifier, `--` line
comment, `/* */` block comment. It must skip:

- `::` (Postgres cast) — not a variable;
- `:name` inside a `'…'` string, `"…"` identifier, or either comment form;
- `''` and `\x` escapes inside a single-quoted string;
- a `:` followed by anything that is not `[a-zA-Z_]` — a variable name is
  `[a-zA-Z_][a-zA-Z0-9_]*`.

A name referenced more than once gets a placeholder and the same value each time.
A referenced name with no value and no default is an error naming it.

### Config (`internal/core/config/config.go`)

```go
type DatasetConfig struct {
    Name       string
    Datasource string
    Table      string
    SQL        string
    Variables  []VariableConfig `yaml:"variables,omitempty"`
    Perspectives []PerspectiveConfig
}
type VariableConfig struct {
    Name    string `yaml:"name"`
    Default any    `yaml:"default,omitempty"`
}
```

`Load` validates: variables only on `sql:` datasets; non-empty name matching the
identifier shape; no duplicate names.

### Dataset (`internal/core/dataset`)

```go
type Dataset struct {
    Name, Table, SQL string
    Kind      Kind
    ParentTable string
    Preset    *QueryOptionsPreset
    Variables []Variable     // declared defaults, in order
    Params    map[string]any // runtime values (name → value); nil = none
}
type Variable struct {
    Name    string
    Default any
}
```

New `variables.go` with `substituteVariables(sql, vars, params, placeholder)`,
`func (ds Dataset) UnboundVariables() ([]Variable, error)`, and
`func (ds Dataset) QueryVariables() []Variable`, plus
`variablesFromConfig([]config.VariableConfig) []Variable`.

`Resolver.Resolve` and `Lookup` carry `Variables` from config onto SQL datasets
(the two `Dataset{...}` literals that already set `SQL`).

### Executor (`internal/core/dataset/executor.go`)

Replace `fromClause(ds) string` with `from(ds) (string, []any, error)` that
returns the table (no args) or the substituted subquery plus its args. `Query`
and `Count` number filter placeholders from `len(varArgs)+1` and append
`varArgs` before filter/limit/offset args. `Columns` substitutes the SQL for its
schema probe and passes the args to `QueryColumnNames`/`Query`. `DistinctValues`
uses `from`. All entry-point signatures stay the same because `Params` lives on
`Dataset`.

### CLI (`cmd/query.go`, `cmd/cli.go`, `cmd/prompt.go`)

`--param name=value` (StringArray) on `addQueryFlags`. After `Lookup`, set
`ds.Params` from parsed `--param`, then for each `ds.UnboundVariables()` either
prompt on the TTY (reuse `openTTY`; echo on) or fail with a usage error listing
the missing names when not a terminal or `--no-ask`.

### TUI (`internal/tui/app.go`, `internal/tui/views/*`)

At the two dataset-open sites (Enter/Right and `GotoSelectedMsg`), when the
dataset is `KindDataset` and `QueryVariables()` is non-empty, open a full-screen
variable prompt overlay (mirror the save-perspective overlay: one `textinput`
per variable, Enter confirms, Esc cancels). `QueryVariables()` returns every
referenced variable seeded with its current value (Params, else declared
default), so declared defaults open prefilled and editable. On confirm, set
`ds.Params` from the prompt: an unedited prefilled field yields its declared
default with its original YAML type, an edited field yields the entered string.
The app composes the prompt into the content area, so its cursor offset includes
the header row (covered by `internal/tui/app_cursor_test.go`).
