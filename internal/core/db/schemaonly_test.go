package db

import (
	"context"
	"errors"
	"testing"
)

type schemaOnlyFake struct {
	tables  []TableEntry
	cols    []Column
	fks     []ForeignKey
	indexes []Index
	pk      []string
	stats   TableStats
	sizes   map[string]int64
	closed  bool
}

func (f *schemaOnlyFake) Ping(_ context.Context) error { return nil }
func (f *schemaOnlyFake) ListTables(_ context.Context) ([]TableEntry, error) {
	return f.tables, nil
}

func (f *schemaOnlyFake) Describe(_ context.Context, _ string) ([]Column, error) {
	return f.cols, nil
}

func (f *schemaOnlyFake) ForeignKeys(_ context.Context, _ string) ([]ForeignKey, error) {
	return f.fks, nil
}

func (f *schemaOnlyFake) Indexes(_ context.Context, _ string) ([]Index, error) {
	return f.indexes, nil
}

func (f *schemaOnlyFake) PrimaryKeyColumns(_ context.Context, _ string) ([]string, error) {
	return f.pk, nil
}

func (f *schemaOnlyFake) Query(_ context.Context, _ string, _ ...any) ([]map[string]any, error) {
	return []map[string]any{{"id": 1}}, nil
}
func (f *schemaOnlyFake) Placeholder(n int) string { return "?" }
func (f *schemaOnlyFake) Dialect() Dialect         { return DialectSQLite }
func (f *schemaOnlyFake) Close() error             { f.closed = true; return nil }
func (f *schemaOnlyFake) TableStats(_ context.Context, _ string) (TableStats, error) {
	return f.stats, nil
}

func (f *schemaOnlyFake) TableSizes(_ context.Context) (map[string]int64, error) {
	return f.sizes, nil
}

func TestSchemaOnlyClient_RefusesRowData(t *testing.T) {
	client := NewSchemaOnlyClient(&schemaOnlyFake{})

	if _, err := client.Query(context.Background(), "SELECT * FROM users"); !errors.Is(err, ErrSchemaOnly) {
		t.Errorf("Query error = %v, want errors.Is ErrSchemaOnly", err)
	}
	if _, err := client.QueryColumnNames(context.Background(), "SELECT * FROM users"); !errors.Is(err, ErrSchemaOnly) {
		t.Errorf("QueryColumnNames error = %v, want errors.Is ErrSchemaOnly", err)
	}
}

func TestSchemaOnlyClient_DelegatesCatalogAndStats(t *testing.T) {
	rowEstimate := int64(42)
	inner := &schemaOnlyFake{
		tables:  []TableEntry{{Name: "users", Kind: KindTable}},
		cols:    []Column{{Name: "id", Type: "integer"}},
		fks:     []ForeignKey{{Column: "org_id", ReferencedTable: "orgs", ReferencedColumn: "id"}},
		indexes: []Index{{Name: "users_pkey", Columns: []string{"id"}, Unique: true}},
		pk:      []string{"id"},
		stats:   TableStats{RowEstimate: &rowEstimate},
	}
	client := NewSchemaOnlyClient(inner)
	ctx := context.Background()

	if err := client.Ping(ctx); err != nil {
		t.Errorf("Ping: %v", err)
	}
	tables, err := client.ListTables(ctx)
	if err != nil || len(tables) != 1 || tables[0].Name != "users" {
		t.Errorf("ListTables = %v, %v", tables, err)
	}
	cols, err := client.Describe(ctx, "users")
	if err != nil || len(cols) != 1 || cols[0].Name != "id" {
		t.Errorf("Describe = %v, %v", cols, err)
	}
	fks, err := client.ForeignKeys(ctx, "users")
	if err != nil || len(fks) != 1 || fks[0].ReferencedTable != "orgs" {
		t.Errorf("ForeignKeys = %v, %v", fks, err)
	}
	indexes, err := client.Indexes(ctx, "users")
	if err != nil || len(indexes) != 1 || indexes[0].Name != "users_pkey" {
		t.Errorf("Indexes = %v, %v", indexes, err)
	}
	pk, err := client.PrimaryKeyColumns(ctx, "users")
	if err != nil || len(pk) != 1 || pk[0] != "id" {
		t.Errorf("PrimaryKeyColumns = %v, %v", pk, err)
	}
	if client.Placeholder(1) != "?" {
		t.Errorf("Placeholder = %q, want ?", client.Placeholder(1))
	}
	if client.Dialect() != DialectSQLite {
		t.Errorf("Dialect = %q, want sqlite", client.Dialect())
	}
	stats, err := client.TableStats(ctx, "users")
	if err != nil || stats.RowEstimate == nil || *stats.RowEstimate != 42 {
		t.Errorf("TableStats = %+v, %v", stats, err)
	}
	if err := client.Close(); err != nil || !inner.closed {
		t.Errorf("Close = %v closed=%v, want nil and true", err, inner.closed)
	}
}

type bareClient struct{ inner *schemaOnlyFake }

func (c *bareClient) Ping(ctx context.Context) error { return c.inner.Ping(ctx) }
func (c *bareClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	return c.inner.ListTables(ctx)
}

func (c *bareClient) Describe(ctx context.Context, table string) ([]Column, error) {
	return c.inner.Describe(ctx, table)
}

func (c *bareClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	return c.inner.ForeignKeys(ctx, table)
}

func (c *bareClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	return c.inner.Indexes(ctx, table)
}

func (c *bareClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	return c.inner.PrimaryKeyColumns(ctx, table)
}

func (c *bareClient) Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	return c.inner.Query(ctx, sql, args...)
}
func (c *bareClient) Placeholder(n int) string { return c.inner.Placeholder(n) }
func (c *bareClient) Dialect() Dialect         { return c.inner.Dialect() }
func (c *bareClient) Close() error             { return c.inner.Close() }

func TestSchemaOnlyClient_TableSizesDelegates(t *testing.T) {
	inner := &schemaOnlyFake{sizes: map[string]int64{"users": 2048, "orders": 0}}
	client := NewSchemaOnlyClient(inner)

	sizes, err := client.TableSizes(context.Background())
	if err != nil {
		t.Fatalf("TableSizes: %v", err)
	}
	if sizes["users"] != 2048 {
		t.Errorf("TableSizes users = %d, want 2048", sizes["users"])
	}
	if zero, ok := sizes["orders"]; !ok || zero != 0 {
		t.Errorf("TableSizes orders = %d, %v, want present 0", zero, ok)
	}
}

func TestSchemaOnlyClient_TableSizesUnsupportedInner(t *testing.T) {
	client := NewSchemaOnlyClient(&bareClient{inner: &schemaOnlyFake{}})
	if _, err := client.TableSizes(context.Background()); err == nil || err.Error() != "table sizes not available for this database" {
		t.Errorf("TableSizes error = %v, want table sizes not available for this database", err)
	}
}

func TestSchemaOnlyClient_TableStatsUnsupportedInner(t *testing.T) {
	client := NewSchemaOnlyClient(&bareClient{inner: &schemaOnlyFake{}})
	if _, err := client.TableStats(context.Background(), "users"); err == nil || err.Error() != "statistics not available for this database" {
		t.Errorf("TableStats error = %v, want statistics not available for this database", err)
	}
}
