package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/db"
	datacowmcp "github.com/polesen/datacow/internal/mcp"
)

func newMCPCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve database access as MCP tools over stdio",
		Long: "Serve read-only MCP tools (list_datasets, describe_dataset,\n" +
			"query_dataset, table_stats) over stdio on the configured datasource.\n" +
			"Stdout belongs to the MCP transport, so this command prints nothing\n" +
			"itself. The server also serves an embedded skill through the MCP\n" +
			"skills extension; run `datacow skill show` to read it.\n" +
			"`datacow mcp install` registers this server with an agent tool. With\n" +
			"--schema-only, or a datasource with schema_only: true in config, the\n" +
			"server drops query_dataset, so row data is not available.\n\n" +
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
	cmd.Flags().String("audit-log", "", "append a metadata-only JSONL audit log of MCP sessions and tool calls to this file (0600)")
	cmd.AddCommand(newMCPInstallCommand())
	return cmd
}

func runMCP(cmd *cobra.Command, _ []string) error {
	conn, err := openConnection(cmd)
	if err != nil {
		return err
	}
	defer conn.Close()

	var auditSink datacowmcp.AuditSink
	if auditPath, _ := cmd.Flags().GetString("audit-log"); auditPath != "" { // error only if flag unregistered, impossible here, registered in newMCPCommand
		expanded, err := expandHome(auditPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "datacow: audit log disabled: %v\n", err)
		} else if sink, err := datacowmcp.NewFileSink(expanded); err != nil {
			fmt.Fprintf(os.Stderr, "datacow: audit log disabled: %v\n", err)
		} else {
			auditSink = sink
			defer func() {
				// Closing is best-effort at shutdown.
				_ = sink.Close()
			}()
		}
	}

	serverInfo := fetchServerInfo(cmd.Context(), conn.client)
	server, err := datacowmcp.New(conn.client, conn.cfg.Datasets, conn.datasource, conn.description, version, conn.schemaOnly, auditSink, serverInfo)
	if err != nil {
		return fmt.Errorf("load skill: %w", err)
	}
	err = server.Run(cmd.Context(), &sdkmcp.StdioTransport{})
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

// fetchServerInfo reads the one-line server summary source once at startup.
// A failure or an unsupported client warns on stderr (stdout is the MCP
// transport) and returns nil, so startup never fails for this.
func fetchServerInfo(ctx context.Context, client db.Client) *db.ServerInfo {
	provider, ok := client.(db.ServerInfoProvider)
	if !ok {
		fmt.Fprintln(os.Stderr, "datacow: server info unavailable: not supported by this database")
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := provider.ServerInfo(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "datacow: server info unavailable: %v\n", err)
		return nil
	}
	return &info
}
