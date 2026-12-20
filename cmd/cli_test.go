package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	_ "modernc.org/sqlite"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
)

// writeSQLiteDB creates a SQLite file and runs stmts against it.
func writeSQLiteDB(t *testing.T, path string, stmts []string) {
	t.Helper()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	defer func() { _ = raw.Close() }()
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
}

// writeConfig writes body to a config file and returns its path.
func writeConfig(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// writeCLIFixture creates a SQLite database and a config file beside it, then
// returns the DSN and the config path.
func writeCLIFixture(t *testing.T) (dsn, configPath string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "cli.db")

	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, city TEXT, email TEXT)`,
		`INSERT INTO users VALUES (1, 'Alice', '東京', 'alice@example.com')`,
		`INSERT INTO users VALUES (2, 'Bob', NULL, NULL)`,
		`INSERT INTO users VALUES (3, 'Carol', '서울', 'carol@example.com')`,
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, status TEXT, total REAL)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY, kind TEXT)`,

		// Schema fixtures: a foreign key, an index, a view, and a table with no
		// primary key.
		`CREATE TABLE accounts (id INTEGER PRIMARY KEY, label TEXT NOT NULL)`,
		`CREATE TABLE members (
			id         INTEGER PRIMARY KEY,
			account_id INTEGER NOT NULL REFERENCES accounts(id),
			email      TEXT
		)`,
		`CREATE INDEX members_email_idx ON members(email)`,
		`CREATE TABLE audit_lines (body TEXT)`,
		`CREATE VIEW active_members AS SELECT id, email FROM members`,

		// A physical table shadowed by a configured SQL dataset of the same name.
		`CREATE TABLE shadowed (id INTEGER PRIMARY KEY, label TEXT)`,

		// Values that exercise CSV/TSV quoting and formula-like prefixes.
		`CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)`,
		`INSERT INTO notes VALUES (1, 'plain')`,
		`INSERT INTO notes VALUES (2, 'with, comma')`,
		`INSERT INTO notes VALUES (3, 'with "quote"')`,
		`INSERT INTO notes VALUES (4, 'line' || char(10) || 'break')`,
		`INSERT INTO notes VALUES (5, 'tab' || char(9) || 'sep')`,
		`INSERT INTO notes VALUES (6, '=1+1')`,
		`INSERT INTO notes VALUES (7, '+1')`,
		`INSERT INTO notes VALUES (8, '-1')`,
		`INSERT INTO notes VALUES (9, '@ref')`,
		`INSERT INTO notes VALUES (10, NULL)`,
	}
	for i := 1; i <= 150; i++ {
		stmts = append(stmts, fmt.Sprintf("INSERT INTO orders VALUES (%d, 'shipped', %d)", i, i))
	}
	for i := 1; i <= 1200; i++ {
		stmts = append(stmts, fmt.Sprintf("INSERT INTO events VALUES (%d, 'click')", i))
	}
	writeSQLiteDB(t, path, stmts)

	configPath = filepath.Join(dir, "datacow.yaml")
	writeConfig(t, configPath, `datasets:
  - name: recent_users
    sql: "SELECT id, name FROM users ORDER BY id"
  - name: broken
    sql: "SELECT * FROM no_such_table"
  - name: member_view_alias
    table: active_members
  - name: shadowed
    sql: "SELECT 1 AS marker"
  - name: users
    table: users
    perspectives:
      - name: active_users
        columns: [id, name]
        filters:
          - column: name
            operator: "="
            value: Alice
`)
	return "sqlite://" + path, configPath
}

// runCLI runs the root command with args and captured output.
func runCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	root := newRootCommand()
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), errOut.String(), err
}

// assertNoSecret fails when either stream contains the password.
func assertNoSecret(t *testing.T, stdout, stderr, secret string) {
	t.Helper()
	if strings.Contains(stdout, secret) {
		t.Fatalf("stdout leaks the password:\n%s", stdout)
	}
	if strings.Contains(stderr, secret) {
		t.Fatalf("stderr leaks the password:\n%s", stderr)
	}
}

// setTerminal overrides the stdout terminal seam for the rest of the test.
func setTerminal(t *testing.T, isTerminal bool) {
	t.Helper()
	previous := stdoutIsTerminal
	stdoutIsTerminal = func() bool { return isTerminal }
	t.Cleanup(func() { stdoutIsTerminal = previous })
}

