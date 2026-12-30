package db_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
	_ "modernc.org/sqlite"
)

func TestSQLite_Conformance(t *testing.T) {
	runClientConformance(t, sqliteConformanceFixture(t))
}

// sqliteConformanceFixture seeds through a writable handle because the client
// under test opens query_only.
func sqliteConformanceFixture(t *testing.T) conformanceFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.db")

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	for _, stmt := range []string{
		"CREATE TABLE dc_customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT)",
		`CREATE TABLE dc_orders (
			id          INTEGER PRIMARY KEY,
			customer_id INTEGER NOT NULL REFERENCES dc_customers(id),
			amount      NUMERIC NOT NULL
		)`,
		"CREATE UNIQUE INDEX dc_customers_email_idx ON dc_customers(email)",
		"CREATE VIEW dc_active_customers AS SELECT * FROM dc_customers",
		"CREATE TABLE dc_pair (a INTEGER NOT NULL, b INTEGER NOT NULL, PRIMARY KEY (a, b))",
		`CREATE TABLE dc_regions (
			country TEXT NOT NULL,
			code    TEXT NOT NULL,
			PRIMARY KEY (country, code)
		)`,
		`CREATE TABLE dc_sites (
			id          INTEGER PRIMARY KEY,
			country     TEXT NOT NULL,
			region_code TEXT NOT NULL,
			CONSTRAINT fk_site_region FOREIGN KEY (country, region_code)
				REFERENCES dc_regions(country, code)
		)`,
		"CREATE INDEX dc_customers_lower_name_idx ON dc_customers(lower(name))",
		"CREATE TABLE dc_probe (i INTEGER, f REAL, s TEXT, b BLOB, n TEXT, t DATETIME)",
		"INSERT INTO dc_customers (name, email) VALUES ('Alice', NULL)",
		`INSERT INTO dc_probe (i, f, s, b, n, t)
		 VALUES (7, 1.5, 'hello', X'6279746573', NULL, '2026-01-02 03:04:05')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			_ = raw.Close()
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close writable: %v", err)
	}

	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	return conformanceFixture{
		client:       client,
		dialect:      db.DialectSQLite,
		placeholders: [3]string{"?", "?", "?"},
	}
}

func TestSQLite_PrimaryKey(t *testing.T) {
	path := writableSQLite(t,
		"CREATE TABLE dc_rowid (id INTEGER PRIMARY KEY, v TEXT)",
		"CREATE TABLE dc_tags (slug TEXT PRIMARY KEY, label TEXT) WITHOUT ROWID",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	for table, want := range map[string][]string{
		"dc_rowid": {"id"},
		"dc_tags":  {"slug"},
	} {
		got, err := client.PrimaryKeyColumns(context.Background(), table)
		if err != nil {
			t.Fatalf("PrimaryKeyColumns(%s): %v", table, err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("PrimaryKeyColumns(%s) = %v, want %v", table, got, want)
		}
	}
}

func TestSQLite_TableSizes(t *testing.T) {
	path := writableSQLite(t,
		"CREATE TABLE dc_big (id INTEGER PRIMARY KEY, v TEXT)",
		"CREATE INDEX dc_big_v_idx ON dc_big(v)",
		`INSERT INTO dc_big (v)
		 WITH RECURSIVE gen(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM gen WHERE x < 3000)
		 SELECT 'value-' || x || printf('%200s', 'x') FROM gen`,
		"CREATE TABLE dc_small (id INTEGER PRIMARY KEY, v TEXT)",
		"CREATE VIEW dc_big_view AS SELECT * FROM dc_big",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	sp, ok := client.(db.TableSizesProvider)
	if !ok {
		t.Fatal("sqliteClient does not implement TableSizesProvider")
	}
	sizes, err := sp.TableSizes(context.Background())
	if err != nil {
		t.Fatalf("TableSizes: %v", err)
	}
	big, ok := sizes["dc_big"]
	if !ok {
		t.Fatalf("TableSizes missing dc_big: %v", sizes)
	}
	small, ok := sizes["dc_small"]
	if !ok {
		t.Fatalf("TableSizes missing dc_small: %v", sizes)
	}
	if big <= small {
		t.Errorf("TableSizes dc_big = %d, want > dc_small = %d", big, small)
	}
	if _, ok := sizes["dc_big_view"]; ok {
		t.Errorf("TableSizes includes view dc_big_view = %d, want absent", sizes["dc_big_view"])
	}
}

// FTS5 creates shadow tables that are not user tables. ListTables must hide
// them, and the fail-fast schema load must not error on the virtual table.
func TestSQLite_VirtualTable(t *testing.T) {
	path := writableSQLite(t,
		"CREATE VIRTUAL TABLE dc_docs USING fts5(body)",
		"INSERT INTO dc_docs (body) VALUES ('hello')",
		"CREATE TABLE dc_auto (id INTEGER PRIMARY KEY AUTOINCREMENT, v TEXT)",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	ctx := context.Background()

	entries, err := client.ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	names := tableEntryNames(entries)
	assertContains(t, names, "dc_docs")
	for _, internal := range []string{"dc_docs_data", "dc_docs_idx", "dc_docs_content", "dc_docs_docsize", "dc_docs_config", "sqlite_sequence"} {
		if slices.Contains(names, internal) {
			t.Errorf("internal table %q leaked into the table list", internal)
		}
	}

	if _, err := client.Describe(ctx, "dc_docs"); err != nil {
		t.Errorf("Describe: %v", err)
	}
	if _, err := client.Indexes(ctx, "dc_docs"); err != nil {
		t.Errorf("Indexes: %v", err)
	}
	if _, err := client.ForeignKeys(ctx, "dc_docs"); err != nil {
		t.Errorf("ForeignKeys: %v", err)
	}
}

// A table name is data. The introspection pragmas must not run it as SQL.
func TestSQLite_HostileTableName(t *testing.T) {
	const hostile = `x); DROP TABLE users; --`
	path := writableSQLite(t,
		"CREATE TABLE users (id INTEGER PRIMARY KEY)",
		`CREATE TABLE "x); DROP TABLE users; --" (y TEXT)`,
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	ctx := context.Background()

	entries, err := client.ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	assertContains(t, tableEntryNames(entries), hostile)

	cols, err := client.Describe(ctx, hostile)
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if len(cols) != 1 || cols[0].Name != "y" {
		t.Errorf("Describe = %+v, want one column y", cols)
	}
	if _, err := client.PrimaryKeyColumns(ctx, hostile); err != nil {
		t.Errorf("PrimaryKeyColumns: %v", err)
	}

	after, err := client.ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	assertContains(t, tableEntryNames(after), "users")
}

func TestSQLite_PartialIndex(t *testing.T) {
	path := writableSQLite(t,
		"CREATE TABLE dc_partial (id INTEGER PRIMARY KEY, n INT, v TEXT)",
		"CREATE INDEX dc_partial_idx ON dc_partial(n) WHERE n > 0",
		"CREATE INDEX dc_full_idx ON dc_partial(v)",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	ctx := context.Background()

	if _, ok := client.(db.TableDetailProvider); ok {
		t.Error("sqliteClient implements TableDetailProvider, want it not to")
	}

	idxs, err := client.Indexes(ctx, "dc_partial")
	if err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	byName := map[string]db.Index{}
	for _, ix := range idxs {
		byName[ix.Name] = ix
	}
	if ix, ok := byName["dc_partial_idx"]; !ok {
		t.Fatalf("Indexes missing dc_partial_idx: %v", byName)
	} else if ix.Partial == nil || !*ix.Partial {
		t.Errorf("dc_partial_idx Partial = %v, want true pointer", ix.Partial)
	}
	if ix, ok := byName["dc_full_idx"]; ok && (ix.Partial == nil || *ix.Partial) {
		t.Errorf("dc_full_idx Partial = %v, want false pointer", ix.Partial)
	}

	introspector, ok := client.(db.Introspector)
	if !ok {
		t.Fatal("sqliteClient does not implement Introspector")
	}
	schemas, err := introspector.IntrospectSchema(ctx)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	found := false
	for _, s := range schemas {
		if s.Name != "dc_partial" {
			continue
		}
		found = true
		for _, ix := range s.Indexes {
			if ix.Name == "dc_partial_idx" && (ix.Partial == nil || !*ix.Partial) {
				t.Errorf("bulk dc_partial_idx Partial = %v, want true", ix.Partial)
			}
		}
	}
	if !found {
		t.Fatal("IntrospectSchema missing dc_partial")
	}
}

func TestSQLite_ServerInfo(t *testing.T) {
	path := writableSQLite(t, "CREATE TABLE dc_info (id INTEGER PRIMARY KEY)")
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	ctx := context.Background()

	provider, ok := client.(db.ServerInfoProvider)
	if !ok {
		t.Fatal("sqliteClient does not implement ServerInfoProvider")
	}
	info, err := provider.ServerInfo(ctx)
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	rows, err := client.Query(ctx, "SELECT sqlite_version() AS version")
	if err != nil {
		t.Fatalf("sqlite_version: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("sqlite_version rows = %v, want one row", rows)
	}
	if want := valueString(rows[0]["version"]); info.Version != want {
		t.Errorf("Version = %q, want sqlite_version() %q", info.Version, want)
	}
	if info.Variant != "SQLite" {
		t.Errorf("Variant = %q, want SQLite", info.Variant)
	}
	if info.Encoding != "UTF-8" {
		t.Errorf("Encoding = %q, want UTF-8", info.Encoding)
	}
	if info.Database == "" {
		t.Error("Database is empty")
	}
	if info.CurrentUser != "" || info.TimeZone != "" || info.SystemTimeZone != "" || info.Collation != "" {
		t.Errorf("want empty user/timezone/collation, got %+v", info)
	}
	foundCompile := false
	foundEncodingSetting := false
	for _, setting := range info.Settings {
		if setting.Scope == db.SettingScopeCompile && setting.Name != "" {
			foundCompile = true
		}
		if setting.Scope == db.SettingScopeDatabase && setting.Name == "encoding" {
			foundEncodingSetting = true
			if setting.Value != info.Encoding {
				t.Errorf("encoding setting = %q, want headline encoding %q", setting.Value, info.Encoding)
			}
		}
	}
	if !foundCompile {
		t.Error("Settings missing a compile-scope option")
	}
	if !foundEncodingSetting {
		t.Error("Settings missing the database-scope encoding setting")
	}
	if len(info.Extensions) == 0 {
		t.Error("Extensions is empty, want pragma_module_list entries")
	}
	for i, ext := range info.Extensions {
		if strings.HasPrefix(ext.Name, "pragma_") {
			t.Errorf("Extensions[%d] = %q, want pragma_* pseudo-modules filtered out", i, ext.Name)
		}
		if i > 0 && info.Extensions[i-1].Name > ext.Name {
			t.Errorf("Extensions not sorted by name: %q before %q", info.Extensions[i-1].Name, ext.Name)
		}
	}
}
