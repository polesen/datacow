package main

import (
	"context"
	"errors"
	"log/slog"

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
	ss, err := server.Connect(cmd.Context(), &sdkmcp.StdioTransport{}, nil)
	if err != nil {
		return err
	}
	// The logging handler needs the session, which only exists after Connect.
	//lint:ignore SA1019 MCP logging is current in protocol 2025-11-25, which datacow negotiates. The SDK deprecates it only for 2026-07-28 (SEP-2577).
	server.BindLogger(slog.New(sdkmcp.NewLoggingHandler(ss, &sdkmcp.LoggingHandlerOptions{LoggerName: "datacow"})))
	closed := make(chan error, 1)
	go func() {
		closed <- ss.Wait()
	}()
	select {
	case <-cmd.Context().Done():
		_ = ss.Close() // already closing on context cancel; shutdown proceeds either way
		err = <-closed
		if err == nil {
			err = cmd.Context().Err()
		}
	case err = <-closed:
	}
	if hostStopped(cmd.Context(), err) {
		return nil
	}
	return err
}

// hostStopped reports whether the host ended the run by cancelling the
// command context, as opposed to a server or transport failure.
func hostStopped(ctx context.Context, err error) bool {
	return errors.Is(err, context.Canceled) && ctx.Err() != nil
}