// AC: query prints rows in the requested format with columns in query order.
func TestAC_CLI01_QueryOutput(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	t.Run("jsonl", func(t *testing.T) {
		args := append([]string{"query", "users", "-o", "jsonl", "--sort", "id"}, base...)
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		want := `{"id":1,"name":"Alice","city":"東京","email":"alice@example.com"}
{"id":2,"name":"Bob","city":null,"email":null}
{"id":3,"name":"Carol","city":"서울","email":"carol@example.com"}
`
		if stdout != want {
			t.Fatalf("stdout:\n%s\nwant:\n%s", stdout, want)
		}
	})

	t.Run("table", func(t *testing.T) {
		args := append([]string{"query", "users", "-o", "table", "--sort", "id", "--limit", "2"}, base...)
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if !strings.HasPrefix(stdout, "id  name   city  email\n") {
			t.Fatalf("missing header in:\n%s", stdout)
		}
		if !strings.Contains(stdout, "1   Alice  東京  alice@example.com") {
			t.Fatalf("missing first row in:\n%s", stdout)
		}
		if strings.Contains(stdout, "Carol") {
			t.Fatalf("limit 2 printed a third row:\n%s", stdout)
		}
	})

	t.Run("json", func(t *testing.T) {
		args := append([]string{"query", "recent_users", "-o", "json", "--limit", "1"}, base...)
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		want := "[\n  {\"id\":1,\"name\":\"Alice\"}\n]\n"
		if stdout != want {
			t.Fatalf("stdout:\n%s\nwant:\n%s", stdout, want)
		}
	})

	t.Run("datasets list", func(t *testing.T) {
		args := append([]string{"datasets", "list"}, base...)
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("datasets list: %v\n%s", err, stderr)
		}
		for _, want := range []string{"users", "table", "recent_users", "dataset", "active_users", "perspective"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("datasets list output missing %q:\n%s", want, stdout)
			}
		}
	})
}

// AC: an unknown name exits 3 and suggests a nearby name.
func TestAC_CLI02_UnknownNameExit3(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)

	_, stderr, err := runCLI(t, "query", "user", "--config", configPath, "--connection-string", dsn)
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := exitCode(err); got != exitUnknownObject {
		t.Fatalf("exit code = %d, want %d", got, exitUnknownObject)
	}
	if !strings.Contains(err.Error(), `did you mean`) || !strings.Contains(stderr, "users") {
		t.Fatalf("error does not suggest users: %v\n%s", err, stderr)
	}
}

