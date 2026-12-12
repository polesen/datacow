package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
)

// writeCLIFixture creates a SQLite database and a config file beside it, then
// returns the flags that point a subcommand at them.
func writeCLIFixture(t *testing.T) (dsn, configPath string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "cli.db")

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	defer func() { _ = raw.Close() }()

	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, city TEXT, email TEXT)`,
		`INSERT INTO users VALUES (1, 'Alice', '東京', 'alice@example.com')`,
		`INSERT INTO users VALUES (2, 'Bob', NULL, NULL)`,
		`INSERT INTO users VALUES (3, 'Carol', '서울', 'carol@example.com')`,
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, status TEXT, total REAL)`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	for i := 1; i <= 150; i++ {
		if _, err := raw.Exec(`INSERT INTO orders VALUES (?, 'shipped', ?)`, i, float64(i)); err != nil {
			t.Fatalf("insert order %d: %v", i, err)
		}
	}

	configPath = filepath.Join(dir, "datacow.yaml")
	config := `datasets:
  - name: recent_users
    sql: "SELECT id, name FROM users ORDER BY id"
  - name: users
    table: users
    perspectives:
      - name: active_users
        columns: [id, name]
        filters:
          - column: name
            operator: "="
            value: Alice
`
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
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

	t.Run("datasets", func(t *testing.T) {
		args := append([]string{"datasets"}, base...)
		stdout, stderr, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("datasets: %v\n%s", err, stderr)
		}
		for _, want := range []string{"users", "table", "recent_users", "dataset", "active_users", "perspective"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("datasets output missing %q:\n%s", want, stdout)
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
	if got := exitCode(err); got != exitUnknownDataset {
		t.Fatalf("exit code = %d, want %d", got, exitUnknownDataset)
	}
	if !strings.Contains(err.Error(), `did you mean`) || !strings.Contains(stderr, "users") {
		t.Fatalf("error does not suggest users: %v\n%s", err, stderr)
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
	if _, err := resolveTarget(cfg, "", "nope"); err == nil || exitCode(err) != exitUsage {
		t.Errorf("unknown datasource: got %v, want usage", err)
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
		t.Fatalf("extra argument: got %v, want usage", err)
	}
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
	for _, want := range []string{"query", "datasets"} {
		if !names[want] {
			t.Errorf("%s not registered", want)
		}
	}
	if root.RunE == nil {
		t.Fatal("root lost its TUI RunE")
	}
}
