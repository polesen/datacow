package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/polesen/datacow/internal/core/render"
)

// stderrIsTerminal is a seam for tests; the process uses the real stderr.
var stderrIsTerminal = func() bool { return term.IsTerminal(os.Stderr.Fd()) }

// exportProgressHook runs whenever an export's row count advances. Tests use
// it to interrupt an export mid-stream; the process leaves it nil.
var exportProgressHook func(int)

// addQueryFlags registers the flags query and export share.
func addQueryFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("output", "o", "", "output format: table, json, jsonl, csv, tsv, or xlsx (query default: table on a terminal, jsonl when piped; export default: from the file extension)")
	cmd.Flags().StringArray("filter", nil, "row filter: column=value, column>value, column<value, column>=value, column<=value, or 'column like value' (repeatable)")
	cmd.Flags().StringArray("sort", nil, "sort order: column or column:desc (repeatable)")
	cmd.Flags().String("columns", "", "comma-separated column names to select")
	cmd.Flags().Int("limit", 0, "maximum rows; 0 means unlimited (default: 100 on a terminal, unlimited when piped or exporting)")
	cmd.Flags().String("dataset", "", "dataset to use when no positional argument is given; combining the two is an error")
	cmd.Flags().String("progress", "auto", "progress reporting on stderr: auto (on when stderr is a terminal), on, or off; bare --progress means on")
	cmd.Flags().Lookup("progress").NoOptDefVal = "on"
	cmd.Flags().StringArray("param", nil, "query variable: name=value (repeatable)")
}

func newQueryCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "query [dataset]",
		Short: "Run a dataset and print its rows without the TUI",
		Long: "Resolve a dataset name and write its rows to stdout. The name comes from the\n" +
			"argument, then --dataset, then DATACOW_DATASET. On a terminal the default is a\n" +
			"table capped at 100 rows; when piped it is one JSON object per line with no\n" +
			"cap. A perspective applies its saved columns, filters and sort before the\n" +
			"flags.",
		Args: maxArgs(1),
		RunE: runQuery,
	}
	addQueryFlags(cmd)
	cmd.Flags().String("export", "", "write the rows to this file instead of stdout; format comes from -o or the extension (.csv, .tsv, .xlsx, .json, .jsonl, .ndjson)")
	return cmd
}

func runQuery(cmd *cobra.Command, args []string) error {
	in, err := readQueryFlags(cmd)
	if err != nil {
		return err
	}
	name, err := resolveDatasetName("query", args, cmd.Flags().Changed("dataset"), in.dataset, os.Getenv("DATACOW_DATASET"))
	if err != nil {
		return err
	}

	exportPath, _ := cmd.Flags().GetString("export") // error only if flag unregistered or wrong type, impossible here
	exportSet := cmd.Flags().Changed("export")
	if exportSet && strings.TrimSpace(exportPath) == "" {
		return usageErrorf("--export: empty path")
	}

	var (
		format outputFormat
		limit  *int
	)
	if exportSet {
		format, err = exportOutputFormat(exportPath, in.output, cmd.Flags().Changed("output"))
		if err != nil {
			return err
		}
		limit, err = rowLimit(in.limit, cmd.Flags().Changed("limit"), false)
	} else {
		format, limit, err = outputPolicy(in.output, in.limit, cmd.Flags().Changed("limit"), stdoutIsTerminal())
	}
	if err != nil {
		return err
	}

	conn, ds, err := openDataset(cmd, name)
	if err != nil {
		return err
	}
	defer conn.Close()

	if conn.schemaOnly {
		return usageErrorf("query: schema-only mode: row data is not available; use datacow datasets describe or datacow schema instead")
	}

	ds, err = resolveVariables(cmd, ds, in.params)
	if err != nil {
		return err
	}

	opts := dataset.QueryOptions{Filters: in.filters, Sort: in.sorts, Columns: in.columns}
	dataset.ApplyPreset(&opts, ds, in.filters, in.sorts, in.columns)

	executor := dataset.NewExecutor(conn.client)
	exporter := export.NewExporter(executor)
	if exportSet {
		return runFileExport(cmd, executor, exporter, ds, opts, format, exportPath, limit, in.progress)
	}

	isTTY := stderrIsTerminal()
	reporter := newProgressReporter(cmd.ErrOrStderr(), progressEnabled(in.progress, isTTY), isTTY)
	reporter.Start()
	defer reporter.Stop()

	var progressRows int64
	progress := dataset.ProgressFunc(func(p dataset.Progress) {
		progressRows = p.Rows
		reporter.Update(p)
	})

	if format.isExport() {
		return exporter.ExportTo(cmd.Context(), ds, opts, export.Format(format), cmd.OutOrStdout(), limit, progress)
	}

	writer, err := render.New(render.Format(format), cmd.OutOrStdout())
	if err != nil {
		return err
	}
	if err := executor.Stream(cmd.Context(), ds, opts, limit, writer, progress); err != nil {
		return err
	}
	progress(dataset.Progress{Phase: dataset.PhaseFinishing, Rows: progressRows})
	return writer.Finish()
}

