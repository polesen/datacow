package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
)

const probeTimeout = 10 * time.Second

func newConfigInitCommand() *cobra.Command {
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a starter config file",
		Long: "Write a starter datacow.yaml at --config (default ./datacow.yaml).\n\n" +
			"After writing, it prints where it wrote the file and the config\n" +
			"search order: --config <path>, then ./datacow.yaml, then the\n" +
			"canonical per-user config path (see the --config flag help for\n" +
			"the exact paths; on macOS a Library fallback path follows it).\n" +
			"On a dry run the template goes to stdout and the would-write\n" +
			"path plus the same search order go to stderr.\n\n" +
			"On a terminal it can ask for a first datasource. A password typed\n" +
			"for probing is stored only where you choose (an env var by\n" +
			"default) and is never printed.\n\n" +
			"Datacow only reads a keychain item (`password_keyring:\n" +
			"service/account` in config). You create it with your OS tool:\n\n" +
			keyringCreateCommand(runtime.GOOS, "datacow", "prod") + "\n\n" +
			"The command prompts for the password, so the password is never\n" +
			"an argument.\n\n" +
			"With --connection-string it writes that datasource instead and\n" +
			"probes it read-only unless --no-probe is set: the first three\n" +
			"tables become active datasets.\n" +
			"A failed probe still writes the datasource, adds a redacted\n" +
			"note, and exits 0. Decline the questions, pass --no-ask, or run\n" +
			"without a terminal and init writes a commented template with a\n" +
			"Postgres, MySQL, and SQLite example instead. Refuses to\n" +
			"overwrite an existing file unless --force is set; --dry-run\n" +
			"prints the file and writes nothing.",
		Args: noArgs,
		RunE: runConfigInit,
	}
	initCmd.Flags().Bool("force", false, "overwrite an existing config file")
	initCmd.Flags().Bool("dry-run", false, "print the config without writing it")
	initCmd.Flags().String("name", "main", "name for the first datasource")
	initCmd.Flags().String("password-env", "", "env var holding the datasource password (written to the file and used by the probe)")
	initCmd.Flags().String("tls-mode", "", "TLS mode for the first datasource: disable, require, or verify-full")
	initCmd.Flags().Bool("no-probe", false, "skip the read-only probe; no datasets are added")
	return initCmd
}

func runConfigInit(cmd *cobra.Command, _ []string) error {
	connStr, _ := cmd.Flags().GetString("connection-string") // error only if flag unregistered or wrong type, impossible here
	configPath, _ := cmd.Flags().GetString("config")         // same
	noAsk, _ := cmd.Flags().GetBool("no-ask")                // same
	force, _ := cmd.Flags().GetBool("force")                 // same
	dryRun, _ := cmd.Flags().GetBool("dry-run")              // same
	name, _ := cmd.Flags().GetString("name")                 // same
	passwordEnv, _ := cmd.Flags().GetString("password-env")  // same
	tlsMode, _ := cmd.Flags().GetString("tls-mode")          // same
	noProbe, _ := cmd.Flags().GetBool("no-probe")            // same

	opts := configInitOptions{
		configPath:       configPath,
		connectionString: connStr,
		noAsk:            noAsk,
		force:            force,
		dryRun:           dryRun,
		name:             name,
		passwordEnv:      strings.TrimSpace(passwordEnv),
		tlsMode:          strings.ToLower(strings.TrimSpace(tlsMode)),
		noProbe:          noProbe,
	}

	// Questions need a terminal and clear runs. Anything else writes the
	// template-only file.
	var prompter configPrompter
	ttyAvailable := false
	if connStr == "" && !noAsk && !dryRun {
		if tty, closer, ok := openTTY(); ok {
			defer closer()
			prompter = &ttyPrompter{tty: tty, reader: bufio.NewReader(tty)}
			ttyAvailable = true
		}
	}
	return initConfig(cmd.OutOrStdout(), cmd.ErrOrStderr(), opts, prompter, ttyAvailable)
}

type configInitOptions struct {
	configPath       string
	connectionString string
	noAsk            bool
	force            bool
	dryRun           bool
	name             string
	passwordEnv      string
	tlsMode          string
	noProbe          bool
}

