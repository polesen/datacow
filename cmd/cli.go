package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/polesen/datacow/internal/core/render"
)

// ttyRowCap is the default number of rows a query prints to a terminal. A pipe
// gets every row.
const ttyRowCap = 100

// stdoutIsTerminal is a seam for tests; the process uses the real stdout.
var stdoutIsTerminal = func() bool { return term.IsTerminal(os.Stdout.Fd()) }

// resolveFormat picks the output format: the flag value, or a table on a
// terminal and JSON lines when piped. Commands that only have the text formats
// (datasets, datasources) use this; query and export accept file formats too.
func resolveFormat(format string, isTerminal bool) (render.Format, error) {
	if format == "" {
		format = string(render.FormatJSONL)
		if isTerminal {
			format = string(render.FormatTable)
		}
	}
	parsed, err := render.ParseFormat(format)
	if err != nil {
		return "", usageErrorf("%v", err)
	}
	return parsed, nil
}

// outputFormat is a canonical output name, either a render format or an export
// file format.
type outputFormat string

// parseOutputFormat accepts the formats render writes and the formats export
// writes, so one -o flag covers both. The name is case-insensitive; the
// canonical constants stay lower-case.
func parseOutputFormat(name string) (outputFormat, error) {
	name = strings.ToLower(name)
	if _, err := render.ParseFormat(name); err == nil {
		return outputFormat(name), nil
	}
	if _, err := export.ParseFormat(name); err == nil {
		return outputFormat(name), nil
	}
	return "", usageErrorf("unknown output format %q (use table, json, jsonl, csv, tsv, or xlsx)", name)
}

// isExport reports whether the format is a file format written by export.
func (f outputFormat) isExport() bool {
	_, err := export.ParseFormat(string(f))
	return err == nil
}

// outputPolicy resolves the format and row cap from the flags and whether
// stdout is a terminal. A terminal gets a readable table capped at a screenful;
// a pipe gets JSON lines and no cap, so the run follows the data. A file format
// is never capped, because a truncated file is a broken file.
func outputPolicy(format string, limit int, limitSet, isTerminal bool) (outputFormat, *int, error) {
	if format == "" {
		format = string(render.FormatJSONL)
		if isTerminal {
			format = string(render.FormatTable)
		}
	}
	parsed, err := parseOutputFormat(format)
	if err != nil {
		return "", nil, err
	}
	rows, err := rowLimit(limit, limitSet, isTerminal && !parsed.isExport())
	if err != nil {
		return "", nil, err
	}
	return parsed, rows, nil
}

// rowLimit applies --limit. Without the flag, capOnTTY decides between a
// screenful and every row; --limit 0 means unlimited.
func rowLimit(limit int, limitSet, capOnTTY bool) (*int, error) {
	if !limitSet {
		if capOnTTY {
			rows := ttyRowCap
			return &rows, nil
		}
		return nil, nil
	}
	if limit < 0 {
		return nil, usageErrorf("--limit must be zero or greater")
	}
	if limit == 0 {
		return nil, nil
	}
	return &limit, nil
}

// parseFilters turns repeatable --filter values into query conditions. Values
// stay strings: the executor passes them as parameters.
func parseFilters(values []string) ([]dataset.Filter, error) {
	filters := make([]dataset.Filter, 0, len(values))
	for _, raw := range values {
		filter, err := parseFilter(raw)
		if err != nil {
			return nil, err
		}
		filters = append(filters, filter)
	}
	return filters, nil
}

func parseFilter(raw string) (dataset.Filter, error) {
	expr := strings.TrimSpace(raw)
	if expr == "" {
		return dataset.Filter{}, usageErrorf("--filter: empty expression")
	}
	opIndex, operator := firstOperator(expr)
	likeIndex, likeColumn, likeValue, hasLike := splitLike(expr)
	// LIKE wins when its column is a single token and " like " starts before
	// any comparison operator. That lets a pattern contain =, >, or <, while
	// "col=a like b" still parses as a comparison whose value contains " like ".
	if hasLike && (opIndex < 0 || likeIndex < opIndex) && !strings.ContainsAny(likeColumn, " \t") {
		return newFilter(likeColumn, "like", likeValue, raw)
	}
	if opIndex > 0 {
		column := strings.TrimSpace(expr[:opIndex])
		value := strings.TrimSpace(expr[opIndex+len(operator):])
		return newFilter(column, operator, value, raw)
	}
	return dataset.Filter{}, usageErrorf("--filter %q: expected column=value, column>value, column<value, or 'column like value'", raw)
}