// queryFlags is the flag set query and export share, already parsed.
type queryFlags struct {
	output   string
	limit    int
	filters  []dataset.Filter
	sorts    []dataset.Sort
	columns  []string
	dataset  string
	params   map[string]any
	progress progressMode
}

// readQueryFlags reads and parses the flags addQueryFlags registered.
func readQueryFlags(cmd *cobra.Command) (queryFlags, error) {
	output, _ := cmd.Flags().GetString("output")           // error only if flag unregistered or wrong type, impossible here
	limit, _ := cmd.Flags().GetInt("limit")                // same
	filterFlags, _ := cmd.Flags().GetStringArray("filter") // same
	sortFlags, _ := cmd.Flags().GetStringArray("sort")     // same
	columnFlag, _ := cmd.Flags().GetString("columns")      // same
	datasetFlag, _ := cmd.Flags().GetString("dataset")     // same
	paramFlags, _ := cmd.Flags().GetStringArray("param")   // same
	progressFlag, _ := cmd.Flags().GetString("progress")   // same

	filters, err := parseFilters(filterFlags)
	if err != nil {
		return queryFlags{}, err
	}
	sorts, err := parseSorts(sortFlags)
	if err != nil {
		return queryFlags{}, err
	}
	columns, err := parseColumns(columnFlag)
	if err != nil {
		return queryFlags{}, err
	}
	params, err := parseParams(paramFlags)
	if err != nil {
		return queryFlags{}, err
	}
	progress, err := parseProgressMode(progressFlag)
	if err != nil {
		return queryFlags{}, err
	}
	return queryFlags{output: output, limit: limit, filters: filters, sorts: sorts, columns: columns, dataset: datasetFlag, params: params, progress: progress}, nil
}

// openDataset opens the connection and resolves the dataset name. The caller
// closes the connection.
func openDataset(cmd *cobra.Command, name string) (*cliConnection, dataset.Dataset, error) {
	conn, err := openConnection(cmd)
	if err != nil {
		return nil, dataset.Dataset{}, err
	}
	ds, err := dataset.Lookup(cmd.Context(), conn.client, conn.cfg.Datasets, conn.datasource, name)
	if err != nil {
		conn.Close()
		if errors.Is(err, dataset.ErrNotFound) || errors.Is(err, dataset.ErrAmbiguous) {
			return nil, dataset.Dataset{}, unknownObjectError(err)
		}
		return nil, dataset.Dataset{}, err
	}
	return conn, ds, nil
}