// configPrompter is the question seam. ask returns def on an empty line;
// askPassword hides its input and may return an empty password.
type configPrompter interface {
	ask(label, def string) (string, error)
	askPassword(label string) (string, error)
}

type ttyPrompter struct {
	tty    *os.File
	reader *bufio.Reader
}

func (p *ttyPrompter) ask(label, def string) (string, error) {
	if def != "" {
		if _, err := fmt.Fprintf(p.tty, "%s [%s]: ", label, def); err != nil {
			return "", fmt.Errorf("write prompt: %w", err)
		}
	} else if _, err := fmt.Fprintf(p.tty, "%s: ", label); err != nil {
		return "", fmt.Errorf("write prompt: %w", err)
	}
	line, err := p.reader.ReadString('\n')
	if line == "" && err != nil {
		return "", fmt.Errorf("read prompt %q: %w", label, err)
	}
	// A final line without a newline (EOF) is still a usable answer.
	value := strings.TrimSpace(line)
	if value == "" {
		return def, nil
	}
	return value, nil
}

func (p *ttyPrompter) askPassword(label string) (string, error) {
	if _, err := fmt.Fprintf(p.tty, "%s: ", label); err != nil {
		return "", fmt.Errorf("write password prompt: %w", err)
	}
	password, err := term.ReadPassword(p.tty.Fd())
	_, _ = fmt.Fprintln(p.tty) // move past the hidden input; a closed tty here changes nothing
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(password), nil
}

func initConfig(out, errOut io.Writer, opts configInitOptions, prompter configPrompter, ttyAvailable bool) error {
	path, err := resolveInitPath(opts.configPath)
	if err != nil {
		return err
	}
	if err := validateInitTLSMode(opts.tlsMode); err != nil {
		return err
	}
	if opts.passwordEnv != "" && !validEnvVarName(opts.passwordEnv) {
		return usageErrorf("--password-env %q is not a valid environment variable name", opts.passwordEnv)
	}
	name := strings.TrimSpace(opts.name)
	if name == "" {
		name = "main"
	}

	if !opts.dryRun && !opts.force {
		if _, err := os.Stat(path); err == nil {
			return usageErrorf("%s already exists; pass --force to overwrite it", path)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", path, err)
		}
	}

	var (
		ds            *templateDatasource
		probeDSN      string
		probePassword *string
		probeTLS      *db.TLSConfig
		probeCred     db.CredentialSource
	)
	switch {
	case opts.connectionString != "":
		ds = &templateDatasource{
			name:             name,
			connectionString: opts.connectionString,
			passwordEnv:      opts.passwordEnv,
			tlsMode:          opts.tlsMode,
		}
		probeDSN = opts.connectionString
		if isSQLiteDSN(probeDSN) {
			if opts.tlsMode != "" {
				return usageErrorf("--tls-mode is not supported for a sqlite connection string")
			}
			if opts.passwordEnv != "" {
				return usageErrorf("--password-env is not supported for a sqlite connection string")
			}
		}
		if opts.tlsMode != "" {
			probeTLS = &db.TLSConfig{Mode: db.TLSMode(opts.tlsMode)}
		}
		if opts.passwordEnv != "" {
			probeCred = db.CredentialSource{Env: opts.passwordEnv}
		}

	case prompter != nil && ttyAvailable && !opts.noAsk:
		result, declined, err := askDatasourceQuestions(prompter, name, opts.passwordEnv, opts.tlsMode)
		if err != nil {
			return err
		}
		if !declined {
			ds = result.ds
			probeDSN = result.probeDSN
			if result.password != "" {
				probePassword = &result.password
			}
			if ds.tlsMode != "" {
				probeTLS = &db.TLSConfig{Mode: db.TLSMode(ds.tlsMode), RootCert: ds.tlsRootCert}
			}
		}
	}

	var (
		tables   []string
		probeErr string
	)
	if ds != nil && !opts.noProbe {
		tables, probeErr = probeDatasource(probeDSN, probePassword, probeCred, probeTLS)
	}

	rendered := renderConfigTemplate(templateOptions{datasource: ds, tables: tables, probeErr: probeErr})
	if opts.dryRun {
		if _, err := io.WriteString(out, rendered); err != nil {
			return fmt.Errorf("write config template: %w", err)
		}
		if _, err := fmt.Fprintf(errOut, "dry-run: would write %s\n", path); err != nil {
			return fmt.Errorf("write dry-run note: %w", err)
		}
		if _, err := io.WriteString(errOut, configSearchOrderText()); err != nil {
			return fmt.Errorf("write config search order: %w", err)
		}
		return nil
	}
	if err := writeInitConfigFile(path, rendered); err != nil {
		return err
	}
	if _, err := config.Load(path); err != nil {
		return fmt.Errorf("validate %s: %w", path, err)
	}

	r := &reportWriter{w: out}
	r.printf("wrote %s\n", path)
	r.printf("%s", configSearchOrderText())
	if ds != nil && ds.passwordEnv != "" {
		if value, ok := os.LookupEnv(ds.passwordEnv); !ok || value == "" {
			r.printf("password_env %s is not set in this shell; run: export %s=...\n", ds.passwordEnv, ds.passwordEnv)
		}
	}
	if probeErr != "" {
		_, _ = fmt.Fprintf(errOut, "warning: probe failed: %s\n", probeErr) // best effort; the file is already written
	}
	return r.err
}

