package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC: --schema-only refuses row data with exit 2 while schema commands keep
// working, and a datasource with schema_only: true refuses without the flag.
func TestAC_CLI15_SchemaOnly(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)

	t.Run("query refused", func(t *testing.T) {
		args := []string{"--schema-only", "--config", configPath, "--connection-string", dsn, "query", "users", "-o", "jsonl"}
		stdout, stderr, err := runCLI(t, args...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("query exit = %v (stderr %q), want exitUsage %d", err, stderr, exitUsage)
		}
		if !strings.Contains(stderr, "schema-only") && !strings.Contains(err.Error(), "schema-only") {
			t.Fatalf("query error does not name schema-only mode: stderr %q err %v", stderr, err)
		}
		if stdout != "" || strings.Contains(stdout, "Alice") {
			t.Fatalf("query printed rows in schema-only mode: %q", stdout)
		}
	})

	t.Run("export refused and creates no file", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "users.csv")
		args := []string{"--schema-only", "--config", configPath, "--connection-string", dsn, "export", "users", "--to", out}
		stdout, stderr, err := runCLI(t, args...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("export exit = %v (stderr %q), want exitUsage %d", err, stderr, exitUsage)
		}
		if !strings.Contains(stderr, "schema-only") && !strings.Contains(err.Error(), "schema-only") {
			t.Fatalf("export error does not name schema-only mode: stderr %q err %v", stderr, err)
		}
		if stdout != "" {
			t.Fatalf("export printed to stdout in schema-only mode: %q", stdout)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Fatalf("export created %s in schema-only mode (stat err %v)", out, statErr)
		}
	})

	t.Run("schema list still works", func(t *testing.T) {
		args := []string{"--schema-only", "--config", configPath, "--connection-string", dsn, "schema", "list", "-o", "json"}
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("schema list: %v\n%s", err, stderr)
		}
		if !strings.Contains(stdout, `"name": "members"`) {
			t.Fatalf("schema list missing members:\n%s", stdout)
		}
	})

	t.Run("datasets describe table still works", func(t *testing.T) {
		args := []string{"--schema-only", "--config", configPath, "--connection-string", dsn, "datasets", "describe", "members", "-o", "json"}
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("datasets describe: %v\n%s", err, stderr)
		}
		detail := decodeJSON[describeJSON](t, stdout)
		if detail.Name != "members" || len(detail.Columns) != 3 {
			t.Fatalf("describe members = %+v", detail)
		}
	})

	t.Run("connection string does not drop the datasource guard", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "guarded.yaml")
		writeConfig(t, path, "datasources:\n  - name: guarded\n    connection_string: "+dsn+"\n    schema_only: true\n")
		args := []string{"--config", path, "--datasource", "guarded", "--connection-string", dsn, "query", "users", "-o", "jsonl"}
		stdout, stderr, err := runCLI(t, args...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("query exit = %v (stderr %q), want exitUsage %d", err, stderr, exitUsage)
		}
		if strings.Contains(stdout, "Alice") {
			t.Fatalf("query printed rows despite the named datasource guard: %q", stdout)
		}
	})

	t.Run("config schema_only datasource refused without flag", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "guarded.yaml")
		writeConfig(t, path, "datasources:\n  - name: guarded\n    connection_string: "+dsn+"\n    schema_only: true\n")
		args := []string{"--config", path, "--datasource", "guarded", "query", "users", "-o", "jsonl"}
		stdout, stderr, err := runCLI(t, args...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("query exit = %v (stderr %q), want exitUsage %d", err, stderr, exitUsage)
		}
		if !strings.Contains(stderr, "schema-only") && !strings.Contains(err.Error(), "schema-only") {
			t.Fatalf("query error does not name schema-only mode: stderr %q err %v", stderr, err)
		}
		if strings.Contains(stdout, "Alice") {
			t.Fatalf("query printed rows for a schema-only datasource: %q", stdout)
		}
	})
}
