package main

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/render"
)

func newQueryCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "query <dataset>",
		Short: "Run a dataset and print its rows without the TUI",
		Long: "Resolve a dataset name and write its rows to stdout. On a terminal the\n" +
			"default is a table capped at 100 rows; when piped it is one JSON object per\n" +
			"line with no cap. A perspective applies its saved columns, filters and sort\n" +
			"before the flags.",
		Args: exactArgs(1),
		RunE: runQuery,
	}
	cmd.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")
	cmd.Flags().StringArray("filter", nil, "row filter: column=value, column>value, column<value, column>=value, column<=value, or 'column like value' (repeatable)")
	cmd.Flags().StringArray("sort", nil, "sort order: column or column:desc (repeatable)")
	cmd.Flags().String("columns", "", "comma-separated column names to select")
	cmd.Flags().Int("limit", 0, "maximum rows; 0 means unlimited (default: 100 on a terminal, unlimited when piped)")
	cmd.Flags().String("datasource", "", "configured datasource to query")
	return cmd
}

func runQuery(cmd *cobra.Command, args []string) error {
	name := strings.TrimSpace(args[0])
	if name == "" {
		return usageErrorf("query: empty dataset name")
	}

	output, _ := cmd.Flags().GetString("output")           // error only if flag unregistered or wrong type, impossible here
	limitFlag, _ := cmd.Flags().GetInt("limit")            // same
	filterFlags, _ := cmd.Flags().GetStringArray("filter") // same
	sortFlags, _ := cmd.Flags().GetStringArray("sort")     // same
	columnFlag, _ := cmd.Flags().GetString("columns")      // same

	format, limit, err := outputPolicy(output, limitFlag, cmd.Flags().Changed("limit"), stdoutIsTerminal())
	if err != nil {
		return err
	}
	filters, err := parseFilters(filterFlags)
	if err != nil {
		return err
	}
	sorts, err := parseSorts(sortFlags)
	if err != nil {
		return err
	}
	columns, err := parseColumns(columnFlag)
	if err != nil {
		return err
	}

	conn, err := openConnection(cmd)
	if err != nil {
		return err
	}
	defer conn.Close()

	ctx := cmd.Context()
	ds, err := dataset.Lookup(ctx, conn.client, conn.cfg.Datasets, conn.datasource, args[0])
	if err != nil {
		if errors.Is(err, dataset.ErrNotFound) || errors.Is(err, dataset.ErrAmbiguous) {
			return unknownDatasetError(err)
		}
		return err
	}

	opts := dataset.QueryOptions{Filters: filters, Sort: sorts, Columns: columns}
	applyPreset(&opts, ds, filters, sorts, columns)

	writer, err := render.New(format, cmd.OutOrStdout())
	if err != nil {
		return err
	}
	executor := dataset.NewExecutor(conn.client)
	if err := executor.Stream(ctx, ds, opts, limit, writer); err != nil {
		return err
	}
	return writer.Finish()
}
