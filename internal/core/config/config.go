package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Datasources []DatasourceConfig `yaml:"datasources"`
	Datasets    []DatasetConfig    `yaml:"datasets"`
	QueriesDir  string             `yaml:"queries_dir,omitempty"`
	QueryLog    string             `yaml:"query_log,omitempty"`
}

type DatasourceConfig struct {
	Name                string         `yaml:"name"`
	Description         string         `yaml:"description,omitempty"`
	ConnectionString    string         `yaml:"connection_string"`
	QueriesDir          string         `yaml:"queries_dir,omitempty"`
	SchemaOnly          bool           `yaml:"schema_only,omitempty"`
	SchemaQueryInterval *time.Duration `yaml:"schema_query_interval,omitempty"`
	PasswordEnv         string         `yaml:"password_env,omitempty"`
	PasswordFile        string         `yaml:"password_file,omitempty"`
	PasswordKeyring     string         `yaml:"password_keyring,omitempty"`
	CredentialHelper    []string       `yaml:"credential_helper,omitempty"`
	TLS                 *TLSConfig     `yaml:"tls,omitempty"`
}

// SchemaOnlyDatasource reports whether the named datasource is schema-only.
// An unknown name reports false.
func SchemaOnlyDatasource(datasources []DatasourceConfig, name string) bool {
	for _, ds := range datasources {
		if ds.Name == name {
			return ds.SchemaOnly
		}
	}
	return false
}

// SchemaQueryIntervalDatasource returns the schema query interval set on the
// named datasource and whether it was set. An explicit zero reports true.
func SchemaQueryIntervalDatasource(datasources []DatasourceConfig, name string) (time.Duration, bool) {
	for _, ds := range datasources {
		if ds.Name == name {
			if ds.SchemaQueryInterval == nil {
				return 0, false
			}
			return *ds.SchemaQueryInterval, true
		}
	}
	return 0, false
}

// TLSConfig is the vendor-neutral transport policy for a datasource. Mode is
// required when the block is present.
type TLSConfig struct {
	Mode       string `yaml:"mode"`
	RootCert   string `yaml:"root_cert,omitempty"`
	ClientCert string `yaml:"client_cert,omitempty"`
	ClientKey  string `yaml:"client_key,omitempty"`
	ServerName string `yaml:"server_name,omitempty"`
}

type DatasetConfig struct {
	Name         string              `yaml:"name"`
	Datasource   string              `yaml:"datasource,omitempty"`
	Table        string              `yaml:"table,omitempty"`
	SQL          string              `yaml:"sql,omitempty"`
	QueryFile    string              `yaml:"query_file,omitempty"`
	Variables    []VariableConfig    `yaml:"variables,omitempty"`
	Perspectives []PerspectiveConfig `yaml:"perspectives,omitempty"`

	// discovered marks a dataset found by scanning QueriesDir in Load. It is
	// never written to YAML; the file on disk stays the only record.
	discovered bool
}

// VariableConfig declares a named variable and its optional default value.
type VariableConfig struct {
	Name    string `yaml:"name"`
	Default any    `yaml:"default,omitempty"`
}

// variableNameRe matches a named-variable identifier: a letter or underscore
// followed by letters, digits, or underscores.
var variableNameRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// validVariableName reports whether name is a valid named-variable identifier.
func validVariableName(name string) bool {
	return variableNameRe.MatchString(name)
}

type PerspectiveConfig struct {
	Name    string         `yaml:"name"`
	Columns []string       `yaml:"columns,omitempty"`
	Filters []FilterConfig `yaml:"filters,omitempty"`
	Sort    []SortConfig   `yaml:"sort,omitempty"`
}

type FilterConfig struct {
	Column   string `yaml:"column"`
	Operator string `yaml:"operator"`
	Value    any    `yaml:"value"`
}

type SortConfig struct {
	Column string `yaml:"column"`
	Desc   bool   `yaml:"desc,omitempty"`
}