// AC: datasources list and describe read config without connecting, print no
// password, and can ping when asked.
func TestAC_CLI11_Datasources(t *testing.T) {
	dsn, _ := writeCLIFixture(t)
	const secret = "sup3rsecret"
	configPath := writeConfig(t, filepath.Join(t.TempDir(), "datasources.yaml"), fmt.Sprintf(`datasources:
  - name: prod
    connection_string: "postgres://datacow:%s@127.0.0.1:5432/app"
  - name: local
    connection_string: "%s"
`, secret, dsn))
	setTerminal(t, false)

	t.Run("list", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "datasources", "list", "--config", configPath, "-o", "json")
		if err != nil {
			t.Fatalf("datasources list: %v\n%s", err, stderr)
		}
		for _, want := range []string{
			`"name":"prod"`, `"driver":"postgres"`, `"address":"127.0.0.1:5432"`, `"database":"app"`,
			`"name":"local"`, `"driver":"sqlite"`,
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("list output missing %s:\n%s", want, stdout)
			}
		}
		if strings.Contains(stdout, secret) {
			t.Fatalf("list printed the password:\n%s", stdout)
		}
	})

	t.Run("describe", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "datasources", "describe", "prod", "--config", configPath, "-o", "json")
		if err != nil {
			t.Fatalf("datasources describe: %v\n%s", err, stderr)
		}
		for _, want := range []string{
			`"driver":"postgres"`, `"address":"127.0.0.1:5432"`, `"database":"app"`,
			`"user":"datacow"`, `"password":"connection_string"`, `"tls":"driver default"`,
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("describe output missing %s:\n%s", want, stdout)
			}
		}
		if strings.Contains(stdout, `"connect":`) {
			t.Errorf("describe connected without --connect:\n%s", stdout)
		}
		if strings.Contains(stdout, secret) {
			t.Fatalf("describe printed the password:\n%s", stdout)
		}
	})

	t.Run("describe connect", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "datasources", "describe", "local", "--config", configPath, "--connect", "-o", "jsonl")
		if err != nil {
			t.Fatalf("datasources describe --connect: %v\n%s", err, stderr)
		}
		if !strings.Contains(stdout, `"connect":"ok"`) {
			t.Fatalf("describe --connect did not report success:\n%s", stdout)
		}
	})

	t.Run("malformed target never leaks", func(t *testing.T) {
		leak := writeConfig(t, filepath.Join(t.TempDir(), "leak.yaml"), fmt.Sprintf(`datasources:
  - name: prod
    connection_string: "mysql://datacow:%s@127.0.0.1:bad/app"
`, secret))

		t.Run("list reports a redacted error", func(t *testing.T) {
			stdout, stderr, err := runCLI(t, "datasources", "list", "--config", leak, "-o", "json")
			if err != nil {
				t.Fatalf("list: %v\n%s", err, stderr)
			}
			if !strings.Contains(stdout, `"error":"`) || !strings.Contains(stdout, "xxxxx") {
				t.Fatalf("list did not report the redacted error:\n%s", stdout)
			}
			assertNoSecret(t, stdout, stderr, secret)
		})

		t.Run("describe", func(t *testing.T) {
			stdout, stderr, err := runCLI(t, "datasources", "describe", "prod", "--config", leak, "-o", "json")
			if err == nil {
				t.Fatal("expected the inspect error")
			}
			if !strings.Contains(stdout, "xxxxx") {
				t.Fatalf("describe did not show the redacted error:\n%s", stdout)
			}
			assertNoSecret(t, stdout, stderr, secret)
		})

		t.Run("config check", func(t *testing.T) {
			stdout, stderr, err := runCLI(t, "config", "check", "--config", leak)
			if err == nil {
				t.Fatal("expected config check to fail")
			}
			if !strings.Contains(stdout, "xxxxx") {
				t.Fatalf("config check did not show the redacted error:\n%s", stdout)
			}
			assertNoSecret(t, stdout, stderr, secret)
		})

		t.Run("connect failure exits 4", func(t *testing.T) {
			stdout, stderr, err := runCLI(t, "datasources", "describe", "prod", "--config", leak, "--connect", "-o", "json")
			if err == nil || exitCode(err) != exitConnect {
				t.Fatalf("got %v, want exit %d", err, exitConnect)
			}
			assertNoSecret(t, stdout, stderr, secret)
		})
	})

	t.Run("ad-hoc", func(t *testing.T) {
		list, stderr, err := runCLI(t, "datasources", "list", "--connection-string", dsn, "-o", "json")
		if err != nil {
			t.Fatalf("ad-hoc list: %v\n%s", err, stderr)
		}
		if !strings.Contains(list, `"name":"connection-string"`) || !strings.Contains(list, `"driver":"sqlite"`) {
			t.Fatalf("ad-hoc list output:\n%s", list)
		}
		describe, stderr, err := runCLI(t, "datasources", "describe", "--connection-string", dsn, "-o", "json")
		if err != nil {
			t.Fatalf("ad-hoc describe: %v\n%s", err, stderr)
		}
		if !strings.Contains(describe, `"name":"connection-string"`) {
			t.Fatalf("ad-hoc describe output:\n%s", describe)
		}
	})

	t.Run("unknown name exits 3", func(t *testing.T) {
		_, _, err := runCLI(t, "datasources", "describe", "nope", "--config", configPath)
		if err == nil || exitCode(err) != exitUnknownObject {
			t.Fatalf("got %v, want exit %d", err, exitUnknownObject)
		}
	})

	t.Run("empty name exits 2", func(t *testing.T) {
		_, _, err := runCLI(t, "datasources", "describe", "--config", configPath)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d", err, exitUsage)
		}
	})

	t.Run("empty config", func(t *testing.T) {
		empty := writeConfig(t, filepath.Join(t.TempDir(), "empty.yaml"), "")
		stdout, stderr, err := runCLI(t, "datasources", "list", "--config", empty, "-o", "json")
		if err != nil {
			t.Fatalf("empty list: %v\n%s", err, stderr)
		}
		if stdout != "[]\n" {
			t.Fatalf("empty list = %q, want []", stdout)
		}
	})
}

