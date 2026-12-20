package main

import (
	"context"
	"errors"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	datacowmcp "github.com/polesen/datacow/internal/mcp"
)

func newMCPCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve database access as MCP tools over stdio",
		Long: "Serve read-only MCP tools (list_datasets, describe_dataset, query_dataset)\n" +
			"over stdio on the configured datasource. Stdout belongs to the MCP\n" +
			"transport, so this command prints nothing itself.\n\n" +
			"Example client configuration:\n\n" +
			"{\n" +
			"  \"mcpServers\": {\n" +
			"    \"datacow\": {\n" +
			"      \"command\": \"datacow\",\n" +
			"      \"args\": [\"mcp\", \"--datasource\", \"sample\"]\n" +
			"    }\n" +
			"  }\n" +
			"}",
		Args: noArgs,
		RunE: runMCP,
	}
	cmd.Flags().String("datasource", "", "configured datasource to use; falls back to DATACOW_DATASOURCE")
	return cmd
}

func runMCP(cmd *cobra.Command, _ []string) error {
	conn, err := openConnection(cmd)
	if err != nil {
		return err
	}
	defer conn.Close()

	server := datacowmcp.New(conn.client, conn.cfg.Datasets, conn.datasource, version)
	err = server.Run(cmd.Context(), &sdkmcp.StdioTransport{})
	if errors.Is(err, context.Canceled) && cmd.Context().Err() != nil {
		// The host shut the server down by signal. That is a clean exit,
		// not a failure to report.
		return nil
	}
	return err
}
