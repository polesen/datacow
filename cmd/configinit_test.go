package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
)

// fakePrompter plays scripted answers in order.
type fakePrompter struct {
	answers   []string
	passwords []string
	labels    []string
}

func (f *fakePrompter) ask(label, def string) (string, error) {
	f.labels = append(f.labels, label)
	if len(f.answers) == 0 {
		return "", fmt.Errorf("no scripted answer for %q", label)
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	if strings.TrimSpace(answer) == "" {
		return def, nil
	}
	return answer, nil
}

func (f *fakePrompter) askPassword(label string) (string, error) {
	f.labels = append(f.labels, label)
	if len(f.passwords) == 0 {
		return "", fmt.Errorf("unexpected password prompt %q", label)
	}
	password := f.passwords[0]
	f.passwords = f.passwords[1:]
	return password, nil
}

func runInitForTest(t *testing.T, opts configInitOptions, prompter configPrompter, ttyAvailable bool) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := initConfig(&out, &errOut, opts, prompter, ttyAvailable)
	return out.String(), errOut.String(), err
}

func loadInitConfig(t *testing.T, path string) *config.Config {
	t.Helper()
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load written config: %v", err)
	}
	return cfg
}

func initTestDB(t *testing.T, statements ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("create db file: %v", err)
	}
	client, err := db.ConnectWritable("sqlite://" + path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	defer func() { _ = client.Close() }()
	for _, stmt := range statements {
		if _, err := client.Query(context.Background(), stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	return path
}

func TestConfigInit_TemplateOnly(t *testing.T) {
	root := t.TempDir()
	xdg := filepath.Join(root, "xdg")
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("APPDATA", filepath.Join(root, "appdata"))
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	out, errOut, err := runInitForTest(t, configInitOptions{configPath: path}, nil, false)
	if err != nil {
		t.Fatalf("init: %v (stderr: %s)", err, errOut)
	}
	if !strings.Contains(out, "wrote "+path) {
		t.Fatalf("stdout missing wrote line:\n%s", out)
	}
	for _, want := range []string{"config search order:", "--config <path>", "./datacow.yaml"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout missing %q in placements:\n%s", want, out)
		}
	}
	if wantUser := filepath.Join(xdg, "datacow", "config.yaml"); !strings.Contains(out, wantUser) {
		t.Fatalf("stdout missing user config path %q:\n%s", wantUser, out)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat written config: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config mode = %04o, want 0600", perm)
	}

	cfg := loadInitConfig(t, path)
	if len(cfg.Datasources) != 0 || len(cfg.Datasets) != 0 {
		t.Fatalf("template-only config loaded %d datasources and %d datasets, want none", len(cfg.Datasources), len(cfg.Datasets))
	}

	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	for _, want := range []string{
		"postgres://", "mysql://", "sqlite://",
		"password_env", "tls:", "verify-full",
		":status", "query_file:", "perspectives:",
		"queries_dir:", "schema_only: true",
	} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("template missing %q:\n%s", want, text)
		}
	}
}

func TestConfigInit_InteractiveDeclineIsTemplateOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	prompter := &fakePrompter{answers: []string{""}}
	_, errOut, err := runInitForTest(t, configInitOptions{configPath: path}, prompter, true)
	if err != nil {
		t.Fatalf("init: %v (stderr: %s)", err, errOut)
	}
	cfg := loadInitConfig(t, path)
	if len(cfg.Datasources) != 0 {
		t.Fatalf("declined run wrote %d datasources, want none", len(cfg.Datasources))
	}
	if len(prompter.labels) != 1 {
		t.Fatalf("decline asked %d questions (%v), want only the first", len(prompter.labels), prompter.labels)
	}
}

