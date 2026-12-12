package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC: `export` writes a file from a positional name, --dataset, or
// DATACOW_DATASET, requires --to, and covers every output format.
func TestAC_CLI13_ExportCommand(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	t.Run("positional", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "users.csv")
		stdout, stderr, err := runCLI(t, append([]string{
			"export", "users", "--to", path, "--columns", "id,name", "--sort", "id", "--limit", "2",
		}, base...)...)
		if err != nil {
			t.Fatalf("export: %v\n%s", err, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want nothing", stdout)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := "id,name\n1,Alice\n2,Bob\n"
		if string(data) != want {
			t.Fatalf("file = %q, want %q", data, want)
		}
		noTempSiblings(t, dir)
	})

	t.Run("dataset flag", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "users.csv")
		_, stderr, err := runCLI(t, append([]string{
			"export", "--dataset", "users", "--to", path, "--columns", "id", "--sort", "id", "--limit", "1",
		}, base...)...)
		if err != nil {
			t.Fatalf("export: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "id\n1\n" {
			t.Fatalf("file = %q", data)
		}
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("DATACOW_DATASET", "users")
		path := filepath.Join(t.TempDir(), "users.csv")
		_, stderr, err := runCLI(t, append([]string{
			"export", "--to", path, "--columns", "id", "--sort", "id", "--limit", "1",
		}, base...)...)
		if err != nil {
			t.Fatalf("export: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "id\n1\n" {
			t.Fatalf("file = %q", data)
		}
	})

	t.Run("missing to is usage", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"export", "users"}, base...)...)
		if err == nil {
			t.Fatal("expected a usage error")
		}
		if code := exitCode(err); code != exitUsage {
			t.Fatalf("exit code = %d, want %d", code, exitUsage)
		}
		if !strings.Contains(stderr, "--to is required") {
			t.Fatalf("stderr:\n%s", stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want nothing", stdout)
		}
	})

	t.Run("empty to is usage", func(t *testing.T) {
		_, stderr, err := runCLI(t, append([]string{"export", "users", "--to", ""}, base...)...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("err = %v, want exit %d", err, exitUsage)
		}
		if !strings.Contains(stderr, "--to is required") {
			t.Fatalf("stderr:\n%s", stderr)
		}
	})

	t.Run("positional and dataset conflict", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out.csv")
		_, stderr, err := runCLI(t, append([]string{
			"export", "users", "--dataset", "orders", "--to", path,
		}, base...)...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("err = %v, want exit %d", err, exitUsage)
		}
		if !strings.Contains(stderr, "not both") {
			t.Fatalf("stderr:\n%s", stderr)
		}
	})

	t.Run("unknown extension is usage", func(t *testing.T) {
		_, stderr, err := runCLI(t, append([]string{"export", "users", "--to", "out.dat"}, base...)...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("err = %v, want exit %d", err, exitUsage)
		}
		if !strings.Contains(stderr, "table, json, jsonl, csv, tsv, or xlsx") {
			t.Fatalf("stderr does not list the formats:\n%s", stderr)
		}
	})

	t.Run("formats", func(t *testing.T) {
		formats := []struct {
			name  string
			file  string
			args  []string
			check func(t *testing.T, data []byte)
		}{
			{
				name: "table",
				file: "out.dat",
				args: []string{"-o", "table", "--columns", "id,kind", "--sort", "id", "--limit", "2"},
				check: func(t *testing.T, data []byte) {
					if !strings.HasPrefix(string(data), "id  kind") {
						t.Fatalf("not a table:\n%s", data)
					}
				},
			},
			{
				name: "json",
				file: "out.json",
				args: []string{"--columns", "id,kind", "--sort", "id", "--limit", "2"},
				check: func(t *testing.T, data []byte) {
					var rows []map[string]any
					if err := json.Unmarshal(data, &rows); err != nil {
						t.Fatalf("json: %v\n%s", err, data)
					}
					if len(rows) != 2 {
						t.Fatalf("rows = %d, want 2", len(rows))
					}
				},
			},
			{
				name:  "jsonl",
				file:  "out.jsonl",
				args:  []string{"--columns", "id,kind", "--sort", "id", "--limit", "2"},
				check: func(t *testing.T, data []byte) { assertJSONLines(t, data, 2) },
			},
			{
				name: "csv",
				file: "out.csv",
				args: []string{"--columns", "id,kind", "--sort", "id", "--limit", "2"},
				check: func(t *testing.T, data []byte) {
					if !strings.HasPrefix(string(data), "id,kind\n") {
						t.Fatalf("not csv:\n%s", data)
					}
				},
			},
			{
				name: "tsv",
				file: "out.tsv",
				args: []string{"--columns", "id,kind", "--sort", "id", "--limit", "2"},
				check: func(t *testing.T, data []byte) {
					if !strings.HasPrefix(string(data), "id\tkind\n") {
						t.Fatalf("not tsv:\n%q", data)
					}
				},
			},
			{
				name: "xlsx",
				file: "out.xlsx",
				args: []string{"--columns", "id,kind", "--sort", "id", "--limit", "2"},
				check: func(t *testing.T, data []byte) {
					if !strings.HasPrefix(string(data), "PK") {
						t.Fatalf("not a workbook: %q", data)
					}
				},
			},
		}
		for _, tt := range formats {
			t.Run(tt.name, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, tt.file)
				args := append([]string{"export", "events", "--to", path}, tt.args...)
				stdout, stderr, err := runCLI(t, append(args, base...)...)
				if err != nil {
					t.Fatalf("export: %v\n%s", err, stderr)
				}
				if stdout != "" {
					t.Fatalf("stdout = %q, want nothing", stdout)
				}
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				tt.check(t, data)
				noTempSiblings(t, dir)
			})
		}
	})

	t.Run("failed export keeps destination", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "out.jsonl")
		previous := "previous export\n"
		if err := os.WriteFile(path, []byte(previous), 0o644); err != nil {
			t.Fatal(err)
		}
		_, stderr, err := runCLI(t, append([]string{"export", "broken", "--to", path, "-o", "jsonl"}, base...)...)
		if err == nil {
			t.Fatal("expected the query to fail")
		}
		if code := exitCode(err); code != exitRuntime {
			t.Fatalf("exit code = %d, want %d", code, exitRuntime)
		}
		if !strings.Contains(stderr, "no_such_table") {
			t.Fatalf("stderr:\n%s", stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("destination was removed: %v", err)
		}
		if string(data) != previous {
			t.Fatalf("destination = %q, want the previous bytes", data)
		}
		noTempSiblings(t, dir)
	})

	t.Run("help shows the example", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "export", "--help")
		if err != nil {
			t.Fatalf("help: %v\n%s", err, stderr)
		}
		if !strings.Contains(stdout, "datacow export orders --to orders.csv") {
			t.Fatalf("help does not show the example:\n%s", stdout)
		}
	})
}
