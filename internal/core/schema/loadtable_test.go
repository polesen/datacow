package schema_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/schema"
	_ "modernc.org/sqlite"
)

// A client without the bulk introspector falls back to the per-table methods and
// skips indexes for a view.
type perTableStubClient struct {
	entries     []db.TableEntry
	described   []string
	indexed     []string
	foreignKeys []string
	primaryKeys []string
}

func (s *perTableStubClient) Ping(context.Context) error { return nil }

func (s *perTableStubClient) ListTables(context.Context) ([]db.TableEntry, error) {
	return s.entries, nil
}

func (s *perTableStubClient) Describe(_ context.Context, table string) ([]db.Column, error) {
	s.described = append(s.described, table)
	return []db.Column{{Name: "id"}}, nil
}

func (s *perTableStubClient) ForeignKeys(_ context.Context, table string) ([]db.ForeignKey, error) {
	s.foreignKeys = append(s.foreignKeys, table)
	return nil, nil
}

func (s *perTableStubClient) Indexes(_ context.Context, table string) ([]db.Index, error) {
	s.indexed = append(s.indexed, table)
	return []db.Index{{Name: table + "_idx", Columns: []string{"id"}}}, nil
}

func (s *perTableStubClient) PrimaryKeyColumns(_ context.Context, table string) ([]string, error) {
	s.primaryKeys = append(s.primaryKeys, table)
	return []string{"id"}, nil
}

func (s *perTableStubClient) Query(context.Context, string, ...any) ([]map[string]any, error) {
	return nil, nil
}

func (s *perTableStubClient) Placeholder(n int) string { return "$" + strconv.Itoa(n) }
func (s *perTableStubClient) Dialect() db.Dialect      { return db.DialectPostgres }
func (s *perTableStubClient) Close() error             { return nil }

// A client that can answer in bulk must still get the per-table calls: LoadTable
// is isolated to one table by design.
func TestLoadTable_UsesPerTableCalls(t *testing.T) {
	client := &perTableStubClient{entries: []db.TableEntry{
		{Name: "view1", Kind: db.KindView},
		{Name: "table1", Kind: db.KindTable},
	}}

	detail, err := schema.LoadTable(context.Background(), client, "table1")
	if err != nil {
		t.Fatalf("LoadTable: %v", err)
	}
	if detail.Name != "table1" || len(detail.PrimaryKey) != 1 {
		t.Errorf("detail = %+v", detail)
	}
	if len(detail.Indexes) != 1 {
		t.Errorf("table indexes = %+v, want one", detail.Indexes)
	}
	if strings.Join(client.described, ",") != "table1" {
		t.Errorf("described = %v, want only table1", client.described)
	}

	if _, err := schema.LoadTable(context.Background(), client, "view1"); err != nil {
		t.Fatalf("LoadTable(view): %v", err)
	}
	if len(client.indexed) != 1 {
		t.Errorf("indexed = %v, want only table1 (a view has no indexes)", client.indexed)
	}
}

// A broken sibling must not fail LoadTable. SQLite keeps a view whose base table
// was dropped and still reports the database as healthy; the bulk Load dies on
// that view, so LoadTable must never take the bulk path.
func TestLoadTable_IgnoresBrokenSibling(t *testing.T) {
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

	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()

	detail, err := schema.LoadTable(ctx, client, "users")
	if err != nil {
		t.Fatalf("LoadTable(users): %v", err)
	}
	if detail.Name != "users" || strings.Join(detail.PrimaryKey, ",") != "id" {
		t.Errorf("detail = %+v", detail)
	}
	if len(detail.Columns) != 2 {
		t.Errorf("columns = %+v, want two", detail.Columns)
	}

	entries, err := client.ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	var sawView bool
	for _, e := range entries {
		if e.Name == "stale_view" && e.Kind == db.KindView {
			sawView = true
		}
	}
	if !sawView {
		t.Errorf("stale_view missing from %+v", entries)
	}

	// Documents why LoadTable cannot delegate to the bulk read.
	if _, err := schema.Load(ctx, client); err == nil {
		t.Error("schema.Load succeeded on a stale view; the isolation test no longer proves anything")
	}
}
