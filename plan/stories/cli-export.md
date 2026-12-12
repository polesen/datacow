# Export a dataset to a file from the headless CLI

- **slug:** `cli-export` · **branch:** `story/cli-export` · **depends on:** `cli-query` (merged into this branch)
- **size:** M
- **touches:** core, docs

> **TL;DR** — `datacow export <dataset> --to <path>` writes csv, tsv, xlsx, json,
> jsonl, or a table to a file, choosing the format from `-o` or the extension.
> This PR adds `query --export` and the `export` verb, sharing one writer and one
> flag parser. Files are written atomically, so a failed, cancelled, or
> concurrent export never leaves a mixed or truncated destination.

## Outcome

A script can pull a dataset out of datacow into a file in any output format
without the TUI, and the CSV matches what the TUI's `e` export produces.

## Why

The TUI already exports CSV and Excel, but the headless CLI could only print to
stdout. A separate `export` verb makes the destination explicit and gives scripts
a noun-verb surface that matches `query` and `datasets list`. Reusing the
exporter, `dataset.Stream`, and one atomic-write helper keeps quoting, value
formatting, pagination, and failure behavior in one place.

## In scope

- `datacow export [<dataset>] --to <path>` with the same flags as `query`:
  `--filter`, `--sort`, `--columns`, `--limit`, `--datasource`, `--dataset`,
  `-o`.
- Dataset precedence is `query`'s: positional, then `--dataset`, then
  `DATACOW_DATASET`. No dataset, or a positional plus `--dataset`, is usage 2.
- `--to` is required; missing or empty is usage 2.
- Every output format: table, json, jsonl, csv, tsv, xlsx. The format comes from
  `-o` when set, otherwise the extension (`.csv`, `.tsv`, `.xlsx`, `.json`,
  `.jsonl`, `.ndjson`). An unknown extension without `-o` is usage 2.
- `query` gains `--export`; both commands share one flag parser, one format
  resolver, and one file writer. Before this PR the headless CLI only wrote to
  stdout.
- Atomic writes: a unique temp file beside the destination, renamed into place
  only on success. A failure or cancel leaves an existing file untouched; two
  overlapping exports never mix rows. No temp file survives success or failure.
- One final `exported N rows to PATH` line on stderr when stderr is a terminal;
  silent when piped. stdout stays empty.
- One CSV/TSV implementation, used by the TUI exporter and the CLI, paging
  through `dataset.Executor.Stream`.
- Byte parity between the CLI CSV and `Exporter.Export` for the same dataset and
  filters.
- `signal.NotifyContext` in `main`, so `cmd.Context()` cancels an export.

## Out of scope / What NOT to change

- Schema commands (`datasets describe`, `schema list|describe|indexes|fks|stats`);
  the next PR owns them.
- TUI keys, screens, and layout. The TUI export keeps producing the same files.
- The flat `datasets` command; the tree is `datasets list`.
- A new dependency, a new config key, or SQL built in `cmd`.
- Formula-like prefixes stay as data. CSV is written as-is, including a leading
  `=`, `+`, `-`, or `@`; neutralising them would change the value for every
  consumer to protect one.
- `docs/HISTORY.md`. The story moves there after merge.

## Acceptance criteria

- `datacow export users --to out.csv` writes the rows and prints nothing to
  stdout; `export --dataset users --to …` and `DATACOW_DATASET=users export --to
  …` do the same.
- `export users --to out.dat` exits 2 naming the formats; `export users` with no
  `--to` exits 2; `export users --dataset orders --to …` exits 2.
- `export events --to out.jsonl` writes one JSON object per line; `.json`,
  `.csv`, `.tsv`, `.xlsx`, and `-o table` cover the other formats.
- A failed export keeps an existing destination byte-for-byte and leaves no temp
  file (`TestAC_CLI13_ExportCommand/failed_export_keeps_destination`).
- Ctrl-C during an export leaves the existing destination untouched and exits
  non-zero (`TestAC_CLI05_InterruptedExportRemovesPartialFile`).
- Concurrent exports to one path each produce a complete file
  (`TestConcurrentExportFileSameDestination`,
  `TestConcurrentRenderExportSameDestination`).
- CSV from `query -o csv` is byte-identical to `Exporter.Export` for the same
  dataset and filters (`TestAC_CLI06_CSVParityWithExporter`).

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