// Load reads and parses a config file. Returns empty Config if file does not exist.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Config{}, nil
		}
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	for _, ds := range cfg.Datasources {
		if ds.SchemaQueryInterval != nil && *ds.SchemaQueryInterval < 0 {
			return nil, fmt.Errorf("datasource %q: schema_query_interval must be zero or greater", ds.Name)
		}
		if err := validateCredentialSource(ds); err != nil {
			return nil, err
		}
		if err := validateTLS(ds); err != nil {
			return nil, err
		}
	}

	for _, ds := range cfg.Datasets {
		if ds.Name == "" {
			return nil, fmt.Errorf("dataset missing required field: name")
		}
		sources := 0
		for _, set := range []bool{ds.Table != "", ds.SQL != "", ds.QueryFile != ""} {
			if set {
				sources++
			}
		}
		if sources == 0 {
			return nil, fmt.Errorf("dataset %q: must specify one of table, sql, or query_file", ds.Name)
		}
		if sources > 1 {
			return nil, fmt.Errorf("dataset %q: table, sql, and query_file are mutually exclusive", ds.Name)
		}
		sqlBearing := ds.SQL != "" || ds.QueryFile != ""
		if sqlBearing && len(ds.Perspectives) > 0 {
			return nil, fmt.Errorf("dataset %q: perspectives are only supported on table datasets", ds.Name)
		}
		if len(ds.Variables) > 0 && !sqlBearing {
			return nil, fmt.Errorf("dataset %q: variables are only supported on sql datasets", ds.Name)
		}
		seen := make(map[string]bool, len(ds.Variables))
		for _, v := range ds.Variables {
			if !validVariableName(v.Name) {
				return nil, fmt.Errorf("dataset %q: invalid variable name %q", ds.Name, v.Name)
			}
			if seen[v.Name] {
				return nil, fmt.Errorf("dataset %q: duplicate variable name %q", ds.Name, v.Name)
			}
			seen[v.Name] = true
		}
		for _, p := range ds.Perspectives {
			if p.Name == "" {
				return nil, fmt.Errorf("dataset %q: perspective missing required field: name", ds.Name)
			}
		}
	}

	for i := range cfg.Datasets {
		ds := &cfg.Datasets[i]
		if ds.QueryFile == "" {
			continue
		}
		resolved, err := resolveConfigPath(path, ds.QueryFile)
		if err != nil {
			return nil, fmt.Errorf("dataset %q: query_file %q: %w", ds.Name, ds.QueryFile, err)
		}
		content, err := readQueryFile(ds.Name, ds.QueryFile, resolved)
		if err != nil {
			return nil, err
		}
		ds.SQL = content
	}

	for _, ds := range cfg.Datasources {
		if ds.QueriesDir == "" {
			continue
		}
		if err := discoverQueries(&cfg, path, ds.QueriesDir, ds.Name); err != nil {
			return nil, err
		}
	}
	if cfg.QueriesDir != "" {
		if err := discoverQueries(&cfg, path, cfg.QueriesDir, ""); err != nil {
			return nil, err
		}
	}

	return &cfg, nil
}

// resolveConfigPath expands a leading "~" or "~/" against the user's home
// directory and anchors a relative path at the directory holding the config
// file at configPath. Absolute paths pass through unchanged. An empty
// configPath anchors at "." because filepath.Dir("") is ".".
func resolveConfigPath(configPath, p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(p, "~")), nil
	}
	if filepath.IsAbs(p) {
		return p, nil
	}
	return filepath.Join(filepath.Dir(configPath), p), nil
}

// readQueryFile reads the query at resolved and returns its content verbatim.
// An unreadable file or content that is empty after trimming is an error
// naming the dataset and its configured query_file value.
func readQueryFile(datasetName, queryFile, resolved string) (string, error) {
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", fmt.Errorf("dataset %q: query_file %q: %w", datasetName, queryFile, err)
	}
	content := string(data)
	if strings.TrimSpace(content) == "" {
		return "", fmt.Errorf("dataset %q: query_file %q is empty", datasetName, queryFile)
	}
	return content, nil
}

func scopesOverlap(a, b string) bool {
	return a == "" || b == "" || a == b
}

