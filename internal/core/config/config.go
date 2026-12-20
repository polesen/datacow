package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Datasources []DatasourceConfig `yaml:"datasources"`
	Datasets    []DatasetConfig    `yaml:"datasets"`
	QueryLog    string             `yaml:"query_log,omitempty"`
}

type DatasourceConfig struct {
	Name             string     `yaml:"name"`
	Description      string     `yaml:"description,omitempty"`
	ConnectionString string     `yaml:"connection_string"`
	SchemaOnly       bool       `yaml:"schema_only,omitempty"`
	PasswordEnv      string     `yaml:"password_env,omitempty"`
	PasswordFile     string     `yaml:"password_file,omitempty"`
	PasswordKeyring  string     `yaml:"password_keyring,omitempty"`
	CredentialHelper []string   `yaml:"credential_helper,omitempty"`
	TLS              *TLSConfig `yaml:"tls,omitempty"`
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
	Variables    []VariableConfig    `yaml:"variables,omitempty"`
	Perspectives []PerspectiveConfig `yaml:"perspectives,omitempty"`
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
		if ds.Table == "" && ds.SQL == "" {
			return nil, fmt.Errorf("dataset %q: must specify either table or sql", ds.Name)
		}
		if ds.Table != "" && ds.SQL != "" {
			return nil, fmt.Errorf("dataset %q: table and sql are mutually exclusive", ds.Name)
		}
		if ds.SQL != "" && len(ds.Perspectives) > 0 {
			return nil, fmt.Errorf("dataset %q: perspectives are only supported on table datasets", ds.Name)
		}
		if len(ds.Variables) > 0 && ds.SQL == "" {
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

	return &cfg, nil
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
// Creates parent directories as needed.
func Save(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := yaml.Marshal(cfg)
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
// Name matches datasetName, then atomically writes the config back to path.
// Returns an error if no matching SQL-bearing dataset exists or if I/O fails.
func UpdateDatasetSQL(path, datasetName, newSQL string) error {
	cfg, err := Load(path)
	if err != nil {
		return err
	}
	idx := -1
	for i, ds := range cfg.Datasets {
		if ds.Name == datasetName && ds.SQL != "" {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("dataset not found in config: %s", datasetName)
	}
	cfg.Datasets[idx].SQL = newSQL
	return Save(path, cfg)
}

// DefaultPaths returns the search order for config files.
func DefaultPaths() []string {
	home, _ := os.UserHomeDir()
	return []string{
		"./datacow.yaml",
		filepath.Join(home, ".datacow", "config.yaml"),
	}
}