func resolveInitPath(configPath string) (string, error) {
	if configPath == "" {
		return "./datacow.yaml", nil
	}
	expanded, err := expandHome(configPath)
	if err != nil {
		return "", fmt.Errorf("config path: %w", err)
	}
	return expanded, nil
}

func validEnvVarName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

func validateInitTLSMode(mode string) error {
	switch mode {
	case "", "disable", "require", "verify-full":
		return nil
	default:
		return usageErrorf("--tls-mode %q: must be disable, require, or verify-full", mode)
	}
}

func isSQLiteDSN(dsn string) bool {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") ||
		strings.HasPrefix(dsn, "mysql://") || strings.Contains(dsn, "@tcp(") {
		return false
	}
	if dsn == ":memory:" || strings.HasPrefix(dsn, "sqlite:") || strings.HasPrefix(dsn, "file:") {
		return true
	}
	head, _, _ := strings.Cut(dsn, "?")
	switch strings.ToLower(filepath.Ext(head)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	return false
}

// interviewResult is what the questions produced: the datasource to write, the
// DSN to probe (which never carries an embedded password), and the password
// typed for probing (empty when none was given).
type interviewResult struct {
	ds       *templateDatasource
	probeDSN string
	password string
}

func askDatasourceQuestions(p configPrompter, name, passwordEnvFlag, tlsModeFlag string) (interviewResult, bool, error) {
	add, err := p.ask("Add a first datasource now?", "y/N")
	if err != nil {
		return interviewResult{}, false, err
	}
	switch strings.ToLower(strings.TrimSpace(add)) {
	case "y", "yes":
	default:
		return interviewResult{}, true, nil
	}

	kind, err := askDatabaseType(p)
	if err != nil {
		return interviewResult{}, false, err
	}
	if kind == "" {
		return interviewResult{}, true, nil
	}

	if kind == "sqlite" {
		if tlsModeFlag != "" {
			return interviewResult{}, false, usageErrorf("--tls-mode is not supported for sqlite")
		}
		if passwordEnvFlag != "" {
			return interviewResult{}, false, usageErrorf("--password-env is not supported for sqlite")
		}
		pathAnswer, err := p.ask("SQLite database file", "./app.db")
		if err != nil {
			return interviewResult{}, false, err
		}
		sqlitePath := strings.TrimSpace(pathAnswer)
		if sqlitePath == "" {
			sqlitePath = "./app.db"
		}
		if strings.ContainsAny(sqlitePath, "?#") {
			return interviewResult{}, false, usageErrorf("sqlite path must not contain '?' or '#'; use a plain file path")
		}
		dsn := buildDSN("sqlite", "", "", sqlitePath, "")
		return interviewResult{
			ds:       &templateDatasource{name: name, connectionString: dsn},
			probeDSN: dsn,
		}, false, nil
	}

	host, err := p.ask("Host", "localhost")
	if err != nil {
		return interviewResult{}, false, err
	}
	portDef := "5432"
	if kind == "mysql" {
		portDef = "3306"
	}
	port, err := p.ask("Port", portDef)
	if err != nil {
		return interviewResult{}, false, err
	}
	database, err := p.ask("Database", "")
	if err != nil {
		return interviewResult{}, false, err
	}
	database = strings.TrimSpace(database)
	if kind == "mysql" && strings.ContainsAny(database, "?/#") {
		return interviewResult{}, false, usageErrorf("mysql database name must not contain '?', '/', or '#'")
	}
	user, err := p.ask("User", "")
	if err != nil {
		return interviewResult{}, false, err
	}
	host, port, user = strings.TrimSpace(host), strings.TrimSpace(port), strings.TrimSpace(user)
	password, err := p.askPassword("Password")
	if err != nil {
		return interviewResult{}, false, err
	}

	probeDSN := buildDSN(kind, host, port, database, user)
	writtenDSN := probeDSN
	passwordEnv := ""
	switch {
	case passwordEnvFlag != "":
		passwordEnv = passwordEnvFlag
	case password != "":
		storage, err := askChoice(p, "Store password in", "env", "env", "embed", "none")
		if err != nil {
			return interviewResult{}, false, err
		}
		switch storage {
		case "env":
			def := defaultPasswordEnvName(name)
			varName, err := p.ask("Password env var name", def)
			if err != nil {
				return interviewResult{}, false, err
			}
			passwordEnv = strings.TrimSpace(varName)
			if passwordEnv == "" {
				passwordEnv = def
			}
			if !validEnvVarName(passwordEnv) {
				return interviewResult{}, false, usageErrorf("password env var name %q is not a valid environment variable name", passwordEnv)
			}
		case "embed":
			embedded, err := embedPassword(probeDSN, user, password)
			if err != nil {
				return interviewResult{}, false, fmt.Errorf("embed password: %w", err)
			}
			writtenDSN = embedded
		case "none":
		}
	}

	tlsMode := tlsModeFlag
	if tlsMode == "" {
		choice, err := askChoice(p, "TLS mode", "none", "none", "disable", "require", "verify-full")
		if err != nil {
			return interviewResult{}, false, err
		}
		if choice != "none" {
			tlsMode = choice
		}
	}
	tlsRootCert := ""
	if tlsMode == "verify-full" {
		rootCert, err := p.ask("TLS root certificate path (optional)", "")
		if err != nil {
			return interviewResult{}, false, err
		}
		tlsRootCert = strings.TrimSpace(rootCert)
	}

	return interviewResult{
		ds: &templateDatasource{
			name:             name,
			connectionString: writtenDSN,
			passwordEnv:      passwordEnv,
			tlsMode:          tlsMode,
			tlsRootCert:      tlsRootCert,
		},
		probeDSN: probeDSN,
		password: password,
	}, false, nil
}

func askDatabaseType(p configPrompter) (string, error) {
	for {
		answer, err := p.ask("Database type [postgres/mysql/sqlite]", "")
		if err != nil {
			return "", err
		}
		kind := strings.ToLower(strings.TrimSpace(answer))
		switch kind {
		case "":
			return "", nil
		case "postgres", "mysql", "sqlite":
			return kind, nil
		}
	}
}

func askChoice(p configPrompter, label, def string, choices ...string) (string, error) {
	fullLabel := label + " [" + strings.Join(choices, "/") + "]"
	for {
		answer, err := p.ask(fullLabel, def)
		if err != nil {
			return "", err
		}
		value := strings.ToLower(strings.TrimSpace(answer))
		if value == "" {
			value = def
		}
		for _, choice := range choices {
			if value == choice {
				return value, nil
			}
		}
	}
}

// buildDSN builds the probe DSN for an interviewed datasource. The password
// is never part of it. For sqlite, database is the file path.
func buildDSN(kind, host, port, database, user string) string {
	switch kind {
	case "postgres", "postgresql":
		return buildURLDSN("postgres", host, port, database, user)
	case "mysql":
		return buildURLDSN("mysql", host, port, database, user)
	case "sqlite":
		if database == ":memory:" || strings.HasPrefix(database, "file:") {
			return database
		}
		return "sqlite://" + database
	default:
		return ""
	}
}

func buildURLDSN(scheme, host, port, database, user string) string {
	u := &url.URL{Scheme: scheme}
	if user != "" {
		u.User = url.User(user)
	}
	switch {
	case host != "" && port != "":
		u.Host = net.JoinHostPort(host, port)
	case host != "":
		u.Host = host
	}
	if database != "" {
		u.Path = "/" + database
	}
	return u.String()
}

func embedPassword(dsn, user, password string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	u.User = url.UserPassword(user, password)
	return u.String(), nil
}

func defaultPasswordEnvName(datasourceName string) string {
	var b strings.Builder
	b.WriteString("DATACOW_")
	for _, r := range datasourceName {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 'a' + 'A')
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	b.WriteString("_PASSWORD")
	return b.String()
}

// probeDatasource connects read-only and lists tables. On any failure it
// returns a redacted one-line message instead of table names.
func probeDatasource(dsn string, password *string, cred db.CredentialSource, tlsCfg *db.TLSConfig) ([]string, string) {
	opts := db.ConnectOptions{Credential: cred, TLS: tlsCfg}
	typed := ""
	if password != nil && *password != "" {
		typed = *password
		opts.Password = password
	}
	envSecret := ""
	if cred.Env != "" {
		envSecret = os.Getenv(cred.Env)
	}
	client, err := db.ConnectWith(dsn, opts)
	if err != nil {
		return nil, redactProbeError(err, typed, dsn, envSecret)
	}
	defer func() { _ = client.Close() }() // a close error does not change the probe result

	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		return nil, redactProbeError(err, typed, dsn, envSecret)
	}
	entries, err := client.ListTables(ctx)
	if err != nil {
		return nil, redactProbeError(err, typed, dsn, envSecret)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names, ""
}

func redactProbeError(err error, password, dsn string, extraSecrets ...string) string {
	msg := err.Error()
	for _, secret := range append(probeSecrets(password, dsn), extraSecrets...) {
		for _, variant := range []string{secret, url.PathEscape(secret), url.QueryEscape(secret), userinfoEncoded(secret)} {
			if variant != "" {
				msg = strings.ReplaceAll(msg, variant, "xxxxx")
			}
		}
	}
	if redacted := db.RedactDSN(msg); redacted != "[connection string hidden]" {
		msg = redacted
	}
	joined := strings.Join(strings.Fields(msg), " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, joined)
}

// userinfoEncoded renders secret the way url.UserPassword encodes a password
// in a DSN authority, which differs from both PathEscape and QueryEscape.
func userinfoEncoded(secret string) string {
	rendered := (&url.URL{User: url.UserPassword("u", secret)}).String()
	colon := strings.IndexByte(rendered, ':')
	at := strings.LastIndexByte(rendered, '@')
	if colon < 0 || at <= colon {
		return ""
	}
	return rendered[colon+1 : at]
}

func probeSecrets(password, dsn string) []string {
	var secrets []string
	if password != "" {
		secrets = append(secrets, password)
	}
	if u, err := url.Parse(dsn); err == nil {
		if u.User != nil {
			if embedded, ok := u.User.Password(); ok && embedded != "" {
				secrets = append(secrets, embedded)
			}
		}
		if q := u.Query(); q.Has("password") {
			if embedded := q.Get("password"); embedded != "" {
				secrets = append(secrets, embedded)
			}
		}
	}
	if i := strings.LastIndex(dsn, "@tcp("); i >= 0 {
		if colon := strings.IndexByte(dsn[:i], ':'); colon >= 0 && colon+1 < i {
			secrets = append(secrets, dsn[colon+1:i])
		}
	}
	return secrets
}

func writeInitConfigFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	// WriteFile applies the mode only when it creates the file.
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp) // remove the temp file so a retry starts clean
		return fmt.Errorf("chmod config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // remove the temp file so a retry starts clean
		return fmt.Errorf("rename config: %w", err)
	}
	return nil
}