func TestConfigInit_InteractivePasswordStorage(t *testing.T) {
	const typedPassword = "s3cret-pw"
	cases := []struct {
		name        string
		storage     string
		wantDSN     string
		wantPWEnv   string
		extraAnswer string
	}{
		{
			name:        "env",
			storage:     "env",
			wantDSN:     "postgres://alice@127.0.0.1:1/appdb",
			wantPWEnv:   "DATACOW_MAIN_PASSWORD",
			extraAnswer: "",
		},
		{
			name:    "embed",
			storage: "embed",
			wantDSN: "postgres://alice:" + typedPassword + "@127.0.0.1:1/appdb",
		},
		{
			name:    "none",
			storage: "none",
			wantDSN: "postgres://alice@127.0.0.1:1/appdb",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "datacow.yaml")
			answers := []string{"yes", "postgres", "127.0.0.1", "1", "appdb", "alice", tc.storage}
			if tc.name == "env" {
				answers = append(answers, tc.extraAnswer)
			}
			answers = append(answers, "none")
			prompter := &fakePrompter{answers: answers, passwords: []string{typedPassword}}

			out, errOut, err := runInitForTest(t, configInitOptions{configPath: path}, prompter, true)
			if err != nil {
				t.Fatalf("init: %v (stderr: %s)", err, errOut)
			}
			if len(prompter.answers) != 0 || len(prompter.passwords) != 0 {
				t.Fatalf("unconsumed scripted answers %v, passwords %d", prompter.answers, len(prompter.passwords))
			}
			if !strings.Contains(errOut, "warning: probe failed:") {
				t.Fatalf("expected a probe warning on stderr:\n%s", errOut)
			}

			cfg := loadInitConfig(t, path)
			if len(cfg.Datasources) != 1 {
				t.Fatalf("loaded %d datasources, want 1", len(cfg.Datasources))
			}
			ds := cfg.Datasources[0]
			if ds.Name != "main" || ds.ConnectionString != tc.wantDSN || ds.PasswordEnv != tc.wantPWEnv {
				t.Fatalf("datasource = %+v, want name main, dsn %q, password_env %q", ds, tc.wantDSN, tc.wantPWEnv)
			}
			if len(cfg.Datasets) != 0 {
				t.Fatalf("failed probe added %d datasets, want none", len(cfg.Datasets))
			}

			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read config: %v", err)
			}
			combined := string(text) + out + errOut
			if tc.storage != "embed" && strings.Contains(combined, typedPassword) {
				t.Fatalf("typed password leaked into file or output on the %s path:\n%s", tc.storage, combined)
			}
			if tc.storage == "embed" && !strings.Contains(string(text), typedPassword) {
				t.Fatalf("embed choice lost the password from the written DSN:\n%s", text)
			}
			if !strings.Contains(string(text), "Probe failed") {
				t.Fatalf("redacted probe note missing from the file:\n%s", text)
			}
		})
	}
}

func TestConfigInit_InteractiveInvalidTypeReasks(t *testing.T) {
	dbPath := initTestDB(t, "CREATE TABLE widgets (id INTEGER PRIMARY KEY)")
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	prompter := &fakePrompter{answers: []string{"y", "oracle", "sqlite", dbPath}}
	_, errOut, err := runInitForTest(t, configInitOptions{configPath: path}, prompter, true)
	if err != nil {
		t.Fatalf("init: %v (stderr: %s)", err, errOut)
	}
	cfg := loadInitConfig(t, path)
	if len(cfg.Datasources) != 1 || cfg.Datasources[0].ConnectionString != "sqlite://"+dbPath {
		t.Fatalf("datasources = %+v, want one sqlite datasource", cfg.Datasources)
	}
	if len(cfg.Datasets) != 1 || cfg.Datasets[0].Table != "widgets" {
		t.Fatalf("datasets = %+v, want the probed widgets table", cfg.Datasets)
	}
}

