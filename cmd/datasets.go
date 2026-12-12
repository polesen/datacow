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
		Short: "List every name query can address",
		Long: "List the configured datasets, the auto-discovered tables and views, and the\n" +
			"saved perspectives, with the kind of each one. This is the set of names\n" +
			"that datacow query accepts.",
		Args: noArgs,
		RunE: runDatasets,
	}
	cmd.Flags().String("datasource", "", "configured datasource to list")
	return cmd
}

func runDatasets(cmd *cobra.Command, _ []string) error {
	conn, err := openConnection(cmd)
	if err != nil {
		return err
	}
	defer conn.Close()

	entries, err := dataset.NewResolver(conn.client, conn.cfg.Datasets, conn.datasource).Resolve(cmd.Context())
	if err != nil {
		return err
	}

	writer, err := render.New(render.FormatTable, cmd.OutOrStdout())
	if err != nil {
		return err
	}
	if err := writer.Columns([]db.Column{{Name: "name"}, {Name: "kind"}}); err != nil {
		return err
	}
	for _, entry := range entries {
		row := map[string]any{"name": entry.Name, "kind": string(entry.Kind)}
		if err := writer.Row(row); err != nil {
			return err
		}
	}
	return writer.Finish()
}