// templateDatasource is the one datasource init writes actively.
type templateDatasource struct {
	name             string
	connectionString string
	passwordEnv      string
	tlsMode          string
	tlsRootCert      string
}

// templateOptions carries everything renderConfigTemplate needs. A nil
// datasource renders the commented template.
type templateOptions struct {
	datasource *templateDatasource
	tables     []string
	probeErr   string
}

func renderConfigTemplate(opts templateOptions) string {
	var b strings.Builder
	dsName := "production"
	if opts.datasource != nil && strings.TrimSpace(opts.datasource.name) != "" {
		dsName = opts.datasource.name
	}

	b.WriteString("# Generated by `datacow config init`.\n")
	b.WriteString("#\n")
	b.WriteString("# Edit this file, then check it with `datacow config check`.\n")
	b.WriteString("# Uncomment a block and fill in your values, or write your own.\n")
	b.WriteString("# See docs/CONFIGURATION.md in the datacow repository for every key.\n")
	b.WriteString("\n")

	if opts.datasource != nil {
		writeActiveDatasource(&b, opts.datasource)
	} else {
		b.WriteString("# Example datasources. Uncomment `datasources:` and one entry,\n")
		b.WriteString("# fill in your values, and remove the examples you do not use.\n")
		b.WriteString(commentLines(templateDatasourcesBlock()))
		b.WriteString("# Passwords can also come from `password_keyring: service/account`\n")
		b.WriteString("# instead of `password_env` (set only one per datasource).\n")
		b.WriteString("# Create the item yourself, datacow only reads it: " + keyringCreateCommand(runtime.GOOS, "service", "account") + "\n")
	}
	b.WriteString("\n")

	activeTables := cappedTables(opts)
	if opts.datasource != nil && len(activeTables) == 0 && opts.probeErr != "" {
		sbPrintf(&b, "# Probe failed, so no datasets were added automatically: %s\n", flattenLine(opts.probeErr))
		b.WriteString("# The datasource above is still active; add datasets for it below.\n")
	}
	if len(activeTables) > 0 {
		b.WriteString("datasets:\n")
		seen := make(map[string]bool, len(activeTables))
		for _, table := range activeTables {
			sbPrintf(&b, "  - name: %s\n    datasource: %s\n    table: %s\n",
				yamlScalar(datasetNameForTable(table, seen)), yamlScalar(dsName), yamlScalar(table))
		}
		b.WriteString("\n")
		b.WriteString("# More examples. Uncomment one and keep it in the `datasets:` list\n")
		b.WriteString("# above. A `query_file:` dataset needs its .sql file to exist.\n")
		b.WriteString(commentLines(datasetExamplesBlock(dsName, false, false)))
	} else {
		b.WriteString("# Saved datasets. Uncomment `datasets:` and adapt an example.\n")
		b.WriteString("# A `query_file:` dataset needs its .sql file to exist.\n")
		b.WriteString(commentLines(datasetExamplesBlock(dsName, true, true)))
	}
	b.WriteString("\n")
	b.WriteString("# A top-level `queries_dir:` adds one dataset per .sql file in a\n")
	b.WriteString("# directory, named after the file:\n")
	b.WriteString("# queries_dir: queries\n")
	b.WriteString("#\n")
	b.WriteString("# To make a datasource schema-only (schema and catalog statistics,\n")
	b.WriteString("# no rows), add under its entry:\n")
	b.WriteString("#     schema_only: true\n")
	return b.String()
}

