package main

import (
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/render"
)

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
	cmd.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")
	cmd.Flags().StringArray("filter", nil, "row filter: column=value, column>value, column<value, column>=value, column<=value, or 'column like value' (repeatable)")
	cmd.Flags().StringArray("sort", nil, "sort order: column or column:desc (repeatable)")
	cmd.Flags().String("columns", "", "comma-separated column names to select")
	cmd.Flags().Int("limit", 0, "maximum rows; 0 means unlimited (default: 100 on a terminal, unlimited when piped)")
	cmd.Flags().String("dataset", "", "dataset to query when no positional argument is given; combining the two is an error")
	cmd.Flags().String("datasource", "", "configured datasource to query; falls back to DATACOW_DATASOURCE")
	return cmd
}

func runQuery(cmd *cobra.Command, args []string) error {
	output, _ := cmd.Flags().GetString("output")           // error only if flag unregistered or wrong type, impossible here
	limitFlag, _ := cmd.Flags().GetInt("limit")            // same
	filterFlags, _ := cmd.Flags().GetStringArray("filter") // same
	sortFlags, _ := cmd.Flags().GetStringArray("sort")     // same
	columnFlag, _ := cmd.Flags().GetString("columns")      // same
	datasetFlag, _ := cmd.Flags().GetString("dataset")     // same

	name, err := resolveDatasetName(args, cmd.Flags().Changed("dataset"), datasetFlag, os.Getenv("DATACOW_DATASET"))
	if err != nil {
		return err
	}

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
	ds, err := dataset.Lookup(ctx, conn.client, conn.cfg.Datasets, conn.datasource, name)
	if err != nil {
		if errors.Is(err, dataset.ErrNotFound) || errors.Is(err, dataset.ErrAmbiguous) {
			return unknownObjectError(err)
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

// resolveDatasetName picks the dataset name from the positional argument,
// --dataset, then DATACOW_DATASET. An explicit positional or flag is never
// silently replaced; an explicitly empty one is a usage error.
func resolveDatasetName(args []string, flagSet bool, flagValue, envValue string) (string, error) {
	positional := ""
	if len(args) > 0 {
		positional = strings.TrimSpace(args[0])
		if positional == "" {
			return "", usageErrorf("query: empty dataset name")
		}
	}
	if positional != "" && flagSet {
		return "", usageErrorf("query: pass either a dataset argument or --dataset, not both")
	}
	if positional != "" {
		return positional, nil
	}
	if flagSet {
		name := strings.TrimSpace(flagValue)
		if name == "" {
			return "", usageErrorf("query: empty dataset name")
		}
		return name, nil
	}
	if name := strings.TrimSpace(envValue); name != "" {
		return name, nil
	}
	return "", usageErrorf("query: pass a dataset, --dataset, or set DATACOW_DATASET")
}