func TestConfigInit_SQLiteConnectionStringProbesDatasets(t *testing.T) {
	dbPath := initTestDB(t,
		"CREATE TABLE alpha (id INTEGER PRIMARY KEY)",
		"CREATE TABLE beta (id INTEGER PRIMARY KEY)",
	)
	dsn := "sqlite://" + dbPath
	path := filepath.Join(t.TempDir(), "datacow.yaml")

	_, errOut, err := runInitForTest(t, configInitOptions{configPath: path, connectionString: dsn}, nil, false)
	if err != nil {
		t.Fatalf("init: %v (stderr: %s)", err, errOut)
	}
	if errOut != "" {
		t.Fatalf("unexpected stderr on a clean probe:\n%s", errOut)
	}

	cfg := loadInitConfig(t, path)
	if len(cfg.Datasources) != 1 {
		t.Fatalf("loaded %d datasources, want 1", len(cfg.Datasources))
	}
	ds := cfg.Datasources[0]
	if ds.Name != "main" || ds.ConnectionString != dsn {
		t.Fatalf("datasource = %+v, want main with %q", ds, dsn)
	}
	if len(cfg.Datasets) != 2 {
		t.Fatalf("loaded %d datasets, want the 2 probed tables: %+v", len(cfg.Datasets), cfg.Datasets)
	}
	tables := make(map[string]bool, len(cfg.Datasets))
	for _, dataset := range cfg.Datasets {
		tables[dataset.Table] = true
		if dataset.Datasource != "main" {
			t.Fatalf("dataset %q datasource = %q, want main", dataset.Name, dataset.Datasource)
		}
	}
	if !tables["alpha"] || !tables["beta"] {
		t.Fatalf("dataset tables = %v, want alpha and beta (%+v)", tables, cfg.Datasets)
	}
}

func TestConfigInit_RefusesOverwriteUnlessForce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	original := "# keep me\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := runInitForTest(t, configInitOptions{configPath: path}, nil, false)
	if err == nil {
		t.Fatal("expected init to refuse overwriting the existing file")
	}
	if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("refusal error = %q, want it to name the path and --force", err)
	}
	kept, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("read after refusal: %v", readErr)
	}
	if string(kept) != original {
		t.Fatalf("refused run changed the file:\n%s", kept)
	}

	if _, errOut, err := runInitForTest(t, configInitOptions{configPath: path, force: true}, nil, false); err != nil {
		t.Fatalf("forced init: %v (stderr: %s)", err, errOut)
	}
	replaced, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("read after force: %v", readErr)
	}
	if !strings.Contains(string(replaced), "Generated by") {
		t.Fatalf("forced init did not rewrite the file:\n%s", replaced)
	}
}

func TestConfigInit_DryRunWritesNothing(t *testing.T) {
	root := t.TempDir()
	xdg := filepath.Join(root, "xdg")
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("APPDATA", filepath.Join(root, "appdata"))
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	out, errOut, err := runInitForTest(t, configInitOptions{configPath: path, dryRun: true}, nil, false)
	if err != nil {
		t.Fatalf("dry-run init: %v", err)
	}
	if !strings.Contains(out, "Generated by") || !strings.Contains(out, "postgres://") {
		t.Fatalf("dry-run output is not the rendered template:\n%s", out)
	}
	if strings.Contains(out, "dry-run: would write") || strings.Contains(out, "config search order:") {
		t.Fatalf("dry-run stdout is not the pure template:\n%s", out)
	}
	if !strings.Contains(errOut, "dry-run: would write "+path) {
		t.Fatalf("stderr missing would-write line for %q:\n%s", path, errOut)
	}
	for _, want := range []string{"config search order:", "--config <path>", "./datacow.yaml"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr missing %q in placements:\n%s", want, errOut)
		}
	}
	if wantUser := filepath.Join(xdg, "datacow", "config.yaml"); !strings.Contains(errOut, wantUser) {
		t.Fatalf("stderr missing user config path %q:\n%s", wantUser, errOut)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("dry run left a file behind (stat err = %v)", err)
	}
}

