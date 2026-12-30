package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

type schemaOnlyFake struct {
	tables  []TableEntry
	cols    []Column
	fks     []ForeignKey
	indexes []Index
	pk      []string
	stats   TableStats
	sizes   map[string]int64
	info    ServerInfo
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

func (f *schemaOnlyFake) ServerInfo(_ context.Context) (ServerInfo, error) {
	return f.info, nil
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

func TestSchemaOnlyClient_IntrospectSchemaDelegatesInBulk(t *testing.T) {
	fake := &rateLimitIntrospectingFake{
		rateLimitFake: &rateLimitFake{},
		schemas: []TableSchema{
			{Name: "users", Kind: KindTable, Columns: []Column{{Name: "id", Type: "integer"}}},
			{Name: "orders", Kind: KindTable},
		},
	}
	client := NewSchemaOnlyClient(fake)

	introspector, ok := any(client).(Introspector)
	if !ok {
		t.Fatal("SchemaOnlyClient does not implement Introspector, want bulk delegation")
	}
	schemas, err := introspector.IntrospectSchema(context.Background())
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	if len(schemas) != 2 || schemas[0].Columns[0].Name != "id" {
		t.Errorf("IntrospectSchema = %+v, want users with id column and orders", schemas)
	}
	if fake.introspectCalls != 1 || fake.listCalls != 0 || fake.describeCalls != 0 || fake.fkCalls != 0 || fake.indexCalls != 0 {
		t.Errorf("inner calls: introspect=%d list=%d describe=%d fk=%d indexes=%d, want 1, 0, 0, 0, 0",
			fake.introspectCalls, fake.listCalls, fake.describeCalls, fake.fkCalls, fake.indexCalls)
	}
	if _, err := client.Query(context.Background(), "SELECT * FROM users"); !errors.Is(err, ErrSchemaOnly) {
		t.Errorf("Query error = %v, want errors.Is ErrSchemaOnly", err)
	}
}

func TestSchemaOnlyClient_IntrospectSchemaPerTableFallback(t *testing.T) {
	fake := &rateLimitFake{
		tables: []TableEntry{
			{Name: "users", Kind: KindTable},
			{Name: "user_totals", Kind: KindView},
		},
		cols:    []Column{{Name: "id", Type: "integer"}},
		fks:     []ForeignKey{{Column: "org_id", ReferencedTable: "orgs", ReferencedColumn: "id"}},
		indexes: []Index{{Name: "users_pkey", Columns: []string{"id"}, Unique: true}},
	}
	if _, ok := any(fake).(Introspector); ok {
		t.Fatal("rateLimitFake must not implement Introspector; the fallback path depends on it")
	}
	client := NewSchemaOnlyClient(fake)

	introspector, ok := any(client).(Introspector)
	if !ok {
		t.Fatal("SchemaOnlyClient does not implement Introspector, want bulk delegation")
	}
	schemas, err := introspector.IntrospectSchema(context.Background())
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	if len(schemas) != 2 {
		t.Fatalf("want 2 schemas, got %d", len(schemas))
	}
	if schemas[0].Name != "users" || schemas[0].Kind != KindTable || schemas[1].Name != "user_totals" || schemas[1].Kind != KindView {
		t.Errorf("want users table then user_totals view, got %+v", schemas)
	}
	if len(schemas[0].Columns) != 1 || len(schemas[0].ForeignKeys) != 1 {
		t.Errorf("users: want 1 column and 1 FK, got %+v", schemas[0])
	}
	if len(schemas[0].Indexes) != 1 {
		t.Errorf("users: want 1 index, got %+v", schemas[0].Indexes)
	}
	if len(schemas[1].Indexes) != 0 {
		t.Errorf("view: want no indexes, got %+v", schemas[1].Indexes)
	}
	if fake.listCalls != 1 || fake.describeCalls != 2 || fake.fkCalls != 2 || fake.indexCalls != 1 || fake.queryCalls != 0 {
		t.Errorf("inner calls: list=%d describe=%d fk=%d indexes=%d query=%d, want 1, 2, 2, 1, 0",
			fake.listCalls, fake.describeCalls, fake.fkCalls, fake.indexCalls, fake.queryCalls)
	}
	if _, err := client.Query(context.Background(), "SELECT * FROM users"); !errors.Is(err, ErrSchemaOnly) {
		t.Errorf("Query error = %v, want errors.Is ErrSchemaOnly", err)
	}
}

func TestSchemaOnlyClient_ChainThroughLoggingAndRateLimitPacesOnce(t *testing.T) {
	fake := &rateLimitIntrospectingFake{
		rateLimitFake: &rateLimitFake{
			tables: []TableEntry{
				{Name: "t1", Kind: KindTable},
				{Name: "t2", Kind: KindTable},
				{Name: "t3", Kind: KindTable},
			},
			cols:    []Column{{Name: "id", Type: "integer"}},
			fks:     []ForeignKey{{Column: "org_id", ReferencedTable: "orgs", ReferencedColumn: "id"}},
			indexes: []Index{{Name: "t1_pkey", Columns: []string{"id"}, Unique: true}},
		},
		schemas: []TableSchema{
			{Name: "t1", Kind: KindTable},
			{Name: "t2", Kind: KindTable},
			{Name: "t3", Kind: KindTable},
		},
	}
	var wrapped Client = NewRateLimitedClient(fake, 50*time.Millisecond)
	wrapped = NewSchemaOnlyClient(wrapped)
	client := NewLoggingClient(wrapped, NewQueryLog())

	introspector, ok := any(client).(Introspector)
	if !ok {
		t.Fatal("LoggingClient does not implement Introspector")
	}
	start := time.Now()
	schemas, err := introspector.IntrospectSchema(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	if len(schemas) != 3 {
		t.Errorf("want 3 schemas, got %d", len(schemas))
	}
	if fake.introspectCalls != 1 || fake.listCalls != 0 || fake.describeCalls != 0 || fake.fkCalls != 0 || fake.indexCalls != 0 {
		t.Errorf("inner calls: introspect=%d list=%d describe=%d fk=%d indexes=%d, want 1, 0, 0, 0, 0",
			fake.introspectCalls, fake.listCalls, fake.describeCalls, fake.fkCalls, fake.indexCalls)
	}
	if elapsed >= 200*time.Millisecond {
		t.Errorf("chain IntrospectSchema took %v, want well under per-table pacing at 50ms", elapsed)
	}
}

func TestSchemaOnlyClient_ServerInfoDelegates(t *testing.T) {
	inner := &schemaOnlyFake{info: ServerInfo{Version: "16.4", Variant: "PostgreSQL", Database: "app"}}
	client := NewSchemaOnlyClient(inner)

	info, err := client.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if info.Version != "16.4" || info.Database != "app" {
		t.Errorf("ServerInfo = %+v, want PostgreSQL 16.4 database app", info)
	}
}

func TestSchemaOnlyClient_ServerInfoUnsupportedInner(t *testing.T) {
	client := NewSchemaOnlyClient(&bareClient{inner: &schemaOnlyFake{}})
	if _, err := client.ServerInfo(context.Background()); err == nil || err.Error() != "server info not available for this database" {
		t.Errorf("ServerInfo error = %v, want server info not available for this database", err)
	}
}
