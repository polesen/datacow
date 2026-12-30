package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeCheckConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckConfig_ReportsSourcesAndNeverSecrets(t *testing.T) {
	const secret = "sup3rsecret"
	t.Setenv("DATACOW_CHECK_PW", secret)

	path := writeCheckConfig(t, `
datasources:
  - name: prod
    connection_string: postgres://datacow@127.0.0.1:5432/app
    password_env: DATACOW_CHECK_PW
  - name: direct
    connection_string: postgres://datacow:`+secret+`@127.0.0.1:5432/app
  - name: lite
    connection_string: sqlite:///tmp/app.db
`)

	var out bytes.Buffer
	if err := checkConfig(&out, checkOptions{configPath: path}); err != nil {
		t.Fatalf("check: %v", err)
	}
	report := out.String()

	for _, want := range []string{
		"config: " + path,
		"prod",
		"driver:   postgres",
		"password: password_env DATACOW_CHECK_PW",
		"direct",
		"password: connection_string",
		"lite",
		"driver:   sqlite",
		"password: none",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, secret) {
		t.Fatalf("report contains the password:\n%s", report)
	}
}

func TestCheckConfig_MissingConfiguredSourceFails(t *testing.T) {
	path := writeCheckConfig(t, `
datasources:
  - name: broken
    connection_string: postgres://datacow@127.0.0.1:5432/app
    password_env: DATACOW_CHECK_MISSING
`)

	var out bytes.Buffer
	err := checkConfig(&out, checkOptions{configPath: path})
	if err == nil {
		t.Fatal("expected the check to fail")
	}
	if !strings.Contains(out.String(), "is empty or not set") {
		t.Fatalf("report does not name the missing source:\n%s", out.String())
	}
}

func TestCheckConfig_ConnectAttempt(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	path := writeCheckConfig(t, `
datasources:
  - name: live
    connection_string: `+dsn+`
`)

	var out bytes.Buffer
	if err := checkConfig(&out, checkOptions{configPath: path, connect: true}); err != nil {
		t.Fatalf("check: %v", err)
	}
	if !strings.Contains(out.String(), "connect:  ok") {
		t.Fatalf("report does not show a successful connect:\n%s", out.String())
	}
}

func TestCheckConfig_DefaultSearchFindsUserConfig(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	xdg := filepath.Join(root, "xdg")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("APPDATA", filepath.Join(root, "appdata"))
	t.Chdir(t.TempDir())

	// Absolute XDG_CONFIG_HOME is the canonical path on every OS.
	path := filepath.Join(xdg, "datacow", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`
datasources:
  - name: lite
    connection_string: sqlite:///tmp/app.db
`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := checkConfig(&out, checkOptions{}); err != nil {
		t.Fatalf("check: %v", err)
	}
	report := out.String()
	if !strings.HasPrefix(report, "config: "+path+"\n") {
		t.Fatalf("report does not start with the loaded user config %q:\n%s", path, report)
	}
	if !strings.Contains(report, "lite") {
		t.Fatalf("report missing datasource from user config:\n%s", report)
	}
}

func TestCheckConfig_ConnectionStringReportsNone(t *testing.T) {
	var out bytes.Buffer
	if err := checkConfig(&out, checkOptions{connStr: "sqlite:///tmp/app.db"}); err != nil {
		t.Fatalf("check: %v", err)
	}
	if !strings.HasPrefix(out.String(), "config: none (--connection-string)\n") {
		t.Fatalf("report does not start with the connection-string line:\n%s", out.String())
	}
}

func TestCheckConfig_NoFileReportsSearched(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	xdg := filepath.Join(root, "xdg")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("APPDATA", filepath.Join(root, "appdata"))
	t.Chdir(t.TempDir())

	// Absolute XDG_CONFIG_HOME is the canonical path on every OS. Darwin
	// also searches the Library fallback after it.
	searched := "./datacow.yaml, " + filepath.Join(xdg, "datacow", "config.yaml")
	if runtime.GOOS == "darwin" {
		searched += ", " + filepath.Join(home, "Library", "Application Support", "datacow", "config.yaml")
	}

	var out bytes.Buffer
	err := checkConfig(&out, checkOptions{})
	if err == nil || !strings.Contains(err.Error(), "no datasources configured") {
		t.Fatalf("err = %v, want no-datasources error", err)
	}
	if !strings.HasPrefix(out.String(), "config: none (searched: "+searched+")\n") {
		t.Fatalf("report does not start with the searched line:\n%s", out.String())
	}
}
