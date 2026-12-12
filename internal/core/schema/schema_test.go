package schema_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/schema"
)

func TestLoad_Postgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	writer, err := db.ConnectWritable(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = writer.Close() }()
	if err := writer.Ping(context.Background()); err != nil {
		t.Skipf("postgres not reachable: %v", err)
	}

	ctx := context.Background()
	for _, stmt := range []string{
		"DROP TABLE IF EXISTS sc_items",
		"DROP TABLE IF EXISTS sc_categories",
		"CREATE TABLE sc_categories (id SERIAL PRIMARY KEY, label TEXT NOT NULL)",
		"CREATE INDEX sc_categories_label_idx ON sc_categories(label)",
		`CREATE TABLE sc_items (
			id          SERIAL PRIMARY KEY,
			category_id INT REFERENCES sc_categories(id),
			name        TEXT NOT NULL
		)`,
	} {
		if _, err := writer.Query(ctx, stmt); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	defer func() {
		writer.Query(ctx, "DROP TABLE IF EXISTS sc_items")      //nolint:errcheck
		writer.Query(ctx, "DROP TABLE IF EXISTS sc_categories") //nolint:errcheck
	}()

	client, err := db.Connect(dsn)
	if err != nil {
		t.Fatalf("connect read-only: %v", err)
	}
	defer func() { _ = client.Close() }()

	tables, err := schema.Load(ctx, client)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	found := map[string]*schema.Table{}
	for i := range tables {
		found[tables[i].Name] = &tables[i]
	}

	cats, ok := found["sc_categories"]
	if !ok {
		t.Error("sc_categories missing from schema")
	} else {
		// Indexes should be populated; the explicit label index must be present.
		foundLabelIdx := false
		for _, ix := range cats.Indexes {
			if ix.Name == "sc_categories_label_idx" {
				foundLabelIdx = true
				break
			}
		}
		if !foundLabelIdx {
			t.Errorf("sc_categories_label_idx not found in indexes: %v", cats.Indexes)
		}
	}

	items, ok := found["sc_items"]
	if !ok {
		t.Fatal("sc_items missing from schema")
	}
	if len(items.ForeignKeys) != 1 {
		t.Errorf("sc_items FK count: got %d, want 1", len(items.ForeignKeys))
	}

	// ReferencedBy: sc_categories must have one inbound FK from sc_items.
	if cats == nil {
		t.Fatal("sc_categories was nil, cannot check ReferencedBy")
	}
	if len(cats.ReferencedBy) != 1 {
		t.Errorf("sc_categories.ReferencedBy count: got %d, want 1", len(cats.ReferencedBy))
	} else {
		ibfk := cats.ReferencedBy[0]
		if ibfk.FromTable != "sc_items" {
			t.Errorf("ReferencedBy[0].FromTable = %q, want %q", ibfk.FromTable, "sc_items")
		}
		if ibfk.FromColumn != "category_id" {
			t.Errorf("ReferencedBy[0].FromColumn = %q, want %q", ibfk.FromColumn, "category_id")
		}
		if ibfk.ToColumn != "id" {
			t.Errorf("ReferencedBy[0].ToColumn = %q, want %q", ibfk.ToColumn, "id")
		}
	}

	// sc_items is not referenced by any table in the test schema.
	if len(items.ReferencedBy) != 0 {
		t.Errorf("sc_items.ReferencedBy count: got %d, want 0", len(items.ReferencedBy))
	}
}

// bulkStubClient answers through Introspector only; every per-table method
// reports that Load took the wrong path.
type bulkStubClient struct {
	schemas []db.TableSchema
}

func (s *bulkStubClient) Ping(context.Context) error { return nil }

func (s *bulkStubClient) IntrospectSchema(context.Context) ([]db.TableSchema, error) {
	return s.schemas, nil
}

func (s *bulkStubClient) ListTables(context.Context) ([]db.TableEntry, error) {
	return nil, errors.New("per-table ListTables called")
}

func (s *bulkStubClient) Describe(context.Context, string) ([]db.Column, error) {
	return nil, errors.New("per-table Describe called")
}

func (s *bulkStubClient) ForeignKeys(context.Context, string) ([]db.ForeignKey, error) {
	return nil, errors.New("per-table ForeignKeys called")
}

func (s *bulkStubClient) Indexes(context.Context, string) ([]db.Index, error) {
	return nil, errors.New("per-table Indexes called")
}

func (s *bulkStubClient) PrimaryKeyColumns(context.Context, string) ([]string, error) {
	return nil, nil
}

func (s *bulkStubClient) Query(context.Context, string, ...any) ([]map[string]any, error) {
	return nil, nil
}

func (s *bulkStubClient) Placeholder(n int) string { return "$" + strconv.Itoa(n) }
func (s *bulkStubClient) Dialect() db.Dialect      { return db.DialectPostgres }
func (s *bulkStubClient) Close() error             { return nil }

func TestLoad_Introspector(t *testing.T) {
	client := &bulkStubClient{schemas: []db.TableSchema{
		{
			Name:    "categories",
			Kind:    db.KindTable,
			Columns: []db.Column{{Name: "id", Type: "integer"}},
			Indexes: []db.Index{{Name: "categories_pkey", Columns: []string{"id"}, Unique: true}},
		},
		{
			Name:    "items",
			Kind:    db.KindTable,
			Columns: []db.Column{{Name: "id"}, {Name: "category_id"}},
			ForeignKeys: []db.ForeignKey{{
				Column: "category_id", ReferencedTable: "categories", ReferencedColumn: "id",
			}},
		},
	}}

	tables, err := schema.Load(context.Background(), client)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(tables) != 2 {
		t.Fatalf("want 2 tables, got %d", len(tables))
	}
	if tables[0].Name != "categories" || tables[1].Name != "items" {
		t.Errorf("want introspector order, got %s, %s", tables[0].Name, tables[1].Name)
	}
	if len(tables[0].Columns) != 1 || tables[0].Columns[0].Name != "id" {
		t.Errorf("categories columns: got %+v", tables[0].Columns)
	}
	if len(tables[0].Indexes) != 1 || tables[0].Indexes[0].Name != "categories_pkey" {
		t.Errorf("categories indexes: got %+v", tables[0].Indexes)
	}
	want := []schema.InboundFK{{FromTable: "items", FromColumn: "category_id", ToColumn: "id"}}
	if !slices.Equal(tables[0].ReferencedBy, want) {
		t.Errorf("categories.ReferencedBy: got %+v, want %+v", tables[0].ReferencedBy, want)
	}
	if len(tables[1].ReferencedBy) != 0 {
		t.Errorf("items.ReferencedBy: got %+v, want none", tables[1].ReferencedBy)
	}
}
