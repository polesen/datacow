package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newRootCommand().ExecuteContext(ctx); err != nil {
		os.Exit(exitCode(err))
	}
}

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "datacow",
		Short: "Like k9s or lazygit, but for databases.",
		Long: "Like k9s or lazygit, but for databases.\n\n" +
			"Without a subcommand, datacow starts the TUI. The subcommands are\n" +
			"headless: they print rows for scripts, with JSON lines when piped.\n" +
			"`datacow mcp` serves the read-only MCP tools over stdio. Agents\n" +
			"should run `datacow skill show` for the workflow and\n" +
			"`datacow commands list -o json` to discover every command.",
		Version:      version,
		SilenceUsage: true,
		Args:         rootArgs,
		RunE:         runTUI,
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &exitError{code: exitUsage, err: err}
	})
	// Cobra applies this default inside its legacy unknown-command path, which
	// rootArgs replaces when it validates arguments. Set it here to keep the
	// "did you mean" hint.
	root.SuggestionsMinimumDistance = 2

	root.PersistentFlags().String("connection-string", "", "Database connection string (e.g. postgres://user:pass@host/db, sqlite:///path/app.db)")
	root.PersistentFlags().String("datasource", "", "configured datasource to use; falls back to DATACOW_DATASOURCE")
	root.PersistentFlags().String("config", "", "Config file path (default: "+strings.Join(config.DefaultPaths(), " or ")+")")
	root.PersistentFlags().String("query-log", "", "Write the query log as JSON lines to this file (append, 0600)")
	root.PersistentFlags().Bool("no-ask", false, "Never prompt for a missing password; fail with the sources that were tried")
	root.PersistentFlags().Bool("schema-only", false, "Expose only the schema and catalog statistics; row data is unavailable")
	root.PersistentFlags().Duration("schema-query-interval", 0, "Space schema-read queries at datasource open (e.g. 100ms; 0s disables; unset uses config, otherwise no spacing)")
	root.PersistentFlags().String("debug-log", "", "Append credential-resolution lines to this file (0600, names only, never secrets)")

	serve := &cobra.Command{
		Use:   "serve",
		Short: "Start the HTTP API server and web app",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("serve: not yet implemented")
			return nil
		},
	}
	serve.Flags().Int("port", 8080, "Port to listen on")

	root.AddCommand(serve)
	root.AddCommand(newConfigCommand())
	root.AddCommand(newDatasourcesCommand())
	root.AddCommand(newDatasetsCommand())
	root.AddCommand(newSchemaCommand())
	root.AddCommand(newQueryCommand())
	root.AddCommand(newExportCommand())
	root.AddCommand(newMCPCommand())
	root.AddCommand(newSkillCommand())
	root.AddCommand(newCommandsCommand())
	return root
}

