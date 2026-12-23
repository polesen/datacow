package main

import (
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/export"
)

func newExportCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export [dataset]",
		Short: "Write a dataset to a file",
		Long: "Resolve a dataset and write its rows to a file. The name comes from the\n" +
			"argument, then --dataset, then DATACOW_DATASET. The format comes from -o or\n" +
			"the file extension. The file is written atomically and stdout stays empty.\n\n" +
			"Example:\n" +
			"  datacow export orders --to orders.csv",
		Args: maxArgs(1),
		RunE: runExport,
	}
	addQueryFlags(cmd)
	cmd.Flags().String("to", "", "file to write; its extension picks the format unless -o is set")
	return cmd
}

func runExport(cmd *cobra.Command, args []string) error {
	to, _ := cmd.Flags().GetString("to") // error only if flag unregistered or wrong type, impossible here
	if strings.TrimSpace(to) == "" {
		return usageErrorf("export: --to is required (datacow export orders --to orders.csv)")
	}

	in, err := readQueryFlags(cmd)
	if err != nil {
		return err
	}
	name, err := resolveDatasetName("export", args, cmd.Flags().Changed("dataset"), in.dataset, os.Getenv("DATACOW_DATASET"))
	if err != nil {
		return err
	}
	format, err := exportOutputFormat(to, in.output, cmd.Flags().Changed("output"))
	if err != nil {
		return err
	}
	limit, err := rowLimit(in.limit, cmd.Flags().Changed("limit"), false)
	if err != nil {
		return err
	}

	conn, ds, err := openDataset(cmd, name)
	if err != nil {
		return err
	}
	defer conn.Close()

	if conn.schemaOnly {
		return usageErrorf("export: schema-only mode: row data is not available; use datacow datasets describe or datacow schema instead")
	}

	ds, err = resolveVariables(cmd, ds, in.params)
	if err != nil {
		return err
	}

	opts := dataset.QueryOptions{Filters: in.filters, Sort: in.sorts, Columns: in.columns}
	dataset.ApplyPreset(&opts, ds, in.filters, in.sorts, in.columns)

	executor := dataset.NewExecutor(conn.client)
	return runFileExport(cmd, executor, export.NewExporter(executor), ds, opts, format, to, limit, in.progress)
}