// resolveDatasetName picks the dataset name from the positional argument,
// --dataset, then DATACOW_DATASET. An explicit positional or flag is never
// silently replaced; an explicitly empty one is a usage error.
func resolveDatasetName(command string, args []string, flagSet bool, flagValue, envValue string) (string, error) {
	positional := ""
	if len(args) > 0 {
		positional = strings.TrimSpace(args[0])
		if positional == "" {
			return "", usageErrorf("%s: empty dataset name", command)
		}
	}
	if positional != "" && flagSet {
		return "", usageErrorf("%s: pass either a dataset argument or --dataset, not both", command)
	}
	if positional != "" {
		return positional, nil
	}
	if flagSet {
		name := strings.TrimSpace(flagValue)
		if name == "" {
			return "", usageErrorf("%s: empty dataset name", command)
		}
		return name, nil
	}
	if name := strings.TrimSpace(envValue); name != "" {
		return name, nil
	}
	return "", usageErrorf("%s: pass a dataset, --dataset, or set DATACOW_DATASET", command)
}

// exportOutputFormat picks the file format for an export: -o when it names one,
// otherwise the path's extension. An export changes where the rows go, not how
// they are encoded, so every output format is valid.
func exportOutputFormat(path, output string, outputSet bool) (outputFormat, error) {
	if !outputSet || output == "" {
		format, ok := outputFormatForPath(path)
		if !ok {
			return "", usageErrorf("%s: cannot infer a format from the extension; use -o table, json, jsonl, csv, tsv, or xlsx", path)
		}
		return format, nil
	}
	return parseOutputFormat(output)
}

// outputFormatForPath maps a file extension to an output format. Table has no
// extension because a table is for a terminal, not a file.
func outputFormatForPath(path string) (outputFormat, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		return outputFormat(render.FormatJSON), true
	case ".jsonl", ".ndjson":
		return outputFormat(render.FormatJSONL), true
	case ".csv":
		return outputFormat(export.FormatCSV), true
	case ".tsv":
		return outputFormat(export.FormatTSV), true
	case ".xlsx":
		return outputFormat(export.FormatExcel), true
	default:
		return "", false
	}
}

// runFileExport writes the rows to path and reports the count on a terminal.
// Nothing goes to stdout, so a script can redirect it freely.
func runFileExport(cmd *cobra.Command, executor *dataset.Executor, exporter *export.Exporter, ds dataset.Dataset, opts dataset.QueryOptions, format outputFormat, path string, limit *int, mode progressMode) error {
	ctx := cmd.Context()
	rows := 0
	lastHookRows := int64(-1)
	isTTY := stderrIsTerminal()
	reporter := newProgressReporter(cmd.ErrOrStderr(), progressEnabled(mode, isTTY), isTTY)
	progress := dataset.ProgressFunc(func(p dataset.Progress) {
		reporter.Update(p)
		rows = int(p.Rows)
		// Stream repeats a row count across phases; the hook only cares
		// when the count advances.
		if exportProgressHook != nil && p.Rows != lastHookRows {
			lastHookRows = p.Rows
			exportProgressHook(rows)
		}
	})
	write := func(w io.Writer) error {
		if format.isExport() {
			return exporter.ExportTo(ctx, ds, opts, export.Format(format), w, limit, progress)
		}
		sink, err := render.New(render.Format(format), w)
		if err != nil {
			return err
		}
		if err := executor.Stream(ctx, ds, opts, limit, sink, progress); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		progress(dataset.Progress{Phase: dataset.PhaseFinishing, Rows: int64(rows)})
		return sink.Finish()
	}
	reporter.Start()
	err := export.WriteFileAtomic(path, write)
	// Stop before the final line so it survives the cleared progress line.
	reporter.Stop()
	if err != nil {
		return err
	}
	reportExport(cmd.ErrOrStderr(), path, rows)
	return nil
}

// reportExport prints the final row count to a terminal and stays silent when
// stderr is piped.
func reportExport(w io.Writer, path string, rows int) {
	if !stderrIsTerminal() {
		return
	}
	_, _ = fmt.Fprintf(w, "exported %d rows to %s\n", rows, path) // a failed progress line does not fail the export
}
