package main

import (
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
	cmd.AddCommand(list)
	return cmd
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