func runTUI(cmd *cobra.Command, args []string) error {
	connStr, _ := cmd.Flags().GetString("connection-string") // error only if flag unregistered or wrong type, impossible here
	configPath, _ := cmd.Flags().GetString("config")         // same
	queryLogPath, _ := cmd.Flags().GetString("query-log")    // same
	noAsk, _ := cmd.Flags().GetBool("no-ask")                // same
	schemaOnly, _ := cmd.Flags().GetBool("schema-only")      // same
	debugLogPath, _ := cmd.Flags().GetString("debug-log")    // same
	datasourceName, err := selectedDatasource(cmd)
	if err != nil {
		return err
	}
	schemaQueryInterval, err := schemaQueryIntervalFlag(cmd)
	if err != nil {
		return err
	}

	trace, closeTrace := openTraceLog(debugLogPath)
	defer closeTrace()

	cfg, loadedConfigPath, err := loadConfig(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if config.SchemaOnlyDatasource(cfg.Datasources, datasourceName) {
		schemaOnly = true
	}
	if schemaQueryInterval == nil {
		if interval, ok := config.SchemaQueryIntervalDatasource(cfg.Datasources, datasourceName); ok {
			schemaQueryInterval = &interval
		}
	}

	if queryLogPath == "" {
		queryLogPath = cfg.QueryLog
	}
	queryLogSink, closeQueryLog := openQueryLogSink(queryLogPath)
	defer closeQueryLog()

	var (
		client           db.Client
		connErr          error
		activeDatasource string
	)

	switch {
	case connStr != "":
		client, connErr = connectWithPrompt(connectionLabel("", connStr), connStr, db.CredentialSource{}, nil, noAsk, trace)
		if client != nil {
			defer func() { _ = client.Close() }()
		}

	case datasourceName != "":
		ds, ok := findDatasource(cfg, datasourceName)
		if !ok {
			return unknownObjectError(unknownDatasourceError(cfg, datasourceName))
		}
		connStr = ds.ConnectionString
		activeDatasource = ds.Name
		client, connErr = connectWithPrompt(ds.Name, connStr, credentialSource(ds), tlsOptions(ds.TLS), noAsk, trace)
		if client != nil {
			defer func() { _ = client.Close() }()
		}

	case len(cfg.Datasources) == 1:
		// Exactly one configured datasource — connect automatically.
		ds := cfg.Datasources[0]
		connStr = ds.ConnectionString
		activeDatasource = ds.Name
		client, connErr = connectWithPrompt(ds.Name, connStr, credentialSource(ds), tlsOptions(ds.TLS), noAsk, trace)
		if client != nil {
			defer func() { _ = client.Close() }()
		}

	case len(cfg.Datasources) == 0:
		connErr = fmt.Errorf("no --connection-string provided")

		// len > 1: multi-datasource mode — TUI handles lazy connection.
	}

	tuiCfg := tui.Config{
		ConnectionString:    connStr,
		Version:             version,
		ConfigDatasets:      cfg.Datasets,
		ActiveDatasource:    activeDatasource,
		Datasources:         cfg.Datasources,
		ConfigPath:          loadedConfigPath,
		QueryLogSink:        queryLogSink,
		NoAsk:               noAsk,
		Trace:               trace,
		SchemaOnly:          schemaOnly,
		SchemaQueryInterval: schemaQueryInterval,
	}

	// A headless run cannot render the TUI, so surface the connection error
	// directly instead of letting Bubble Tea fail with "could not open TTY".
	if connErr != nil && !term.IsTerminal(os.Stdout.Fd()) {
		return connErr
	}

	app := tui.New(tuiCfg, client, connErr)
	defer app.Close()

	p := tea.NewProgram(app, tea.WithContext(cmd.Context()))
	_, err = p.Run()
	return err
}

func tlsOptions(c *config.TLSConfig) *db.TLSConfig {
	if c == nil {
		return nil
	}
	return &db.TLSConfig{
		Mode:       db.TLSMode(c.Mode),
		RootCert:   c.RootCert,
		ClientCert: c.ClientCert,
		ClientKey:  c.ClientKey,
		ServerName: c.ServerName,
	}
}

func credentialSource(ds config.DatasourceConfig) db.CredentialSource {
	return db.CredentialSource{
		Env:     ds.PasswordEnv,
		File:    ds.PasswordFile,
		Keyring: ds.PasswordKeyring,
		Helper:  ds.CredentialHelper,
	}
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~")), nil
}

// configSearchOrderText renders where a config file can be placed, in search
// order. The default paths come from config.DefaultPaths so every surface
// shows the same list.
func configSearchOrderText() string {
	var b strings.Builder
	b.WriteString("config search order:\n")
	b.WriteString("  1. --config <path>\n")
	for i, p := range config.DefaultPaths() {
		fmt.Fprintf(&b, "  %d. %s\n", i+2, p)
	}
	return b.String()
}

// loadConfig loads config from an explicit path or searches the default locations.
// Returns the loaded config, the path it was loaded from (empty if not found), and any error.
func loadConfig(explicitPath string) (*config.Config, string, error) {
	if explicitPath != "" {
		cfg, err := config.Load(explicitPath)
		return cfg, explicitPath, err
	}
	for _, p := range config.DefaultPaths() {
		cfg, err := config.Load(p)
		if err != nil {
			return nil, "", err
		}
		if len(cfg.Datasources) > 0 || len(cfg.Datasets) > 0 {
			return cfg, p, nil
		}
	}
	return &config.Config{}, "", nil
}