// AC: query takes its name from the positional, --dataset, or DATACOW_DATASET,
// and DATACOW_DATASOURCE selects the connection below the flag.
func TestAC_CLI12_QueryContext(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	firstRow := func(t *testing.T, args ...string) string {
		t.Helper()
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v\n%s", err, stderr)
		}
		return strings.SplitN(stdout, "\n", 2)[0]
	}

	t.Run("flag", func(t *testing.T) {
		row := firstRow(t, append([]string{"query", "--dataset", "users", "-o", "jsonl", "--limit", "1"}, base...)...)
		if !strings.HasPrefix(row, `{"id":1,"name":"Alice"`) {
			t.Fatalf("row = %q, want Alice", row)
		}
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("DATACOW_DATASET", "users")
		row := firstRow(t, append([]string{"query", "-o", "jsonl", "--limit", "1"}, base...)...)
		if !strings.HasPrefix(row, `{"id":1,"name":"Alice"`) {
			t.Fatalf("row = %q, want Alice", row)
		}
	})

	t.Run("flag beats environment", func(t *testing.T) {
		t.Setenv("DATACOW_DATASET", "orders")
		row := firstRow(t, append([]string{"query", "--dataset", "users", "-o", "jsonl", "--limit", "1"}, base...)...)
		if !strings.HasPrefix(row, `{"id":1,"name":"Alice"`) {
			t.Fatalf("row = %q, want Alice", row)
		}
	})

	t.Run("positional beats environment", func(t *testing.T) {
		t.Setenv("DATACOW_DATASET", "orders")
		row := firstRow(t, append([]string{"query", "users", "-o", "jsonl", "--limit", "1"}, base...)...)
		if !strings.HasPrefix(row, `{"id":1,"name":"Alice"`) {
			t.Fatalf("row = %q, want Alice", row)
		}
	})

	t.Run("positional and flag conflict", func(t *testing.T) {
		_, _, err := runCLI(t, append([]string{"query", "users", "--dataset", "orders"}, base...)...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d", err, exitUsage)
		}
	})

	t.Run("no name is usage", func(t *testing.T) {
		t.Setenv("DATACOW_DATASET", "")
		_, stderr, err := runCLI(t, append([]string{"query"}, base...)...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d", err, exitUsage)
		}
		if !strings.Contains(stderr, "DATACOW_DATASET") {
			t.Fatalf("stderr = %q, want the env var named", stderr)
		}
	})

	t.Run("datasource environment and precedence", func(t *testing.T) {
		dir := t.TempDir()
		dsnA := "sqlite://" + filepath.Join(dir, "a.db")
		dsnB := "sqlite://" + filepath.Join(dir, "b.db")
		writeSQLiteDB(t, strings.TrimPrefix(dsnA, "sqlite://"), []string{"CREATE TABLE only_a (id INTEGER)"})
		writeSQLiteDB(t, strings.TrimPrefix(dsnB, "sqlite://"), []string{"CREATE TABLE only_b (id INTEGER)"})
		multi := writeConfig(t, filepath.Join(dir, "multi.yaml"), fmt.Sprintf(`datasources:
  - name: a
    connection_string: "%s"
  - name: b
    connection_string: "%s"
`, dsnA, dsnB))

		t.Run("environment selects", func(t *testing.T) {
			t.Setenv("DATACOW_DATASOURCE", "b")
			_, stderr, err := runCLI(t, "query", "only_b", "--config", multi, "-o", "jsonl")
			if err != nil {
				t.Fatalf("query only_b: %v\n%s", err, stderr)
			}
		})

		t.Run("flag beats environment", func(t *testing.T) {
			t.Setenv("DATACOW_DATASOURCE", "b")
			_, stderr, err := runCLI(t, "query", "only_a", "--datasource", "a", "--config", multi, "-o", "jsonl")
			if err != nil {
				t.Fatalf("query only_a: %v\n%s", err, stderr)
			}
		})

		t.Run("connection string beats environment", func(t *testing.T) {
			t.Setenv("DATACOW_DATASOURCE", "b")
			_, stderr, err := runCLI(t, "query", "only_a", "--connection-string", dsnA, "--config", multi, "-o", "jsonl")
			if err != nil {
				t.Fatalf("query only_a: %v\n%s", err, stderr)
			}
		})

		t.Run("unknown environment datasource exits 3", func(t *testing.T) {
			t.Setenv("DATACOW_DATASOURCE", "nope")
			_, _, err := runCLI(t, "query", "only_a", "--config", multi, "-o", "jsonl")
			if err == nil || exitCode(err) != exitUnknownObject {
				t.Fatalf("got %v, want exit %d", err, exitUnknownObject)
			}
		})

		t.Run("no selection exits 2", func(t *testing.T) {
			t.Setenv("DATACOW_DATASOURCE", "")
			_, _, err := runCLI(t, "query", "only_a", "--config", multi, "-o", "jsonl")
			if err == nil || exitCode(err) != exitUsage {
				t.Fatalf("got %v, want exit %d", err, exitUsage)
			}
		})

		t.Run("empty flag is usage and does not fall back to env", func(t *testing.T) {
			t.Setenv("DATACOW_DATASOURCE", "b")
			for _, value := range []string{"", "   "} {
				_, stderr, err := runCLI(t, "query", "only_b", "--datasource", value, "--config", multi, "-o", "jsonl")
				if err == nil || exitCode(err) != exitUsage {
					t.Fatalf("--datasource %q: got %v, want exit %d", value, err, exitUsage)
				}
				if !strings.Contains(stderr, "empty datasource name") {
					t.Fatalf("--datasource %q stderr = %q", value, stderr)
				}
			}
		})
	})
}

