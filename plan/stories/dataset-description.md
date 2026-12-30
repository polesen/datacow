# Dataset descriptions for MCP clients

- **slug:** `dataset-description` · **branch:** `story/dataset-description` · **depends on:** none
- **size:** M — fits one session with the finish gates
- **touches:** core | docs

> **TL;DR** — A datasource can already carry a `description:` the MCP server shows
> the model, but an individual dataset cannot say what it holds, and a saved SQL
> dataset cannot show its wording. This adds an authored `description:` per
> dataset, the same text from a `-- description:` preamble at the top of a SQL
> file, and a catalog comment for tables discovered without any config. The MCP
> `list_datasets` and `describe_dataset` tools carry the effective description,
> and `describe_dataset` also returns the saved SQL for SQL datasets so a client
> can reason about its variables and filters. Two judgement calls are flagged for
> the owner in the PR: exposing the SQL text at all, and the precedence when
> sources disagree.

## Outcome

An MCP client can tell what each dataset holds before querying it, whether the
dataset was declared in YAML, written as a `.sql` file, or discovered from the
database itself.

## Why

The model chooses a dataset by name and columns alone today, which fails when two
datasets look alike. The owner already knows what each dataset is for; the config
and the SQL files are where that knowledge lives, so descriptions should be
authored there once and served everywhere. Saved SQL is owner-authored text the
client was trusted with at install time; returning it in `describe_dataset` (never
in `list_datasets`, never executable through any tool) lets the client use the
dataset's own `:variables` and filters correctly instead of guessing.

## In scope

- `description:` on a dataset in `datacow.yaml`, for table, inline-SQL, and
  `query_file` datasets; carried through core as the dataset's effective
  description.
- A `-- description:` preamble at the top of SQL (inline `sql:` or a `.sql`
  file, explicit or `queries_dir`-discovered), used when no YAML description is
  set. The SQL text itself is never rewritten; the executor keeps sending the
  comments, which every supported dialect ignores.
- Catalog comments (`COMMENT ON` / MySQL table comment) as the fallback
  description whenever neither YAML nor a preamble provides one, including for
  config table datasets and perspectives. One extra column in the existing
  `ListTables` queries, no per-table round trips.
- MCP: `description` per entry in `list_datasets`; `description` and, for SQL
  datasets only, `sql` in `describe_dataset`. Works in schema-only mode for
  `list_datasets` (no probe query needed).
- Perspectives inherit their parent dataset's effective description.
- `config.schema.json` gains the new property (the drift test ties it to the
  struct), and the bundled agent skill tells the model the fields exist.

## Out of scope / What NOT to change

- No raw SQL execution path in MCP or anywhere else; `sql` in output is text
  for the model to read, never a tool input.
- No CLI or TUI surface changes in this story; the core field is there for a
  follow-up if wanted.
- No description editing UI, no length validation (matches the datasource
  `description:` today), no block-comment preamble form.
- No changes to variable substitution, the executor, or how SQL files are saved.

## Acceptance criteria

- A dataset with `description:` in YAML shows that text in MCP `list_datasets`
  and `describe_dataset`, overriding any preamble or catalog comment.
- A `.sql` file starting with `-- description:` (explicit `query_file` or
  discovered via `queries_dir`) shows that text with no YAML entry, and the
  query returns identical rows to the same SQL without the preamble — including
  a `:variable` named inside the preamble not becoming a real variable.
- A table with a catalog comment shows that comment in `list_datasets` and
  `describe_dataset` on Postgres and MySQL when nothing authored overrides it;
  SQLite reports none.
- `describe_dataset` on a SQL dataset returns its `sql` verbatim; on a table
  dataset the field is absent. Schema-only mode still lists descriptions and
  still refuses to describe a SQL dataset.
- Save/Load round-trips keep an authored description in YAML and never inline a
  file-derived description or file SQL into YAML.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
