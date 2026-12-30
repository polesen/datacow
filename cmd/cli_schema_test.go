package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

// decodeJSON unmarshals a single JSON value from stdout.
func decodeJSON[T any](t *testing.T, stdout string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(stdout), &value); err != nil {
		t.Fatalf("decode %q: %v", stdout, err)
	}
	return value
}

// AC: schema list shows the physical tables and views with their kind.
func TestAC_CLI07_SchemaList(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, append([]string{"schema", "list", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("tables: %v\n%s", err, stderr)
	}
	kinds := map[string]string{}
	for _, entry := range decodeJSON[[]tableJSON](t, stdout) {
		kinds[entry.Name] = entry.Kind
	}
	if kinds["accounts"] != "table" || kinds["members"] != "table" {
		t.Errorf("physical tables missing: %v", kinds)
	}
	if kinds["active_members"] != "view" {
		t.Errorf("view kind = %q, want view", kinds["active_members"])
	}
	if _, ok := kinds["recent_users"]; ok {
		t.Error("tables listed a configured SQL dataset")
	}

	stdout, stderr, err = runCLI(t, append([]string{"schema", "list", "-o", "table"}, base...)...)
	if err != nil {
		t.Fatalf("tables table: %v\n%s", err, stderr)
	}
	if !strings.HasPrefix(stdout, "name") || !strings.Contains(stdout, "\nmembers") || !strings.Contains(stdout, "active_members") {
		t.Errorf("table output:\n%s", stdout)
	}

	// A pipe defaults to JSON lines, one object per table.
	stdout, stderr, err = runCLI(t, append([]string{"schema", "list"}, base...)...)
	if err != nil {
		t.Fatalf("tables piped: %v\n%s", err, stderr)
	}
	if !strings.HasPrefix(stdout, `{"name":"accounts","kind":"table"}`+"\n") {
		t.Errorf("piped default:\n%s", stdout)
	}
}

// AC: datasets describe reports a table's columns, primary key, indexes, and keys.
func TestAC_CLI08_DatasetsDescribe(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, append([]string{"datasets", "describe", "members", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe: %v\n%s", err, stderr)
	}
	detail := decodeJSON[describeJSON](t, stdout)
	if detail.Name != "members" || detail.Kind != "table" || detail.Table != "" {
		t.Errorf("header = %+v", detail)
	}
	if len(detail.Columns) != 3 {
		t.Fatalf("columns = %+v", detail.Columns)
	}
	if detail.Columns[0].Name != "id" || detail.Columns[0].Type == "" || detail.Columns[0].Nullable == nil || *detail.Columns[0].Nullable {
		t.Errorf("id column = %+v", detail.Columns[0])
	}
	if detail.Columns[2].Name != "email" || detail.Columns[2].Nullable == nil || !*detail.Columns[2].Nullable {
		t.Errorf("email column = %+v", detail.Columns[2])
	}
	if strings.Join(detail.PrimaryKey, ",") != "id" {
		t.Errorf("primary key = %v", detail.PrimaryKey)
	}
	foundIndex := false
	for _, idx := range detail.Indexes {
		if idx.Name == "members_email_idx" && strings.Join(idx.Columns, ",") == "email" && !idx.Unique {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Errorf("members_email_idx missing from %+v", detail.Indexes)
	}
	wantFK := foreignKeyJSON{Column: "account_id", ReferencesTable: "accounts", ReferencesColumn: "id"}
	if len(detail.ForeignKeys) != 1 || detail.ForeignKeys[0] != wantFK {
		t.Errorf("foreign keys = %+v", detail.ForeignKeys)
	}

	stdout, stderr, err = runCLI(t, append([]string{"datasets", "describe", "members", "-o", "table"}, base...)...)
	if err != nil {
		t.Fatalf("describe table: %v\n%s", err, stderr)
	}
	for _, want := range []string{"name: members", "kind: table", "primary key", "members_email_idx", "account_id", "accounts"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("table output missing %q:\n%s", want, stdout)
		}
	}

	// A view has columns and an empty primary key, with no indexes.
	stdout, stderr, err = runCLI(t, append([]string{"datasets", "describe", "active_members", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe view: %v\n%s", err, stderr)
	}
	view := decodeJSON[describeJSON](t, stdout)
	if view.Kind != "view" {
		t.Errorf("view kind = %q", view.Kind)
	}
	if len(view.Columns) != 2 {
		t.Errorf("view columns = %+v", view.Columns)
	}
	if view.Indexes == nil || len(view.Indexes) != 0 {
		t.Errorf("view indexes = %+v, want an empty array", view.Indexes)
	}
	if view.PrimaryKey == nil || len(view.PrimaryKey) != 0 {
		t.Errorf("view primary key = %v, want an empty array", view.PrimaryKey)
	}
	if !strings.Contains(stdout, `"primary_key": []`) {
		t.Errorf("view primary key is not an empty array:\n%s", stdout)
	}

	// A table with no primary key reports [] too: null stays reserved for a SQL
	// dataset, so a consumer can tell "none" from "not applicable".
	stdout, stderr, err = runCLI(t, append([]string{"datasets", "describe", "audit_lines", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe no-pk table: %v\n%s", err, stderr)
	}
	noPK := decodeJSON[describeJSON](t, stdout)
	if noPK.Kind != "table" {
		t.Errorf("no-pk kind = %q", noPK.Kind)
	}
	if noPK.PrimaryKey == nil || len(noPK.PrimaryKey) != 0 {
		t.Errorf("no-pk primary key = %v, want an empty array", noPK.PrimaryKey)
	}
	if !strings.Contains(stdout, `"primary_key": []`) || strings.Contains(stdout, `"primary_key": null`) {
		t.Errorf("no-pk table primary key is not an empty array:\n%s", stdout)
	}
	if noPK.Indexes == nil || len(noPK.Indexes) != 0 {
		t.Errorf("no-pk indexes = %+v, want an empty array", noPK.Indexes)
	}
	if noPK.ForeignKeys == nil || len(noPK.ForeignKeys) != 0 {
		t.Errorf("no-pk foreign keys = %+v, want an empty array", noPK.ForeignKeys)
	}

	// A configured table alias reports the catalog kind of the object it names,
	// so an alias to a view says view, not table.
	stdout, stderr, err = runCLI(t, append([]string{"datasets", "describe", "member_view_alias", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe view alias: %v\n%s", err, stderr)
	}
	alias := decodeJSON[describeJSON](t, stdout)
	if alias.Kind != "view" || alias.Table != "active_members" {
		t.Errorf("view alias = %+v, want kind view over active_members", alias)
	}
	if !strings.Contains(stdout, `"kind": "view"`) {
		t.Errorf("view alias kind is not view:\n%s", stdout)
	}
}

// AC: datasets describe answers a configured SQL dataset from its query, and
// says the catalog sections do not apply.
func TestAC_CLI09_DatasetsDescribeSQL(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, append([]string{"datasets", "describe", "recent_users", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe: %v\n%s", err, stderr)
	}
	detail := decodeJSON[describeJSON](t, stdout)
	if detail.Name != "recent_users" || detail.Kind != "dataset" {
		t.Errorf("header = %+v", detail)
	}
	var names []string
	for _, c := range detail.Columns {
		names = append(names, c.Name)
		if c.Type != "" || c.Nullable != nil {
			t.Errorf("sql dataset column %+v, want type empty and nullable null", c)
		}
	}
	if strings.Join(names, ",") != "id,name" {
		t.Errorf("columns = %v", names)
	}
	for _, section := range []string{`"primary_key": null`, `"indexes": null`, `"foreign_keys": null`} {
		if !strings.Contains(stdout, section) {
			t.Errorf("missing %s:\n%s", section, stdout)
		}
	}

	stdout, stderr, err = runCLI(t, append([]string{"datasets", "describe", "recent_users", "-o", "table"}, base...)...)
	if err != nil {
		t.Fatalf("describe table: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "not applicable to a sql dataset") {
		t.Errorf("table output does not say the catalog sections do not apply:\n%s", stdout)
	}

	// A perspective describes its parent table and reports its own kind.
	stdout, stderr, err = runCLI(t, append([]string{"datasets", "describe", "active_users", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe perspective: %v\n%s", err, stderr)
	}
	perspective := decodeJSON[describeJSON](t, stdout)
	if perspective.Kind != "perspective" || perspective.Table != "users" {
		t.Errorf("perspective header = %+v", perspective)
	}
	if len(perspective.PrimaryKey) != 1 || perspective.PrimaryKey[0] != "id" {
		t.Errorf("perspective primary key = %v", perspective.PrimaryKey)
	}
}

// AC: schema describe reads the physical catalog only. It reports table or view,
// rejects an addressable-but-not-physical name with exit 3 and a pointer to
// datasets describe, and bypasses config shadowing.
func TestAC_CLI09b_SchemaDescribePhysicalOnly(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	describe := func(t *testing.T, name string, extra ...string) string {
		t.Helper()
		args := append([]string{"schema", "describe", name}, extra...)
		stdout, stderr, err := runCLI(t, append(args, base...)...)
		if err != nil {
			t.Fatalf("schema describe %s: %v\n%s", name, err, stderr)
		}
		return stdout
	}

	detail := decodeJSON[describeJSON](t, describe(t, "members", "-o", "json"))
	if detail.Name != "members" || detail.Kind != "table" || detail.Table != "" {
		t.Errorf("header = %+v", detail)
	}
	if strings.Join(detail.PrimaryKey, ",") != "id" {
		t.Errorf("primary key = %v", detail.PrimaryKey)
	}
	foundIndex := false
	for _, idx := range detail.Indexes {
		if idx.Name == "members_email_idx" {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Errorf("members_email_idx missing from %+v", detail.Indexes)
	}
	wantFK := foreignKeyJSON{Column: "account_id", ReferencesTable: "accounts", ReferencesColumn: "id"}
	if len(detail.ForeignKeys) != 1 || detail.ForeignKeys[0] != wantFK {
		t.Errorf("foreign keys = %+v", detail.ForeignKeys)
	}

	table := describe(t, "members", "-o", "table")
	for _, want := range []string{"name: members", "kind: table", "members_email_idx", "account_id"} {
		if !strings.Contains(table, want) {
			t.Errorf("table output missing %q:\n%s", want, table)
		}
	}

	view := decodeJSON[describeJSON](t, describe(t, "active_members", "-o", "json"))
	if view.Kind != "view" || view.Indexes == nil || len(view.Indexes) != 0 {
		t.Errorf("view = %+v, want kind view and no indexes", view)
	}

	// A configured SQL dataset, a table alias, and a perspective are addressable
	// but not part of the physical catalog. Every schema verb gives them exit 3
	// and names the universal verb.
	verbs := [][]string{
		{"schema", "describe"},
		{"schema", "indexes"},
		{"schema", "fks"},
		{"schema", "stats"},
	}
	for _, verb := range verbs {
		for _, name := range []string{"recent_users", "member_view_alias", "active_users"} {
			t.Run(strings.Join(verb, "_")+"_"+name, func(t *testing.T) {
				args := append(append([]string{}, verb...), name)
				_, stderr, err := runCLI(t, append(args, base...)...)
				if err == nil {
					t.Fatalf("%s %s: expected an error", strings.Join(verb, " "), name)
				}
				if code := exitCode(err); code != exitUnknownObject {
					t.Errorf("%s %s: exit code = %d, want %d", strings.Join(verb, " "), name, code, exitUnknownObject)
				}
				if !strings.Contains(stderr, "`datacow datasets describe "+name+"`") {
					t.Errorf("%s %s: stderr does not point at datasets describe: %q", strings.Join(verb, " "), name, stderr)
				}
			})
		}
	}

	// An unknown name keeps the exit 3 suggestion.
	_, stderr, err := runCLI(t, append([]string{"schema", "describe", "member"}, base...)...)
	if err == nil || exitCode(err) != exitUnknownObject {
		t.Fatalf("unknown name: err = %v, want exit %d", err, exitUnknownObject)
	}
	if !strings.Contains(stderr, "did you mean") {
		t.Errorf("unknown name stderr = %q, want a suggestion", stderr)
	}

	// The configured dataset shadows the physical table of the same name:
	// datasets describe answers the dataset, schema describe answers the table.
	dsReport := decodeJSON[describeJSON](t, mustCLI(t, append([]string{"datasets", "describe", "shadowed", "-o", "json"}, base...)...))
	if dsReport.Kind != "dataset" || len(dsReport.Columns) != 1 || dsReport.Columns[0].Name != "marker" {
		t.Errorf("datasets describe shadowed = %+v, want the configured dataset", dsReport)
	}
	if dsReport.PrimaryKey != nil || dsReport.Indexes != nil || dsReport.ForeignKeys != nil {
		t.Errorf("datasets describe shadowed has catalog sections: %+v", dsReport)
	}
	tableReport := decodeJSON[describeJSON](t, describe(t, "shadowed", "-o", "json"))
	if tableReport.Kind != "table" {
		t.Errorf("schema describe shadowed kind = %q, want table", tableReport.Kind)
	}
	var names []string
	for _, c := range tableReport.Columns {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "id,label" {
		t.Errorf("schema describe shadowed columns = %v, want the physical table", names)
	}
	if strings.Join(tableReport.PrimaryKey, ",") != "id" {
		t.Errorf("schema describe shadowed primary key = %v, want [id]", tableReport.PrimaryKey)
	}
}

// mustCLI runs the CLI and fails the test on error.
func mustCLI(t *testing.T, args ...string) string {
	t.Helper()
	stdout, stderr, err := runCLI(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, stderr)
	}
	return stdout
}

// AC: indexes, fks, and stats print JSON; unknown names exit 3; SQLite has no
// statistics and says so.
func TestAC_CLI10_SchemaJSONAndErrors(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	t.Run("indexes json", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"schema", "indexes", "members", "-o", "json"}, base...)...)
		if err != nil {
			t.Fatalf("indexes: %v\n%s", err, stderr)
		}
		indexes := decodeJSON[[]indexJSON](t, stdout)
		found := false
		for _, idx := range indexes {
			if idx.Name == "members_email_idx" && strings.Join(idx.Columns, ",") == "email" {
				found = true
			}
		}
		if !found {
			t.Errorf("indexes = %+v", indexes)
		}
	})

	t.Run("fks json", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"schema", "fks", "members", "-o", "jsonl"}, base...)...)
		if err != nil {
			t.Fatalf("fks: %v\n%s", err, stderr)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 1 {
			t.Fatalf("jsonl lines = %d, want one:\n%s", len(lines), stdout)
		}
		fk := decodeJSON[foreignKeyJSON](t, lines[0])
		if fk.Column != "account_id" || fk.ReferencesTable != "accounts" {
			t.Errorf("fk = %+v", fk)
		}
	})

	t.Run("stats unsupported", func(t *testing.T) {
		_, stderr, err := runCLI(t, append([]string{"schema", "stats", "members"}, base...)...)
		if err == nil {
			t.Fatal("expected an error")
		}
		if code := exitCode(err); code != exitRuntime {
			t.Fatalf("exit code = %d, want %d", code, exitRuntime)
		}
		if !strings.Contains(stderr, "statistics not available") {
			t.Errorf("stderr = %q", stderr)
		}
	})

	t.Run("unknown name exits 3", func(t *testing.T) {
		for _, args := range [][]string{{"datasets", "describe", "member"}, {"schema", "describe", "member"}, {"schema", "indexes", "member"}, {"schema", "fks", "member"}, {"schema", "stats", "member"}} {
			_, stderr, err := runCLI(t, append(args, base...)...)
			if err == nil {
				t.Fatalf("%v: expected an error", args)
			}
			if code := exitCode(err); code != exitUnknownObject {
				t.Errorf("%v: exit code = %d, want %d", args, code, exitUnknownObject)
			}
			if !strings.Contains(stderr, "did you mean") || !strings.Contains(stderr, "members") {
				t.Errorf("%v: stderr = %q, want a suggestion", args, stderr)
			}
		}
	})

	t.Run("file format is usage", func(t *testing.T) {
		_, stderr, err := runCLI(t, append([]string{"schema", "list", "-o", "csv"}, base...)...)
		if err == nil {
			t.Fatal("expected a usage error")
		}
		if code := exitCode(err); code != exitUsage {
			t.Errorf("exit code = %d, want %d", code, exitUsage)
		}
		if !strings.Contains(stderr, "unknown output format") {
			t.Errorf("stderr = %q", stderr)
		}
	})
}

// stats JSON comes from the catalog, so it needs a driver that implements
// StatsProvider. Postgres stands in for all of them; SQLite has its own error
// path above.
func TestAC_CLI10b_StatsJSONPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	writer, err := db.ConnectWritable(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	for _, stmt := range []string{
		"DROP TABLE IF EXISTS cmd_stats_fixture",
		"CREATE TABLE cmd_stats_fixture (id SERIAL PRIMARY KEY, note TEXT)",
		"INSERT INTO cmd_stats_fixture (note) SELECT 'row' FROM generate_series(1, 10)",
		"ANALYZE cmd_stats_fixture",
	} {
		if _, err := writer.Query(ctx, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() { writer.Query(ctx, "DROP TABLE IF EXISTS cmd_stats_fixture") }) //nolint:errcheck // cleanup only

	setTerminal(t, false)
	emptyConfig := filepath.Join(t.TempDir(), "none.yaml")
	stdout, stderr, err := runCLI(t, "schema", "stats", "cmd_stats_fixture", "-o", "json", "--config", emptyConfig, "--connection-string", dsn)
	if err != nil {
		t.Fatalf("stats: %v\n%s", err, stderr)
	}
	stats := decodeJSON[statsJSON](t, stdout)
	if stats.Table != "cmd_stats_fixture" {
		t.Errorf("table = %q", stats.Table)
	}
	if stats.RowEstimate == nil || *stats.RowEstimate != 10 {
		t.Errorf("row estimate = %v, want 10", stats.RowEstimate)
	}
	if stats.TotalBytes == nil || stats.TableBytes == nil || stats.IndexBytes == nil {
		t.Errorf("sizes = %+v, want populated", stats)
	}
	if stats.Engine != nil || stats.NextAutoIncrement != nil || stats.CreatedAt != nil {
		t.Errorf("mysql-only fields = %+v, want null", stats)
	}

	stdout, stderr, err = runCLI(t, "schema", "stats", "cmd_stats_fixture", "-o", "jsonl", "--config", emptyConfig, "--connection-string", dsn)
	if err != nil {
		t.Fatalf("stats jsonl: %v\n%s", err, stderr)
	}
	if lines := strings.Split(strings.TrimSpace(stdout), "\n"); len(lines) != 1 {
		t.Errorf("stats jsonl lines = %d, want one", len(lines))
	}
}

// Every schema command honours --datasource.
func TestCLISchemaDatasourceFlag(t *testing.T) {
	dsn, _ := writeCLIFixture(t)
	otherPath := filepath.Join(t.TempDir(), "other.db")
	other, err := db.ConnectWritable("file:" + otherPath + "?mode=rwc")
	if err != nil {
		t.Fatalf("connect other: %v", err)
	}
	if _, err := other.Query(context.Background(), "CREATE TABLE only_here (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	_ = other.Close()

	configPath := filepath.Join(t.TempDir(), "datasources.yaml")
	configYAML := "datasources:\n" +
		"  - name: primary\n" +
		"    connection_string: " + dsn + "\n" +
		"  - name: secondary\n" +
		"    connection_string: sqlite://" + otherPath + "\n"
	if err := os.WriteFile(configPath, []byte(configYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, "schema", "list", "-o", "json", "--config", configPath, "--datasource", "secondary")
	if err != nil {
		t.Fatalf("tables: %v\n%s", err, stderr)
	}
	names := map[string]bool{}
	for _, entry := range decodeJSON[[]tableJSON](t, stdout) {
		names[entry.Name] = true
	}
	if !names["only_here"] || names["members"] {
		t.Errorf("--datasource did not scope the catalog: %v", names)
	}

	stdout, stderr, err = runCLI(t, "--datasource", "secondary", "--config", configPath, "schema", "list", "-o", "json")
	if err != nil {
		t.Fatalf("tables with leading --datasource: %v\n%s", err, stderr)
	}
	names = map[string]bool{}
	for _, entry := range decodeJSON[[]tableJSON](t, stdout) {
		names[entry.Name] = true
	}
	if !names["only_here"] || names["members"] {
		t.Errorf("leading --datasource did not scope the catalog: %v", names)
	}

	_, stderr, err = runCLI(t, "schema", "list", "--config", configPath)
	if err == nil {
		t.Fatal("expected a usage error without --datasource")
	}
	if code := exitCode(err); code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
	if !strings.Contains(stderr, "multiple datasources") {
		t.Errorf("stderr = %q", stderr)
	}
}

// A view over a dropped table must not break describe or tables for a healthy
// sibling. SQLite keeps such a view and still reports the database as healthy,
// so the bulk catalog read would fail where a per-table read does not.
func TestCLISchemaIgnoresBrokenSibling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stale.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, stmt := range []string{
		"CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL)",
		"CREATE TABLE gone_table (id INTEGER PRIMARY KEY)",
		"CREATE VIEW stale_view AS SELECT * FROM gone_table",
		"DROP TABLE gone_table",
	} {
		if _, err := raw.Exec(stmt); err != nil {
			_ = raw.Close()
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	dsn := "sqlite://" + path
	emptyConfig := filepath.Join(t.TempDir(), "none.yaml")
	base := []string{"--config", emptyConfig, "--connection-string", dsn}
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, append([]string{"datasets", "describe", "users", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("describe: %v\n%s", err, stderr)
	}
	detail := decodeJSON[describeJSON](t, stdout)
	if detail.Name != "users" || strings.Join(detail.PrimaryKey, ",") != "id" {
		t.Errorf("describe = %+v", detail)
	}
	if len(detail.Columns) != 2 {
		t.Errorf("columns = %+v, want two", detail.Columns)
	}

	stdout, stderr, err = runCLI(t, append([]string{"schema", "list", "-o", "jsonl"}, base...)...)
	if err != nil {
		t.Fatalf("tables: %v\n%s", err, stderr)
	}
	for _, want := range []string{`{"name":"users","kind":"table"}`, `{"name":"stale_view","kind":"view"}`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("tables output missing %s:\n%s", want, stdout)
		}
	}
}

func mysqlServerOnlyCLI(t *testing.T, dsn string) (string, string) {
	t.Helper()
	if strings.HasPrefix(dsn, "mysql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("parse TEST_MYSQL_DSN: %v", err)
		}
		dbName := strings.TrimPrefix(u.Path, "/")
		u.Path = "/"
		return u.String(), dbName
	}
	i := strings.Index(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	rest := dsn[i+len("@tcp("):]
	j := strings.Index(rest, ")")
	if j < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	tail := strings.TrimPrefix(rest[j+1:], "/")
	dbName, params, _ := strings.Cut(tail, "?")
	if params != "" {
		params = "?" + params
	}
	return dsn[:i+len("@tcp(")+j+1] + "/" + params, dbName
}

func TestAC_CLI16_ServerOnlyMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	serverDSN, dbName := mysqlServerOnlyCLI(t, dsn)
	if dbName == "" {
		t.Fatal("TEST_MYSQL_DSN carries no database name")
	}
	qualified := dbName + ".cmd_srv_widgets"

	ctx := context.Background()
	writer, err := db.ConnectWritable(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	for _, stmt := range []string{
		"DROP TABLE IF EXISTS cmd_srv_widgets",
		"CREATE TABLE cmd_srv_widgets (id INT AUTO_INCREMENT PRIMARY KEY, label VARCHAR(255) NOT NULL)",
		"INSERT INTO cmd_srv_widgets (label) VALUES ('srv-one'), ('srv-two')",
	} {
		if _, err := writer.Query(ctx, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		if _, err := writer.Query(ctx, "DROP TABLE IF EXISTS cmd_srv_widgets"); err != nil {
			t.Logf("cleanup: %v", err)
		}
	})

	setTerminal(t, false)
	emptyConfig := filepath.Join(t.TempDir(), "none.yaml")
	base := []string{"--config", emptyConfig, "--connection-string", serverDSN}

	stdout, stderr, err := runCLI(t, append([]string{"schema", "list", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("schema list: %v\n%s", err, stderr)
	}
	kinds := map[string]string{}
	for _, entry := range decodeJSON[[]tableJSON](t, stdout) {
		kinds[entry.Name] = entry.Kind
		for _, sys := range []string{"information_schema.", "performance_schema.", "mysql.", "sys."} {
			if strings.HasPrefix(entry.Name, sys) {
				t.Errorf("server-only schema list returned system table %q", entry.Name)
			}
		}
	}
	if kinds[qualified] != "table" {
		t.Errorf("qualified fixture missing from schema list: %v", kinds[qualified])
	}

	stdout, stderr, err = runCLI(t, append([]string{"schema", "describe", qualified, "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("schema describe: %v\n%s", err, stderr)
	}
	detail := decodeJSON[describeJSON](t, stdout)
	if detail.Name != qualified || len(detail.Columns) != 2 {
		t.Errorf("schema describe %s = %+v, want the qualified table with two columns", qualified, detail)
	}

	stdout, stderr, err = runCLI(t, append([]string{"query", qualified, "-o", "jsonl"}, base...)...)
	if err != nil {
		t.Fatalf("query: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "srv-one") || !strings.Contains(stdout, "srv-two") {
		t.Errorf("query %s output:\n%s", qualified, stdout)
	}
}

// AC: schema describe reports richer index detail where the driver has it
// (a SQLite partial index), and omits detail fields the driver cannot answer.
func TestAC_CLI17_SchemaDescribeRicherIndexDetail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rich.db")
	writeSQLiteDB(t, path, []string{
		"CREATE TABLE rich (id INTEGER PRIMARY KEY, n INT, email TEXT)",
		"CREATE INDEX rich_partial_idx ON rich(n) WHERE n > 0",
		"CREATE INDEX rich_email_idx ON rich(email)",
	})
	configPath := filepath.Join(dir, "datacow.yaml")
	writeConfig(t, configPath, "datasets: []\n")
	dsn := "sqlite://" + path
	base := []string{"--config", configPath, "--connection-string", dsn}
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, append([]string{"schema", "describe", "rich", "-o", "json"}, base...)...)
	if err != nil {
		t.Fatalf("schema describe: %v\n%s", err, stderr)
	}
	detail := decodeJSON[describeJSON](t, stdout)
	byName := map[string]indexJSON{}
	for _, idx := range detail.Indexes {
		byName[idx.Name] = idx
	}
	partial, ok := byName["rich_partial_idx"]
	if !ok {
		t.Fatalf("rich_partial_idx missing from %+v", detail.Indexes)
	}
	if partial.Partial == nil || !*partial.Partial {
		t.Errorf("rich_partial_idx Partial = %v, want true pointer", partial.Partial)
	}
	if full, ok := byName["rich_email_idx"]; ok && (full.Partial == nil || *full.Partial) {
		t.Errorf("rich_email_idx Partial = %v, want false pointer", full.Partial)
	}
	if !strings.Contains(stdout, `"partial": true`) {
		t.Errorf("raw JSON missing partial:true:\n%s", stdout)
	}
	if strings.Contains(stdout, `"engine"`) || strings.Contains(stdout, `"partitioning"`) {
		t.Errorf("raw JSON carries detail SQLite cannot answer:\n%s", stdout)
	}
	if detail.Engine != "" || detail.Partitioning != nil {
		t.Errorf("detail = %+v, want no engine/partitioning for SQLite", detail)
	}
}