// AC: a config dataset whose SQL ends in a semicolon runs like the same SQL
// without one.
func TestAC_CLI14_SQLDatasetTrailingSemicolon(t *testing.T) {
	dsn, _ := writeCLIFixture(t)
	configPath := writeConfig(t, filepath.Join(t.TempDir(), "datacow.yaml"), `datasets:
  - name: terminated_users
    sql: "SELECT id, name FROM users ORDER BY id;"
`)
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, "query", "terminated_users", "-o", "jsonl",
		"--config", configPath, "--connection-string", dsn)
	if err != nil {
		t.Fatalf("query: %v\n%s", err, stderr)
	}
	want := `{"id":1,"name":"Alice"}
{"id":2,"name":"Bob"}
{"id":3,"name":"Carol"}
`
	if stdout != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
}

// AC: a terminal gets a table capped at 100 rows; a pipe gets every row as JSONL.
func TestAC_CLI03_TTYPipePolicy(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"query", "orders", "--config", configPath, "--connection-string", dsn}

	t.Run("piped", func(t *testing.T) {
		setTerminal(t, false)
		stdout, stderr, err := runCLI(t, base...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
		if len(lines) != 150 {
			t.Fatalf("piped rows = %d, want 150", len(lines))
		}
		if !strings.HasPrefix(lines[0], `{"id":1,"status":"shipped"`) {
			t.Fatalf("piped default is not jsonl: %q", lines[0])
		}
	})

	t.Run("terminal", func(t *testing.T) {
		setTerminal(t, true)
		stdout, stderr, err := runCLI(t, base...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if !strings.HasPrefix(stdout, "id ") || !strings.Contains(strings.SplitN(stdout, "\n", 2)[0], "status") {
			t.Fatalf("terminal default is not a table:\n%s", stdout)
		}
		lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
		// header + separator + the 100-row cap
		if len(lines) != ttyRowCap+2 {
			t.Fatalf("terminal rows = %d, want %d", len(lines)-2, ttyRowCap)
		}
	})
}

func TestOutputPolicy(t *testing.T) {
	tests := []struct {
		name       string
		format     string
		limit      int
		limitSet   bool
		isTTY      bool
		wantFormat string
		wantLimit  *int
		wantCode   int
	}{
		{name: "pipe default", isTTY: false, wantFormat: "jsonl"},
		{name: "tty default", isTTY: true, wantFormat: "table", wantLimit: intPtr(100)},
		{name: "explicit json on tty", format: "json", isTTY: true, wantFormat: "json", wantLimit: intPtr(100)},
		{name: "explicit limit pipe", limit: 5, limitSet: true, isTTY: false, wantFormat: "jsonl", wantLimit: intPtr(5)},
		{name: "zero means unlimited", limit: 0, limitSet: true, isTTY: true, wantFormat: "table"},
		{name: "negative limit is usage", limit: -1, limitSet: true, isTTY: false, wantCode: exitUsage},
		{name: "unknown format is usage", format: "yaml", isTTY: false, wantCode: exitUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			format, limit, err := outputPolicy(tt.format, tt.limit, tt.limitSet, tt.isTTY)
			if tt.wantCode != 0 {
				if err == nil || exitCode(err) != tt.wantCode {
					t.Fatalf("err = %v, want exit %d", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("outputPolicy: %v", err)
			}
			if string(format) != tt.wantFormat {
				t.Errorf("format = %q, want %q", format, tt.wantFormat)
			}
			switch {
			case tt.wantLimit == nil && limit != nil:
				t.Errorf("limit = %d, want none", *limit)
			case tt.wantLimit != nil && limit == nil:
				t.Errorf("limit = none, want %d", *tt.wantLimit)
			case tt.wantLimit != nil && *limit != *tt.wantLimit:
				t.Errorf("limit = %d, want %d", *limit, *tt.wantLimit)
			}
		})
	}
}

func intPtr(n int) *int { return &n }

// AC: an injection-shaped filter cannot reach SQL. The value stays a parameter,
// and the column is rejected before any query runs.
func TestAC_CLI04_InjectionShapedFilter(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)

	t.Run("value is literal", func(t *testing.T) {
		stdout, stderr, err := runCLI(t,
			"query", "users", "-o", "jsonl",
			"--filter", `name=Alice' OR '1'='1`,
			"--config", configPath, "--connection-string", dsn)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if stdout != "" {
			t.Fatalf("injection-shaped value matched rows:\n%s", stdout)
		}
	})

	t.Run("column is rejected", func(t *testing.T) {
		_, stderr, err := runCLI(t,
			"query", "users", "-o", "jsonl",
			"--filter", `name' OR '1'='1=x`,
			"--config", configPath, "--connection-string", dsn)
		if err == nil {
			t.Fatal("expected an error")
		}
		if got := exitCode(err); got != exitRuntime {
			t.Fatalf("exit code = %d, want %d", got, exitRuntime)
		}
		if !strings.Contains(stderr, "invalid filter column") {
			t.Fatalf("stderr does not name the rejected column:\n%s", stderr)
		}
	})
}

func TestParseFilters(t *testing.T) {
	tests := []struct {
		raw      string
		column   string
		operator string
		value    string
	}{
		{raw: "name=Alice", column: "name", operator: "=", value: "Alice"},
		{raw: "id>=5", column: "id", operator: ">=", value: "5"},
		{raw: "id<=5", column: "id", operator: "<=", value: "5"},
		{raw: "id>5", column: "id", operator: ">", value: "5"},
		{raw: "id<5", column: "id", operator: "<", value: "5"},
		{raw: "name like Ali%", column: "name", operator: "like", value: "Ali%"},
		{raw: "name LIKE Ali%", column: "name", operator: "like", value: "Ali%"},
		{raw: "email like %=%@acme.com", column: "email", operator: "like", value: "%=%@acme.com"},
		{raw: "name like a>b", column: "name", operator: "like", value: "a>b"},
		{raw: "name=a=b", column: "name", operator: "=", value: "a=b"},
		{raw: "amount=1>=2", column: "amount", operator: "=", value: "1>=2"},
		{raw: "note=a like b", column: "note", operator: "=", value: "a like b"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := parseFilter(tt.raw)
			if err != nil {
				t.Fatalf("parseFilter: %v", err)
			}
			if got.Column != tt.column || got.Operator != tt.operator || got.Value != tt.value {
				t.Errorf("got %+v, want column=%q operator=%q value=%q", got, tt.column, tt.operator, tt.value)
			}
		})
	}

	for _, raw := range []string{"", "name", "=value", "name like"} {
		if _, err := parseFilter(raw); err == nil {
			t.Errorf("parseFilter(%q) should fail", raw)
		}
	}
}