// keyringCreateCommand returns the prompt form of the OS tool command that
// creates the keychain item for service/account. The password never appears
// as an argument, so nothing lands in shell history or the process list.
func keyringCreateCommand(goos, service, account string) string {
	switch goos {
	case "darwin":
		return "security add-generic-password -U -s " + service + " -a " + account + " -w"
	case "windows":
		return "cmdkey /generic:" + service + ":" + account + " /user:" + account
	default:
		return "secret-tool store --label='" + service + " " + account + "' service " + service + " username " + account
	}
}

func writeActiveDatasource(b *strings.Builder, ds *templateDatasource) {
	b.WriteString("# A first datasource added by `datacow config init`.\n")
	b.WriteString("datasources:\n")
	sbPrintf(b, "  - name: %s\n    connection_string: %s\n", yamlScalar(ds.name), yamlScalar(ds.connectionString))
	if ds.passwordEnv != "" {
		sbPrintf(b, "    password_env: %s\n", yamlScalar(ds.passwordEnv))
	}
	if ds.tlsMode != "" {
		b.WriteString("    tls:\n")
		sbPrintf(b, "      mode: %s\n", yamlScalar(ds.tlsMode))
		if ds.tlsRootCert != "" {
			sbPrintf(b, "      root_cert: %s\n", yamlScalar(ds.tlsRootCert))
		}
	}
	b.WriteString("# Passwords can also come from one of these keys instead of\n")
	b.WriteString("# password_env (set only one per datasource):\n")
	b.WriteString("#   password_file: /path/to/password-file\n")
	b.WriteString("#   password_keyring: service/account\n")
	b.WriteString("# Create the item yourself, datacow only reads it: " + keyringCreateCommand(runtime.GOOS, "service", "account") + "\n")
	b.WriteString("#   credential_helper: [\"/usr/local/bin/print-password\"]\n")
}