// firstOperator finds the earliest comparison operator. On a tie it takes the
// longer one, so "a>=1" is >= rather than >.
func firstOperator(expr string) (int, string) {
	index, operator := -1, ""
	for _, candidate := range []string{">=", "<=", "=", ">", "<"} {
		i := strings.Index(expr, candidate)
		if i <= 0 {
			continue
		}
		if index < 0 || i < index || (i == index && len(candidate) > len(operator)) {
			index, operator = i, candidate
		}
	}
	return index, operator
}

// splitLike accepts "column like value" with any casing and reports where the
// " like " separator starts.
func splitLike(expr string) (int, string, string, bool) {
	index := strings.Index(strings.ToLower(expr), " like ")
	if index <= 0 {
		return 0, "", "", false
	}
	column := strings.TrimSpace(expr[:index])
	value := strings.TrimSpace(expr[index+len(" like "):])
	return index, column, value, true
}

func newFilter(column, operator, value, raw string) (dataset.Filter, error) {
	if column == "" {
		return dataset.Filter{}, usageErrorf("--filter %q: missing column", raw)
	}
	return dataset.Filter{Column: column, Operator: operator, Value: value}, nil
}

// parseSorts turns repeatable --sort values into order clauses. "col" ascends;
// "col:desc" descends.
func parseSorts(values []string) ([]dataset.Sort, error) {
	sorts := make([]dataset.Sort, 0, len(values))
	for _, raw := range values {
		column, direction, hasDirection := strings.Cut(strings.TrimSpace(raw), ":")
		column = strings.TrimSpace(column)
		if column == "" {
			return nil, usageErrorf("--sort %q: missing column", raw)
		}
		sort := dataset.Sort{Column: column}
		if hasDirection {
			switch strings.ToLower(strings.TrimSpace(direction)) {
			case "asc":
			case "desc":
				sort.Desc = true
			default:
				return nil, usageErrorf("--sort %q: direction must be asc or desc", raw)
			}
		}
		sorts = append(sorts, sort)
	}
	return sorts, nil
}

// parseParams turns repeatable --param values into a name→value map. Values
// stay strings: the executor passes them as parameters.
func parseParams(values []string) (map[string]any, error) {
	if len(values) == 0 {
		return nil, nil
	}
	params := make(map[string]any, len(values))
	for _, raw := range values {
		name, value, ok := strings.Cut(raw, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, usageErrorf("--param %q: expected name=value", raw)
		}
		params[name] = value
	}
	return params, nil
}

// parseColumns splits --columns on commas.
func parseColumns(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	columns := make([]string, 0, len(parts))
	for _, part := range parts {
		column := strings.TrimSpace(part)
		if column == "" {
			return nil, usageErrorf("--columns %q: empty column name", raw)
		}
		columns = append(columns, column)
	}
	return columns, nil
}

// cliConnection is one open, read-only connection plus what was needed to build
// it. Close releases the client and any log sinks.
type cliConnection struct {
	client      db.Client
	cfg         *config.Config
	datasource  string
	description string
	schemaOnly  bool
	close       func()
}

func (c *cliConnection) Close() { c.close() }

// selectedDatasource picks the datasource from --datasource, then
// DATACOW_DATASOURCE. An explicit empty flag is a usage error rather than a
// fallback to the environment.
func selectedDatasource(cmd *cobra.Command) (string, error) {
	name, _ := cmd.Flags().GetString("datasource") // error only if flag unregistered or wrong type, impossible here
	if cmd.Flags().Changed("datasource") {
		name = strings.TrimSpace(name)
		if name == "" {
			return "", usageErrorf("--datasource: empty datasource name")
		}
		return name, nil
	}
	return strings.TrimSpace(os.Getenv("DATACOW_DATASOURCE")), nil
}

// schemaQueryIntervalFlag returns the explicit --schema-query-interval value,
// or nil when the flag was not set. An explicit zero disables pacing.
func schemaQueryIntervalFlag(cmd *cobra.Command) (*time.Duration, error) {
	if !cmd.Flags().Changed("schema-query-interval") {
		return nil, nil
	}
	interval, _ := cmd.Flags().GetDuration("schema-query-interval") // error only if flag unregistered or wrong type, impossible here
	if interval < 0 {
		return nil, usageErrorf("--schema-query-interval must be zero or greater")
	}
	return &interval, nil
}