func TestParseSorts(t *testing.T) {
	got, err := parseSorts([]string{"name", "id:desc", "created_at:ASC"})
	if err != nil {
		t.Fatalf("parseSorts: %v", err)
	}
	want := []struct {
		column string
		desc   bool
	}{{"name", false}, {"id", true}, {"created_at", false}}
	if len(got) != len(want) {
		t.Fatalf("got %d sorts", len(got))
	}
	for i := range want {
		if got[i].Column != want[i].column || got[i].Desc != want[i].desc {
			t.Errorf("sort %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	for _, raw := range []string{"", ":desc", "id:up"} {
		if _, err := parseSorts([]string{raw}); err == nil {
			t.Errorf("parseSorts(%q) should fail", raw)
		}
	}
}

func TestParseColumns(t *testing.T) {
	got, err := parseColumns(" id, name ")
	if err != nil {
		t.Fatalf("parseColumns: %v", err)
	}
	if strings.Join(got, ",") != "id,name" {
		t.Errorf("got %v", got)
	}
	if _, err := parseColumns("id,,name"); err == nil {
		t.Error("empty column should fail")
	}
}

func TestParseParams(t *testing.T) {
	got, err := parseParams([]string{"year=2026", "status=paid", "note=a=b"})
	if err != nil {
		t.Fatalf("parseParams: %v", err)
	}
	if got["year"] != "2026" || got["status"] != "paid" || got["note"] != "a=b" {
		t.Fatalf("got %v", got)
	}
	if got, err := parseParams(nil); err != nil || got != nil {
		t.Fatalf("empty input = %v, %v; want nil, nil", got, err)
	}
	for _, raw := range []string{"", "=value", "name"} {
		if _, err := parseParams([]string{raw}); err == nil {
			t.Errorf("parseParams(%q) should fail", raw)
		}
	}
}

func TestApplyPresetOverlay(t *testing.T) {
	preset := &dataset.QueryOptionsPreset{
		Columns: []string{"id", "name"},
		Filters: []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}},
		Sort:    []dataset.Sort{{Column: "id", Desc: true}},
	}
	ds := dataset.Dataset{Name: "p", Kind: dataset.KindPerspective, Preset: preset}

	opts := dataset.QueryOptions{}
	applyPreset(&opts, ds, nil, nil, nil)
	if strings.Join(opts.Columns, ",") != "id,name" {
		t.Errorf("columns = %v", opts.Columns)
	}
	if len(opts.Filters) != 1 || len(opts.Sort) != 1 {
		t.Fatalf("filters/sort = %v/%v", opts.Filters, opts.Sort)
	}

	flagFilter := dataset.Filter{Column: "status", Operator: "=", Value: "closed"}
	flagSort := dataset.Sort{Column: "name"}
	opts = dataset.QueryOptions{
		Columns: []string{"email"},
		Filters: []dataset.Filter{flagFilter},
		Sort:    []dataset.Sort{flagSort},
	}
	applyPreset(&opts, ds, []dataset.Filter{flagFilter}, []dataset.Sort{flagSort}, []string{"email"})
	if len(opts.Columns) != 1 || opts.Columns[0] != "email" {
		t.Errorf("flag columns did not replace the preset: %v", opts.Columns)
	}
	if len(opts.Filters) != 1 || opts.Filters[0].Value != "closed" {
		t.Errorf("flag filter did not replace the preset on that column: %v", opts.Filters)
	}
	if len(opts.Sort) != 1 || opts.Sort[0].Column != "name" || opts.Sort[0].Desc {
		t.Errorf("flag sort did not replace the preset: %v", opts.Sort)
	}
}