func templateDatasourcesBlock() string {
	return "datasources:\n" +
		"  - name: production\n" +
		"    connection_string: postgres://user@db.example.com:5432/appdb\n" +
		"    password_env: DATACOW_PRODUCTION_PASSWORD\n" +
		"    tls:\n" +
		"      mode: verify-full\n" +
		"      root_cert: /path/to/ca.pem\n" +
		"  - name: reporting\n" +
		"    connection_string: mysql://user@db.example.com:3306/appdb\n" +
		"    password_env: DATACOW_REPORTING_PASSWORD\n" +
		"  - name: local\n" +
		"    connection_string: sqlite:///path/to/app.db\n"
}

// datasetExamplesBlock renders commented-ready dataset entries.
func datasetExamplesBlock(dsName string, includeTable, withKey bool) string {
	var b strings.Builder
	if withKey {
		b.WriteString("datasets:\n")
	}
	sep := ""
	entry := func(text string) {
		b.WriteString(sep)
		b.WriteString(text)
		sep = "\n"
	}
	if includeTable {
		entry(fmt.Sprintf("  - name: %s\n    datasource: %s\n    table: %s\n",
			yamlScalar("orders"), yamlScalar(dsName), yamlScalar("orders")))
	}
	entry(fmt.Sprintf("  - name: %s\n    datasource: %s\n    sql: %s\n    variables:\n      - name: %s\n        default: %s\n",
		yamlScalar("orders_by_status"), yamlScalar(dsName),
		yamlScalar("SELECT * FROM orders WHERE status = :status"),
		yamlScalar("status"), yamlScalar("shipped")))
	entry(fmt.Sprintf("  - name: %s\n    datasource: %s\n    query_file: %s\n",
		yamlScalar("big_report"), yamlScalar(dsName), yamlScalar("queries/big_report.sql")))
	entry(fmt.Sprintf("  - name: %s\n    datasource: %s\n    table: %s\n    perspectives:\n      - name: %s\n        columns: [%s, %s]\n        sort:\n          - column: %s\n            desc: true\n",
		yamlScalar("recent_orders"), yamlScalar(dsName), yamlScalar("orders"),
		yamlScalar("recent"), yamlScalar("id"), yamlScalar("created_at"), yamlScalar("created_at")))
	return b.String()
}