func discoverQueries(cfg *Config, configPath, queriesDir, scope string) error {
	label := func(err error) error {
		if scope == "" {
			return fmt.Errorf("queries_dir %q: %w", queriesDir, err)
		}
		return fmt.Errorf("datasource %q: queries_dir %q: %w", scope, queriesDir, err)
	}
	dir, err := resolveConfigPath(configPath, queriesDir)
	if err != nil {
		return label(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return label(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".sql") {
			continue
		}
		stem := strings.TrimSuffix(name, ".sql")
		overlaps := false
		for _, existing := range cfg.Datasets {
			if existing.Name == stem && scopesOverlap(existing.Datasource, scope) {
				overlaps = true
				break
			}
		}
		if overlaps {
			continue
		}
		queryFile := filepath.Join(queriesDir, name)
		content, err := readQueryFile(stem, queryFile, filepath.Join(dir, name))
		if err != nil {
			return err
		}
		cfg.Datasets = append(cfg.Datasets, DatasetConfig{
			Name:       stem,
			Datasource: scope,
			QueryFile:  queryFile,
			SQL:        content,
			discovered: true,
		})
	}
	return nil
}

// validateCredentialSource rejects a datasource that names more than one place to
// find its password. A source that is configured but missing is a connect-time
// error, not a validation error.
func validateCredentialSource(ds DatasourceConfig) error {
	var set []string
	if ds.PasswordEnv != "" {
		set = append(set, "password_env")
	}
	if ds.PasswordFile != "" {
		set = append(set, "password_file")
	}
	if ds.PasswordKeyring != "" {
		set = append(set, "password_keyring")
	}
	if len(ds.CredentialHelper) > 0 {
		set = append(set, "credential_helper")
	}
	if len(set) > 1 {
		return fmt.Errorf("datasource %q: %s are mutually exclusive", ds.Name, strings.Join(set, " and "))
	}
	if ds.PasswordKeyring != "" {
		service, account, ok := strings.Cut(ds.PasswordKeyring, "/")
		if !ok || service == "" || account == "" {
			return fmt.Errorf("datasource %q: password_keyring must be service/account", ds.Name)
		}
	}
	if len(ds.CredentialHelper) > 0 && ds.CredentialHelper[0] == "" {
		return fmt.Errorf("datasource %q: credential_helper must start with a command", ds.Name)
	}
	return nil
}

func validateTLS(ds DatasourceConfig) error {
	if ds.TLS == nil {
		return nil
	}
	if isSQLiteConnStr(ds.ConnectionString) {
		return fmt.Errorf("datasource %q: tls is not supported for sqlite", ds.Name)
	}
	switch ds.TLS.Mode {
	case "disable", "require", "verify-full":
	default:
		return fmt.Errorf("datasource %q: tls.mode must be disable, require, or verify-full", ds.Name)
	}
	if ds.TLS.RootCert != "" && ds.TLS.Mode != "verify-full" {
		return fmt.Errorf("datasource %q: tls.root_cert requires tls.mode verify-full", ds.Name)
	}
	if (ds.TLS.ClientCert == "") != (ds.TLS.ClientKey == "") {
		return fmt.Errorf("datasource %q: tls.client_cert and tls.client_key must be set together", ds.Name)
	}
	return nil
}

func isSQLiteConnStr(cs string) bool {
	if strings.HasPrefix(cs, "postgres://") || strings.HasPrefix(cs, "postgresql://") ||
		strings.HasPrefix(cs, "mysql://") || strings.Contains(cs, "@tcp(") {
		return false
	}
	if cs == ":memory:" || strings.HasPrefix(cs, "sqlite:") || strings.HasPrefix(cs, "file:") {
		return true
	}
	switch strings.ToLower(filepath.Ext(cs)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	return false
}

// Save writes cfg to path atomically (write to .tmp, then rename).
// Creates parent directories as needed. Discovered datasets are skipped, and
// a dataset with a query_file keeps only the reference in YAML, never the SQL
// loaded from the file. The caller's Config is not modified.
func Save(path string, cfg *Config) error {
	sanitized := *cfg
	datasets := make([]DatasetConfig, 0, len(cfg.Datasets))
	for _, ds := range cfg.Datasets {
		if ds.discovered {
			continue
		}
		if ds.QueryFile != "" {
			ds.SQL = ""
		}
		datasets = append(datasets, ds)
	}
	sanitized.Datasets = datasets

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := yaml.Marshal(&sanitized)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	// WriteFile applies the mode only when it creates the file.
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename config: %w", err)
	}
	return nil
}

// AppendPerspective upserts a perspective under the given datasource+table in the YAML file at path.
// If no matching dataset entry exists, a minimal one is created.
// If a perspective with the same name already exists, it is replaced.
func AppendPerspective(path, datasource, tableName string, p PerspectiveConfig) error {
	cfg, err := Load(path)
	if err != nil {
		return err
	}

	// Find the matching DatasetConfig entry.
	idx := -1
	for i, ds := range cfg.Datasets {
		if ds.Table != tableName {
			continue
		}
		// Blank datasource matches any; otherwise must match exactly.
		if ds.Datasource == "" || ds.Datasource == datasource {
			idx = i
			break
		}
	}

	if idx < 0 {
		// No matching entry — create a minimal one.
		cfg.Datasets = append(cfg.Datasets, DatasetConfig{
			Name:       tableName,
			Datasource: datasource,
			Table:      tableName,
		})
		idx = len(cfg.Datasets) - 1
	}

	// Upsert the perspective by name.
	replaced := false
	for i, existing := range cfg.Datasets[idx].Perspectives {
		if existing.Name == p.Name {
			cfg.Datasets[idx].Perspectives[i] = p
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Datasets[idx].Perspectives = append(cfg.Datasets[idx].Perspectives, p)
	}

	return Save(path, cfg)
}

// UpdateDatasetSQL replaces the SQL of an existing KindDataset entry whose
// Name matches datasetName. A dataset backed by a query_file, explicit or
// discovered, writes the new SQL to that file and leaves the YAML untouched,
// so editing never inlines file SQL into the config. Any other SQL dataset
// keeps its SQL inline in YAML. Returns an error if no matching SQL-bearing
// dataset exists, if several matches would write to different targets, or
// if I/O fails.
func UpdateDatasetSQL(path, datasetName, newSQL string) error {
	cfg, err := Load(path)
	if err != nil {
		return err
	}
	idx := -1
	target := ""
	for i, ds := range cfg.Datasets {
		if ds.Name != datasetName || (ds.SQL == "" && ds.QueryFile == "") {
			continue
		}
		matchTarget := "inline"
		if ds.QueryFile != "" {
			matchTarget = "file:" + ds.QueryFile
		}
		if idx < 0 {
			idx = i
			target = matchTarget
			continue
		}
		if matchTarget != target {
			return fmt.Errorf("ambiguous dataset %q: multiple sql datasets with different targets", datasetName)
		}
	}
	if idx < 0 {
		return fmt.Errorf("dataset not found in config: %s", datasetName)
	}
	ds := cfg.Datasets[idx]
	if ds.QueryFile != "" {
		resolved, err := resolveConfigPath(path, ds.QueryFile)
		if err != nil {
			return fmt.Errorf("dataset %q: query_file %q: %w", ds.Name, ds.QueryFile, err)
		}
		if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
			return fmt.Errorf("dataset %q: query_file %q: %w", ds.Name, ds.QueryFile, err)
		}
		return writeFileAtomic(resolved, []byte(newSQL), 0o644)
	}
	cfg.Datasets[idx].SQL = newSQL
	return Save(path, cfg)
}

// writeFileAtomic writes data to path through a temp sibling and a rename, so
// a reader never sees a partially written file. Query files are not secrets,
// unlike the config file, so callers pass a plain mode such as 0644.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	// WriteFile applies the mode only when it creates the file.
	if err := os.Chmod(tmp, perm); err != nil {
		_ = os.Remove(tmp) // remove the temp file so a retry starts clean
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // remove the temp file so a retry starts clean
		return fmt.Errorf("rename %s: %w", path, err)
	}
	return nil
}

