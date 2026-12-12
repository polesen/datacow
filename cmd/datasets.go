package main

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/render"
)

func newDatasetsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "datasets",
		Short: "Inspect datasets",
		Args:  rootArgs,
		RunE:  parentHelp,
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List every name query can address",
		Long: "List the configured datasets, the auto-discovered tables and views, and the\n" +
			"saved perspectives, with the kind of each one. This is the set of names\n" +
			"that datacow query accepts.",
		Args: noArgs,
		RunE: runDatasetsList,
	}
	list.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")
	list.Flags().String("datasource", "", "configured datasource to list")

	describe := &cobra.Command{
		Use:   "describe <name>",
		Short: "Describe any name query can address",
		Long: "Resolve a dataset name the way query does (configured dataset, then physical\n" +
			"table or view, then perspective) and report its columns, primary key, indexes,\n" +
			"and outbound foreign keys. A configured dataset shadows a table of the same\n" +
			"name. A SQL dataset answers with the columns its query returns; indexes and\n" +
			"foreign keys do not apply to it.",
		Args: exactArgs(1),
		RunE: runDatasetsDescribe,
	}
	describe.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")
	describe.Flags().String("datasource", "", "configured datasource to inspect")

	cmd.AddCommand(list, describe)
	return cmd
}

func runDatasetsDescribe(cmd *cobra.Command, args []string) error {
	name := strings.TrimSpace(args[0])
	if name == "" {
		return usageErrorf("datasets describe: empty dataset name")
	}
	format, err := schemaOutput(cmd)
	if err != nil {
		return err
	}
	conn, ds, err := openDataset(cmd, name)
	if err != nil {
		return err
	}
	defer conn.Close()

	detail, err := describeDataset(cmd.Context(), conn.client, ds)
	if err != nil {
		return err
	}
	return writeObject(cmd.OutOrStdout(), format, detail, renderDescribe)
}

func runDatasetsList(cmd *cobra.Command, _ []string) error {
	output, _ := cmd.Flags().GetString("output") // error only if flag unregistered or wrong type, impossible here

	format, err := resolveFormat(output, stdoutIsTerminal())
	if err != nil {
		return err
	}

	conn, err := openConnection(cmd)
	if err != nil {
		return err
	}
	defer conn.Close()

	entries, err := dataset.NewResolver(conn.client, conn.cfg.Datasets, conn.datasource).Resolve(cmd.Context())
	if err != nil {
		return err
	}

	writer, err := render.New(format, cmd.OutOrStdout())
	if err != nil {
		return err
	}
	columns := []db.Column{{Name: "name"}, {Name: "kind"}, {Name: "table"}}
	if err := writer.Columns(columns); err != nil {
		return err
	}
	for _, entry := range entries {
		table := entry.Table
		if entry.Kind == dataset.KindPerspective {
			table = entry.ParentTable
		}
		if table == entry.Name {
			table = ""
		}
		row := map[string]any{"name": entry.Name, "kind": string(entry.Kind), "table": table}
		if err := writer.Row(row); err != nil {
			return err
		}
	}
	return writer.Finish()
}