func TestConnectionTargetResolution(t *testing.T) {
	cfg := &config.Config{Datasources: []config.DatasourceConfig{
		{Name: "a", ConnectionString: "sqlite:///a.db"},
		{Name: "b", ConnectionString: "sqlite:///b.db"},
	}}

	if _, err := resolveTarget(cfg, "sqlite:///explicit.db", ""); err != nil {
		t.Fatalf("connection string: %v", err)
	}
	got, err := resolveTarget(cfg, "", "b")
	if err != nil {
		t.Fatalf("datasource: %v", err)
	}
	if got.name != "b" {
		t.Errorf("name = %q", got.name)
	}
	if _, err := resolveTarget(cfg, "", "nope"); err == nil || exitCode(err) != exitUnknownObject {
		t.Errorf("unknown datasource: got %v, want exit %d", err, exitUnknownObject)
	}
	if _, err := resolveTarget(cfg, "", ""); err == nil || exitCode(err) != exitUsage {
		t.Errorf("ambiguous datasource: got %v, want usage", err)
	}
	if _, err := resolveTarget(&config.Config{}, "", ""); err == nil || exitCode(err) != exitUsage {
		t.Errorf("no datasource: got %v, want usage", err)
	}
}

// The exit code must survive cobra wrapping and flag errors.
func TestExitCodes(t *testing.T) {
	root := newRootCommand()
	root.SetArgs([]string{"query", "--nonexistent"})
	err := root.Execute()
	if err == nil || exitCode(err) != exitUsage {
		t.Fatalf("unknown flag: got %v, want usage", err)
	}

	root = newRootCommand()
	root.SetArgs([]string{"datasets", "extra"})
	err = root.Execute()
	if err == nil || exitCode(err) != exitUsage {
		t.Fatalf("unknown datasets subcommand: got %v, want usage", err)
	}

	root = newRootCommand()
	root.SetArgs([]string{"datasets", "list", "extra"})
	err = root.Execute()
	if err == nil || exitCode(err) != exitUsage {
		t.Fatalf("extra list argument: got %v, want usage", err)
	}
}