func TestConfigInit_NoAskSkipsPrompter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	prompter := &fakePrompter{}
	_, _, err := runInitForTest(t, configInitOptions{configPath: path, noAsk: true}, prompter, true)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if len(prompter.labels) != 0 {
		t.Fatalf("--no-ask still prompted: %v", prompter.labels)
	}
	cfg := loadInitConfig(t, path)
	if len(cfg.Datasources) != 0 {
		t.Fatalf("--no-ask run wrote %d datasources, want template only", len(cfg.Datasources))
	}
}

func TestConfigInit_ProbeReadsPasswordEnv(t *testing.T) {
	opts := func(path string) configInitOptions {
		return configInitOptions{
			configPath:       path,
			connectionString: "postgres://alice@127.0.0.1:1/appdb",
			passwordEnv:      "DATACOW_INIT_PROBE_PW",
		}
	}

	t.Run("env set reaches the server", func(t *testing.T) {
		t.Setenv("DATACOW_INIT_PROBE_PW", "s3cret-pw")
		path := filepath.Join(t.TempDir(), "datacow.yaml")
		_, errOut, err := runInitForTest(t, opts(path), nil, false)
		if err != nil {
			t.Fatalf("init: %v", err)
		}
		if strings.Contains(errOut, "is empty or not set") {
			t.Fatalf("probe ignored the password_env value:\n%s", errOut)
		}
		if strings.Contains(errOut, "s3cret-pw") {
			t.Fatalf("probe warning leaked the env password:\n%s", errOut)
		}
		cfg := loadInitConfig(t, path)
		if len(cfg.Datasources) != 1 || cfg.Datasources[0].PasswordEnv != "DATACOW_INIT_PROBE_PW" {
			t.Fatalf("datasources = %+v, want password_env written", cfg.Datasources)
		}
	})

	t.Run("env unset is named", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "datacow.yaml")
		_, errOut, err := runInitForTest(t, opts(path), nil, false)
		if err != nil {
			t.Fatalf("init: %v", err)
		}
		if !strings.Contains(errOut, "DATACOW_INIT_PROBE_PW") || !strings.Contains(errOut, "is empty or not set") {
			t.Fatalf("probe warning does not name the missing env var:\n%s", errOut)
		}
	})
}

func TestConfigInit_InteractiveSQLiteRejectsTLSFlag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	prompter := &fakePrompter{answers: []string{"y", "sqlite"}}
	_, _, err := runInitForTest(t, configInitOptions{configPath: path, tlsMode: "require"}, prompter, true)
	if err == nil || !strings.Contains(err.Error(), "--tls-mode") {
		t.Fatalf("err = %v, want a --tls-mode usage error", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("rejected run left a file behind (stat err = %v)", statErr)
	}
}

func TestRedactProbeError_ScrubsEncodedPassword(t *testing.T) {
	secret := "a@b c:d"
	encoded := userinfoEncoded(secret)
	if encoded == "" || encoded == secret {
		t.Fatalf("userinfoEncoded(%q) = %q, want an encoded form", secret, encoded)
	}
	err := fmt.Errorf("dial failed for postgres://alice:%s@127.0.0.1:5432/appdb (raw %s)", encoded, secret)
	got := redactProbeError(err, secret, "postgres://alice@127.0.0.1:5432/appdb")
	if strings.Contains(got, secret) || strings.Contains(got, encoded) {
		t.Fatalf("redacted error still contains the password: %q", got)
	}
}

func TestYamlScalar_NewlineRoundTrips(t *testing.T) {
	for _, value := range []string{"\n", "a\nb", "plain", "true", "123"} {
		var back string
		if err := yaml.Unmarshal([]byte(yamlScalar(value)), &back); err != nil {
			t.Fatalf("yamlScalar(%q) does not parse: %v", value, err)
		}
		if back != value {
			t.Fatalf("yamlScalar(%q) round-trips to %q", value, back)
		}
	}
}