// openConnection resolves the connection target: --connection-string first,
// then --datasource, then DATACOW_DATASOURCE, then a single configured
// datasource. A run whose stdout is not a terminal never prompts for a
// password.
func openConnection(cmd *cobra.Command) (*cliConnection, error) {
	return openConnectionForDataset(cmd, "")
}

func openConnectionForDataset(cmd *cobra.Command, datasetName string) (*cliConnection, error) {
	connStr, _ := cmd.Flags().GetString("connection-string") // error only if flag unregistered or wrong type, impossible here
	configPath, _ := cmd.Flags().GetString("config")         // same
	queryLogPath, _ := cmd.Flags().GetString("query-log")    // same
	noAsk, _ := cmd.Flags().GetBool("no-ask")                // same
	schemaOnlyFlag, _ := cmd.Flags().GetBool("schema-only")  // same
	debugLogPath, _ := cmd.Flags().GetString("debug-log")    // same
	datasourceName, err := selectedDatasource(cmd)
	if err != nil {
		return nil, err
	}
	schemaQueryInterval, err := schemaQueryIntervalFlag(cmd)
	if err != nil {
		return nil, err
	}

	trace, closeTrace := openTraceLog(debugLogPath)
	cfg, _, err := loadConfig(configPath)
	if err != nil {
		closeTrace()
		return nil, fmt.Errorf("load config: %w", err)
	}
	if queryLogPath == "" {
		queryLogPath = cfg.QueryLog
	}
	sink, closeSink := openQueryLogSink(queryLogPath)
	cleanup := func() {
		closeSink()
		closeTrace()
	}

	target, err := resolveTargetForDataset(cfg, connStr, datasourceName, datasetName)
	if err != nil {
		cleanup()
		return nil, err
	}

	// A non-terminal run cannot show a password prompt, so fail with the
	// sources that were tried instead.
	noAsk = noAsk || !stdoutIsTerminal()
	raw, err := connectWithPrompt(target.label, target.dsn, target.cred, target.tls, noAsk, trace)
	if err != nil {
		cleanup()
		return nil, connectError(err)
	}

	schemaOnly := schemaOnlyFlag || target.schemaOnly
	interval := db.DefaultSchemaQueryInterval
	if target.schemaQueryInterval != nil {
		interval = *target.schemaQueryInterval
	}
	if schemaQueryInterval != nil {
		interval = *schemaQueryInterval
	}
	var wrapped db.Client = db.NewRateLimitedClient(raw, interval)
	if schemaOnly {
		wrapped = db.NewSchemaOnlyClient(wrapped)
	}
	queryLog := db.NewQueryLog()
	queryLog.Configure(target.label, sink)
	client := db.NewLoggingClient(wrapped, queryLog)
	return &cliConnection{
		client:      client,
		cfg:         cfg,
		datasource:  target.name,
		description: target.description,
		schemaOnly:  schemaOnly,
		close: func() {
			_ = client.Close()
			cleanup()
		},
	}, nil
}

type connectionTarget struct {
	name                string
	description         string
	label               string
	dsn                 string
	cred                db.CredentialSource
	tls                 *db.TLSConfig
	schemaOnly          bool
	schemaQueryInterval *time.Duration
}

func resolveTarget(cfg *config.Config, connStr, datasourceName string) (connectionTarget, error) {
	return resolveTargetForDataset(cfg, connStr, datasourceName, "")
}

func resolveTargetForDataset(cfg *config.Config, connStr, datasourceName, datasetName string) (connectionTarget, error) {
	namedSchemaOnly := config.SchemaOnlyDatasource(cfg.Datasources, datasourceName)
	var namedSchemaQueryInterval *time.Duration
	if interval, ok := config.SchemaQueryIntervalDatasource(cfg.Datasources, datasourceName); ok {
		namedSchemaQueryInterval = &interval
	}
	if connStr != "" {
		target := connectionTarget{
			label:               connectionLabel("", connStr),
			dsn:                 connStr,
			schemaOnly:          namedSchemaOnly,
			schemaQueryInterval: namedSchemaQueryInterval,
		}
		return target, nil
	}
	if datasourceName != "" {
		ds, ok := findDatasource(cfg, datasourceName)
		if !ok {
			return connectionTarget{}, unknownObjectError(unknownDatasourceErrorForDataset(cfg, datasourceName, datasetName))
		}
		return targetFromConfig(ds), nil
	}
	switch len(cfg.Datasources) {
	case 0:
		return connectionTarget{}, usageErrorf("no connection: pass --connection-string or configure a datasource")
	case 1:
		return targetFromConfig(cfg.Datasources[0]), nil
	default:
		if name := strings.TrimSpace(datasetName); name != "" {
			if candidates := datasourcesWithDataset(cfg, name); len(candidates) > 0 {
				return connectionTarget{}, usageErrorf("multiple datasources configured; pass --datasource or set DATACOW_DATASOURCE (%s) for dataset %q", strings.Join(candidates, ", "), name)
			}
		}
		return connectionTarget{}, usageErrorf("multiple datasources configured; pass --datasource or set DATACOW_DATASOURCE (%s)", datasourceNames(cfg))
	}
}