func cappedTables(opts templateOptions) []string {
	if opts.datasource == nil || len(opts.tables) == 0 {
		return nil
	}
	n := len(opts.tables)
	if n > 3 {
		n = 3
	}
	return opts.tables[:n]
}

func datasetNameForTable(table string, seen map[string]bool) string {
	var b strings.Builder
	for _, r := range table {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	base := b.String()
	if base == "" {
		base = "table"
	}
	name := base
	for suffix := 2; seen[name]; suffix++ {
		name = base + "-" + strconv.Itoa(suffix)
	}
	seen[name] = true
	return name
}

// yamlScalar renders s as a single-line YAML scalar, quoted whenever a plain
// scalar would change its value or type.
func yamlScalar(s string) string {
	data, err := yaml.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}
	out := strings.TrimSuffix(string(data), "\n")
	if strings.Contains(out, "\n") || strings.HasPrefix(out, "|") || strings.HasPrefix(out, ">") {
		return strconv.Quote(s)
	}
	return out
}

func commentLines(block string) string {
	lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	for i, line := range lines {
		if line == "" {
			lines[i] = "#"
		} else {
			lines[i] = "# " + line
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func flattenLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func sbPrintf(b *strings.Builder, format string, args ...any) {
	_, _ = fmt.Fprintf(b, format, args...) // a strings.Builder never fails
}