// UserConfigPath returns the canonical per-user config file path. An
// absolute XDG_CONFIG_HOME wins on every OS and gives
// $XDG_CONFIG_HOME/datacow/config.yaml; a relative or empty value is
// ignored. Without it, Windows uses %APPDATA%/datacow/config.yaml from
// os.UserConfigDir, and every other OS, including macOS, uses
// ~/.config/datacow/config.yaml from os.UserHomeDir. This path is the
// save target for a new per-user config, so it never returns the macOS
// Library path; that path appears only as a fallback search entry in
// DefaultPaths.
func UserConfigPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" && filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "datacow", "config.yaml"), nil
	}
	if runtime.GOOS == "windows" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "datacow", "config.yaml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "datacow", "config.yaml"), nil
}

// macOSFallbackPath returns the macOS Library config path for dir, which is
// the os.UserConfigDir result on darwin, and whether dir is that path at
// all. It is a pure helper so the darwin branch is testable on any host.
func macOSFallbackPath(goos, dir string) (string, bool) {
	if goos != "darwin" || dir == "" {
		return "", false
	}
	return filepath.Join(dir, "datacow", "config.yaml"), true
}

// DefaultPaths returns the search order for config files: ./datacow.yaml in
// the working directory first, then the canonical per-user path from
// UserConfigPath. On macOS it then adds the Library path
// (~/Library/Application Support/datacow/config.yaml) when it differs from
// the canonical path, so a config already saved there still loads. The
// Library entry is a read fallback only. UserConfigPath never returns it,
// so a config with no loaded file saves to the canonical path, while a
// config loaded from the fallback keeps the loaded path as its save
// target through the caller. The user entry is omitted when no per-user
// path can be determined.
func DefaultPaths() []string {
	paths := []string{"./datacow.yaml"}
	canonical := ""
	if userPath, err := UserConfigPath(); err == nil {
		canonical = userPath
		paths = append(paths, userPath)
	}
	if dir, err := os.UserConfigDir(); err == nil {
		if fallback, ok := macOSFallbackPath(runtime.GOOS, dir); ok && fallback != canonical {
			paths = append(paths, fallback)
		}
	}
	return paths
}
