package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/render"
)

func newDatasourcesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "datasources",
		Short: "Inspect configured datasources",
		Args:  rootArgs,
		RunE:  parentHelp,
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List configured datasources without connecting",
		Long: "List each configured datasource with its driver, address, and database.\n" +
			"With --connection-string, list that ad-hoc target instead.",
		Args: noArgs,
		RunE: runDatasourcesList,
	}
	list.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")

	describe := &cobra.Command{
		Use:   "describe [name]",
		Short: "Describe one datasource without connecting unless asked",
		Long: "Describe a configured datasource by name, or the --connection-string target when\n" +
			"no name is given. Prints the driver, address, database, user, password source,\n" +
			"and TLS mode; never the password. With --connect, also ping it and report a one-line server summary.",
		Args: maxArgs(1),
		RunE: runDatasourcesDescribe,
	}
	describe.Flags().Bool("connect", false, "ping the datasource and report the result")
	describe.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")

	cmd.AddCommand(list, describe)
	return cmd
}

func runDatasourcesList(cmd *cobra.Command, _ []string) error {
	connStr, _ := cmd.Flags().GetString("connection-string") // error only if flag unregistered or wrong type, impossible here
	configPath, _ := cmd.Flags().GetString("config")         // same
	output, _ := cmd.Flags().GetString("output")             // same

	format, err := resolveFormat(output, stdoutIsTerminal())
	if err != nil {
		return err
	}

	targets, err := datasourceTargets(connStr, configPath)
	if err != nil {
		return err
	}

	writer, err := render.New(format, cmd.OutOrStdout())
	if err != nil {
		return err
	}
	columns := []db.Column{{Name: "name"}, {Name: "driver"}, {Name: "address"}, {Name: "database"}, {Name: "error"}}
	if err := writer.Columns(columns); err != nil {
		return err
	}
	for _, target := range targets {
		insp := inspectTarget(target.dsn, target.cred, target.tls)
		listError := ""
		if insp.Err != nil {
			listError = insp.Err.Error()
		}
		row := map[string]any{
			"name":     target.name,
			"driver":   insp.Driver,
			"address":  inspectionAddress(insp),
			"database": insp.Database,
			"error":    listError,
		}
		if err := writer.Row(row); err != nil {
			return err
		}
	}
	return writer.Finish()
}

// datasourceTargets returns the ad-hoc connection string target when one is
// set, otherwise every configured datasource in config order.
func datasourceTargets(connStr, configPath string) ([]connectionTarget, error) {
	if connStr != "" {
		return []connectionTarget{{name: "connection-string", dsn: connStr}}, nil
	}
	cfg, _, err := loadConfig(configPath)
	if err != nil {
		return nil, err
	}
	targets := make([]connectionTarget, len(cfg.Datasources))
	for i, ds := range cfg.Datasources {
		targets[i] = targetFromConfig(ds)
	}
	return targets, nil
}

func runDatasourcesDescribe(cmd *cobra.Command, args []string) error {
	connStr, _ := cmd.Flags().GetString("connection-string") // error only if flag unregistered or wrong type, impossible here
	configPath, _ := cmd.Flags().GetString("config")         // same
	output, _ := cmd.Flags().GetString("output")             // same
	connect, _ := cmd.Flags().GetBool("connect")             // same
	debugLogPath, _ := cmd.Flags().GetString("debug-log")    // same

	format, err := resolveFormat(output, stdoutIsTerminal())
	if err != nil {
		return err
	}

	name := ""
	if len(args) == 1 {
		name = strings.TrimSpace(args[0])
	}
	target, err := describeTarget(name, connStr, configPath)
	if err != nil {
		return err
	}

	trace, closeTrace := openTraceLog(debugLogPath)
	defer closeTrace()

	insp := inspectTarget(target.dsn, target.cred, target.tls)
	fields := []reportField{
		{name: "name", value: target.name},
		{name: "driver", value: insp.Driver},
		{name: "address", value: inspectionAddress(insp)},
		{name: "database", value: insp.Database},
		{name: "user", value: insp.User},
		{name: "password", value: insp.PasswordSource},
		{name: "tls", value: insp.TLSMode},
	}
	if insp.Err != nil {
		fields = append(fields, reportField{name: "error", value: insp.Err.Error()})
	}

	var connectErr error
	if connect {
		var summary string
		summary, connectErr = pingTarget(target, trace, cmd.ErrOrStderr())
		result := "ok"
		if connectErr != nil {
			result = connectErr.Error()
		}
		fields = append(fields, reportField{name: "connect", value: result})
		if summary != "" {
			fields = append(fields, reportField{name: "server", value: summary})
		}
	}

	if err := writeReportFields(cmd.OutOrStdout(), format, fields); err != nil {
		return err
	}
	if connectErr != nil {
		return connectError(connectErr)
	}
	if insp.Err != nil {
		return fmt.Errorf("describe %s: %w", target.name, insp.Err)
	}
	return nil
}

// describeTarget resolves a named config datasource, or the connection string
// when no name is given.
func describeTarget(name, connStr, configPath string) (connectionTarget, error) {
	if name != "" {
		cfg, _, err := loadConfig(configPath)
		if err != nil {
			return connectionTarget{}, err
		}
		ds, ok := findDatasource(cfg, name)
		if !ok {
			return connectionTarget{}, unknownObjectError(unknownDatasourceError(cfg, name))
		}
		return targetFromConfig(ds), nil
	}
	if connStr != "" {
		return connectionTarget{name: "connection-string", label: connectionLabel("", connStr), dsn: connStr}, nil
	}
	return connectionTarget{}, usageErrorf("datasources describe: pass a name or --connection-string")
}

// pingTarget opens a read-only connection and pings it, never prompting.
// On a successful ping it also returns the one-line server summary when
// the client can report one. A summary failure warns on warn (when set)
// and leaves the summary empty.
func pingTarget(target connectionTarget, trace func(string), warn io.Writer) (string, error) {
	client, err := db.ConnectWith(target.dsn, db.ConnectOptions{
		Credential: target.cred,
		TLS:        target.tls,
		Trace:      labeledTrace(target.name, trace),
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		return "", err
	}
	provider, ok := client.(db.ServerInfoProvider)
	if !ok {
		return "", nil
	}
	info, err := provider.ServerInfo(ctx)
	if err != nil {
		if warn != nil {
			_, _ = fmt.Fprintf(warn, "datacow: server info unavailable: %v\n", err) // best-effort warning; a broken writer must not fail describe
		}
		return "", nil
	}
	return info.Summary(), nil
}

type reportField struct {
	name  string
	value string
}

// writeReportFields renders field/value pairs. Table mode uses two columns;
// JSON modes use one object so a script can read fields by name.
func writeReportFields(out io.Writer, format render.Format, fields []reportField) error {
	writer, err := render.New(format, out)
	if err != nil {
		return err
	}
	if format == render.FormatTable {
		if err := writer.Columns([]db.Column{{Name: "field"}, {Name: "value"}}); err != nil {
			return err
		}
		for _, f := range fields {
			if err := writer.Row(map[string]any{"field": f.name, "value": f.value}); err != nil {
				return err
			}
		}
		return writer.Finish()
	}

	columns := make([]db.Column, len(fields))
	row := make(map[string]any, len(fields))
	for i, f := range fields {
		columns[i] = db.Column{Name: f.name}
		row[f.name] = f.value
	}
	if err := writer.Columns(columns); err != nil {
		return err
	}
	if err := writer.Row(row); err != nil {
		return err
	}
	return writer.Finish()
}