func findDatasource(cfg *config.Config, name string) (config.DatasourceConfig, bool) {
	for _, ds := range cfg.Datasources {
		if ds.Name == name {
			return ds, true
		}
	}
	return config.DatasourceConfig{}, false
}

// unknownDatasourceError names the missing datasource and what exists.
func unknownDatasourceError(cfg *config.Config, name string) error {
	return unknownDatasourceErrorForDataset(cfg, name, "")
}

func unknownDatasourceErrorForDataset(cfg *config.Config, name, datasetName string) error {
	configured := datasourceNames(cfg)
	if trimmed := strings.TrimSpace(datasetName); trimmed != "" {
		if candidates := datasourcesWithDataset(cfg, trimmed); len(candidates) > 0 {
			configured = strings.Join(candidates, ", ")
		}
	}
	if configured != "" {
		return fmt.Errorf("unknown datasource %q (configured: %s)", name, configured)
	}
	return fmt.Errorf("unknown datasource %q (no datasources configured)", name)
}

func datasourcesWithDataset(cfg *config.Config, datasetName string) []string {
	name := strings.TrimSpace(datasetName)
	if name == "" {
		return nil
	}
	var names []string
	for _, ds := range cfg.Datasources {
		for _, entry := range cfg.Datasets {
			if entry.Datasource != "" && entry.Datasource != ds.Name {
				continue
			}
			if entry.Name == name {
				names = append(names, ds.Name)
				break
			}
			found := false
			for _, p := range entry.Perspectives {
				if p.Name == name {
					found = true
					break
				}
			}
			if found {
				names = append(names, ds.Name)
				break
			}
		}
	}
	return names
}

func targetFromConfig(ds config.DatasourceConfig) connectionTarget {
	return connectionTarget{
		name:                ds.Name,
		description:         ds.Description,
		label:               ds.Name,
		dsn:                 ds.ConnectionString,
		cred:                credentialSource(ds),
		tls:                 tlsOptions(ds.TLS),
		schemaOnly:          ds.SchemaOnly,
		schemaQueryInterval: ds.SchemaQueryInterval,
	}
}

func datasourceNames(cfg *config.Config) string {
	names := make([]string, len(cfg.Datasources))
	for i, ds := range cfg.Datasources {
		names[i] = ds.Name
	}
	return strings.Join(names, ", ")
}

// openQueryLogSink opens path for JSON-line logging. A path that cannot be
// opened warns on stderr and disables logging; it never fails the run.
func openQueryLogSink(path string) (db.QuerySink, func()) {
	if path == "" {
		return nil, func() {}
	}
	expanded, err := expandHome(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "datacow: query log disabled: %v\n", err)
		return nil, func() {}
	}
	sink, err := db.NewFileSink(expanded)
	if err != nil {
		fmt.Fprintf(os.Stderr, "datacow: query log disabled: %v\n", err)
		return nil, func() {}
	}
	return sink, func() { _ = sink.Close() }
}

// maxArgs allows at most n positional arguments and reports the rest as usage.
func maxArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return usageErrorf("%s: expected at most %d argument(s), got %d", cmd.CommandPath(), n, len(args))
		}
		return nil
	}
}

func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageErrorf("%s: unexpected argument %q", cmd.CommandPath(), args[0])
	}
	return nil
}

// rootArgs rejects positional arguments because the root command starts the
// TUI and takes none. Without it Cobra reports an unknown subcommand through
// its legacy validator, whose error carries no exit status for main to map.
// SuggestionsFor keeps the "did you mean" hint without matching error text.
func rootArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	message := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
		message += "\n\nDid you mean this?\n\t" + strings.Join(suggestions, "\n\t")
	}
	return usageErrorf("%s", message)
}

// parentHelp prints a noun command's help when it is run without a verb.
func parentHelp(cmd *cobra.Command, _ []string) error { return cmd.Help() }