// The parent command is not runnable, so it prints help and exits 0.
func TestDatasetsParentPrintsHelp(t *testing.T) {
	stdout, stderr, err := runCLI(t, "datasets")
	if err != nil {
		t.Fatalf("datasets: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "list") {
		t.Fatalf("datasets help does not show list:\n%s", stdout)
	}
	if strings.Contains(stdout, "kind") {
		t.Fatalf("datasets listed implicitly instead of printing help:\n%s", stdout)
	}
}

// A global --datasource works before the noun and around --help, and selects
// the datasource for the root TUI as well.
func TestGlobalDatasourceFlagBeforeNoun(t *testing.T) {
	setTerminal(t, false)

	t.Run("schema help after leading flag", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "--datasource", "x", "schema", "--help")
		if err != nil {
			t.Fatalf("schema help: %v\n%s", err, stderr)
		}
		for _, want := range []string{"Usage:", "list"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("schema help missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("datasets help after leading flag", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "--datasource", "x", "datasets", "--help")
		if err != nil {
			t.Fatalf("datasets help: %v\n%s", err, stderr)
		}
		for _, want := range []string{"Usage:", "list"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("datasets help missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("schema help with flag after noun", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, "schema", "--datasource", "x", "--help")
		if err != nil {
			t.Fatalf("schema help: %v\n%s", err, stderr)
		}
		if !strings.Contains(stdout, "Usage:") {
			t.Errorf("schema help missing Usage:\n%s", stdout)
		}
	})

	t.Run("root TUI selects datasource", func(t *testing.T) {
		_, configPath := writeCLIFixture(t)
		_, _, err := runCLI(t, "--datasource", "missing", "--config", configPath)
		if err == nil || exitCode(err) != exitUnknownObject {
			t.Fatalf("unknown root datasource: got %v, want exit %d", err, exitUnknownObject)
		}
	})
}

func TestUnknownSubcommandIsUsage(t *testing.T) {
	stdout, _, err := runCLI(t, "qurey", "users")
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := exitCode(err); got != exitUsage {
		t.Fatalf("exit code = %d, want %d", got, exitUsage)
	}
	if stdout != "" {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
	if !strings.Contains(err.Error(), `unknown command "qurey"`) {
		t.Errorf("error = %q, want the unknown command named", err)
	}
	if !strings.Contains(err.Error(), "query") {
		t.Errorf("error = %q, want a query suggestion", err)
	}
}

func TestRootUnknownFlagIsUsage(t *testing.T) {
	_, _, err := runCLI(t, "--nope", "query", "users")
	if err == nil || exitCode(err) != exitUsage {
		t.Fatalf("got %v, want usage", err)
	}
}

func TestQueryEmptyNameIsUsage(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	for _, name := range []string{"", "   "} {
		_, stderr, err := runCLI(t, "query", name, "--config", configPath, "--connection-string", dsn)
		if err == nil {
			t.Fatalf("query %q should fail", name)
		}
		if got := exitCode(err); got != exitUsage {
			t.Errorf("query %q exit code = %d, want %d", name, got, exitUsage)
		}
		if !strings.Contains(stderr, "empty dataset name") {
			t.Errorf("query %q stderr = %q, want the empty name named", name, stderr)
		}
	}
}

func TestQueryWithoutTargetIsUsage(t *testing.T) {
	emptyConfig := filepath.Join(t.TempDir(), "none.yaml")
	_, stderr, err := runCLI(t, "query", "users", "--config", emptyConfig)
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := exitCode(err); got != exitUsage {
		t.Fatalf("exit code = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr, "no connection") {
		t.Errorf("stderr = %q, want connection guidance", stderr)
	}
}

// Ensure the root command still starts the TUI: it has no subcommand match and
// no dataset argument, so RunE is reachable without a usage error.
func TestRootHasTUI(t *testing.T) {
	root := newRootCommand()
	names := make(map[string]bool)
	for _, c := range root.Commands() {
		names[c.Name()] = true
	}
	for _, want := range []string{"query", "export", "datasets", "schema", "datasources", "config", "serve"} {
		if !names[want] {
			t.Errorf("%s not registered", want)
		}
	}
	if root.RunE == nil {
		t.Fatal("root lost its TUI RunE")
	}
}

// The help tree groups resources under nouns, with the verbs beneath them.
func TestCommandTree(t *testing.T) {
	root := newRootCommand()
	subcommands := func(cmd *cobra.Command) map[string]*cobra.Command {
		out := make(map[string]*cobra.Command)
		for _, c := range cmd.Commands() {
			if c.IsAvailableCommand() {
				out[c.Name()] = c
			}
		}
		return out
	}

	rootCommands := subcommands(root)
	for _, want := range []string{"datasources", "datasets", "schema", "query", "export", "serve", "config"} {
		if rootCommands[want] == nil {
			t.Errorf("root is missing %s", want)
		}
	}
	help, stderr, err := runCLI(t, "--help")
	if err != nil {
		t.Fatalf("help: %v\n%s", err, stderr)
	}
	for _, want := range []string{"datasources", "datasets", "schema", "query", "export", "serve", "config", "completion"} {
		if !strings.Contains(help, want) {
			t.Errorf("root help does not show %s:\n%s", want, help)
		}
	}
	datasets := subcommands(rootCommands["datasets"])
	if datasets["list"] == nil || datasets["describe"] == nil {
		t.Errorf("datasets verbs = %v, want list and describe", datasets)
	}
	datasources := subcommands(rootCommands["datasources"])
	if datasources["list"] == nil || datasources["describe"] == nil {
		t.Errorf("datasources verbs = %v, want list and describe", datasources)
	}
	schema := subcommands(rootCommands["schema"])
	for _, want := range []string{"list", "describe", "indexes", "fks", "stats"} {
		if schema[want] == nil {
			t.Errorf("schema is missing %s", want)
		}
	}
}