func TestConfigInit_InvalidPasswordEnvRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	_, _, err := runInitForTest(t, configInitOptions{
		configPath:       path,
		connectionString: "postgres://alice@127.0.0.1:1/appdb",
		passwordEnv:      "NOT A NAME",
		noProbe:          true,
	}, nil, false)
	if err == nil || !strings.Contains(err.Error(), "--password-env") {
		t.Fatalf("err = %v, want a --password-env usage error", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("rejected run left a file behind (stat err = %v)", statErr)
	}
}

func TestConfigInit_InteractiveMySQLDatabaseRejectsParams(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	prompter := &fakePrompter{answers: []string{"y", "mysql", "127.0.0.1", "3306", "appdb?tls=skip-verify"}}
	_, _, err := runInitForTest(t, configInitOptions{configPath: path}, prompter, true)
	if err == nil || !strings.Contains(err.Error(), "must not contain") {
		t.Fatalf("err = %v, want a database-name usage error", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("rejected run left a file behind (stat err = %v)", statErr)
	}
}

func TestKeyringCreateCommand(t *testing.T) {
	cases := []struct {
		name    string
		goos    string
		service string
		account string
		want    string
	}{
		{"darwin", "darwin", "datacow", "prod", "security add-generic-password -U -s datacow -a prod -w"},
		{"windows", "windows", "datacow", "prod", "cmdkey /generic:datacow:prod /user:prod"},
		{"linux", "linux", "datacow", "prod", "secret-tool store --label='datacow prod' service datacow username prod"},
		{"other GOOS falls back to secret-tool", "freebsd", "datacow", "prod", "secret-tool store --label='datacow prod' service datacow username prod"},
		{"darwin with other names", "darwin", "svc", "acct", "security add-generic-password -U -s svc -a acct -w"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := keyringCreateCommand(tc.goos, tc.service, tc.account); got != tc.want {
				t.Fatalf("keyringCreateCommand(%q, %q, %q) = %q, want %q", tc.goos, tc.service, tc.account, got, tc.want)
			}
		})
	}
}

func TestConfigInit_TemplateIncludesKeyringCreateCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	_, errOut, err := runInitForTest(t, configInitOptions{
		configPath:       path,
		connectionString: "postgres://alice@127.0.0.1:1/appdb",
		noProbe:          true,
	}, nil, false)
	if err != nil {
		t.Fatalf("init: %v (stderr: %s)", err, errOut)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	want := "# Create the item yourself, datacow only reads it: " + keyringCreateCommand(runtime.GOOS, "service", "account")
	if !strings.Contains(string(text), want) {
		t.Fatalf("template missing %q:\n%s", want, text)
	}
	if got := renderConfigTemplate(templateOptions{}); !strings.Contains(got, want) {
		t.Fatalf("example template missing %q:\n%s", want, got)
	}
}

func TestBuildDSN(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"postgres", buildDSN("postgres", "db.internal", "5432", "appdb", "alice"), "postgres://alice@db.internal:5432/appdb"},
		{"postgres no database", buildDSN("postgres", "db.internal", "5432", "", "alice"), "postgres://alice@db.internal:5432"},
		{"postgres no user", buildDSN("postgres", "db.internal", "5432", "appdb", ""), "postgres://db.internal:5432/appdb"},
		{"mysql", buildDSN("mysql", "localhost", "3306", "appdb", "alice"), "mysql://alice@localhost:3306/appdb"},
		{"sqlite absolute", buildDSN("sqlite", "", "", "/tmp/app.db", ""), "sqlite:///tmp/app.db"},
		{"sqlite relative", buildDSN("sqlite", "", "", "./app.db", ""), "sqlite://./app.db"},
		{"unknown kind", buildDSN("oracle", "h", "1521", "db", "u"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("buildDSN = %q, want %q", tc.got, tc.want)
			}
		})
	}
}
