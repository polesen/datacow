package db

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// stubClient is a minimal db.Client for testing LoggingClient.
type stubClient struct {
	tables  []TableEntry
	cols    []Column
	fks     []ForeignKey
	indexes []Index
	rows    []map[string]any
}

func (s *stubClient) Ping(_ context.Context) error { return nil }
func (s *stubClient) ListTables(_ context.Context) ([]TableEntry, error) {
	return s.tables, nil
}

func (s *stubClient) Describe(_ context.Context, _ string) ([]Column, error) {
	return s.cols, nil
}

func (s *stubClient) ForeignKeys(_ context.Context, _ string) ([]ForeignKey, error) {
	return s.fks, nil
}

func (s *stubClient) Indexes(_ context.Context, _ string) ([]Index, error) {
	return s.indexes, nil
}

func (s *stubClient) PrimaryKeyColumns(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}

func (s *stubClient) Query(_ context.Context, _ string, _ ...any) ([]map[string]any, error) {
	return s.rows, nil
}
func (s *stubClient) Placeholder(n int) string { return fmt.Sprintf("$%d", n) }
func (s *stubClient) Dialect() Dialect         { return DialectPostgres }
func (s *stubClient) Close() error             { return nil }

func TestLoggingClient_ListTables(t *testing.T) {
	stub := &stubClient{tables: []TableEntry{
		{Name: "orders", Kind: KindTable},
		{Name: "users", Kind: KindTable},
		{Name: "products", Kind: KindView},
	}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	tables, err := lc.ListTables(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tables) != 3 {
		t.Fatalf("want 3 tables, got %d", len(tables))
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.Label != "list tables" {
		t.Errorf("want label 'list tables', got %q", e.Label)
	}
	if e.Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem, got %v", e.Kind)
	}
	if e.SQL != "" {
		t.Errorf("want empty SQL, got %q", e.SQL)
	}
	if e.RowCount != 3 {
		t.Errorf("want rowCount=3, got %d", e.RowCount)
	}
}

func TestLoggingClient_Describe(t *testing.T) {
	stub := &stubClient{cols: []Column{{Name: "id"}, {Name: "name"}}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	_, err := lc.Describe(context.Background(), "orders")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.Label != "describe orders" {
		t.Errorf("want label 'describe orders', got %q", e.Label)
	}
	if e.Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem")
	}
	if e.RowCount != 2 {
		t.Errorf("want rowCount=2, got %d", e.RowCount)
	}
}

func TestLoggingClient_ForeignKeys(t *testing.T) {
	stub := &stubClient{fks: []ForeignKey{{Column: "user_id", ReferencedTable: "users", ReferencedColumn: "id"}}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	_, err := lc.ForeignKeys(context.Background(), "orders")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.Label != "FK orders" {
		t.Errorf("want label 'FK orders', got %q", e.Label)
	}
	if e.Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem")
	}
}

func TestLoggingClient_Query_User(t *testing.T) {
	stub := &stubClient{rows: []map[string]any{{"id": 1}, {"id": 2}}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	sql := "SELECT * FROM orders LIMIT 50"
	_, err := lc.Query(context.Background(), sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.Label != "query" {
		t.Errorf("want label 'query', got %q", e.Label)
	}
	if e.SQL != sql {
		t.Errorf("want SQL=%q, got %q", sql, e.SQL)
	}
	if e.Kind != QueryKindUser {
		t.Errorf("want QueryKindUser")
	}
	if e.RowCount != 2 {
		t.Errorf("want rowCount=2, got %d", e.RowCount)
	}
}

func TestLoggingClient_Query_System(t *testing.T) {
	stub := &stubClient{rows: []map[string]any{{"col": "id"}}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	sql := "SELECT * FROM (SELECT id FROM orders) AS _dc_schema LIMIT 1"
	_, err := lc.Query(context.Background(), sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	e := history[0]
	if e.Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem for _DC_SCHEMA query, got %v", e.Kind)
	}
}

func TestKindFromSQL(t *testing.T) {
	tests := []struct {
		sql  string
		want QueryKind
	}{
		{"SELECT * FROM orders", QueryKindUser},
		{"SELECT * FROM information_schema.columns", QueryKindSystem},
		{"SELECT * FROM INFORMATION_SCHEMA.tables", QueryKindSystem},
		{"SELECT nspname FROM pg_catalog.pg_namespace", QueryKindSystem},
		{"SELECT * FROM (SELECT 1) AS _dc_schema LIMIT 1", QueryKindSystem},
		{"SELECT count(*) FROM orders WHERE status = $1", QueryKindUser},
		{"SELECT COUNT(*) AS _dc_count FROM alerts", QueryKindSystem},
		{"SELECT COUNT(*) AS _dc_count FROM orders WHERE active = $1", QueryKindSystem},
	}
	for _, tc := range tests {
		got := kindFromSQL(tc.sql)
		if got != tc.want {
			t.Errorf("kindFromSQL(%q) = %v, want %v", tc.sql, got, tc.want)
		}
	}
}

func TestLoggingClient_PassThrough(t *testing.T) {
	stub := &stubClient{}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	if lc.Placeholder(1) != "$1" {
		t.Error("Placeholder should pass through to inner client")
	}
	if err := lc.Ping(context.Background()); err != nil {
		t.Error("Ping should pass through")
	}
}

// recordingStubClient records SQL through the ctx recorder, the way a real
// driver does, so LoggingClient entries carry the statements.
type recordingStubClient struct {
	stubClient
	listSQL  string
	querySQL string
}

func (s *recordingStubClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	finish := recordQuery(ctx, s.listSQL, nil)
	finish()
	return s.tables, nil
}

func (s *recordingStubClient) Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	finish := recordQuery(ctx, sql, args)
	finish()
	return s.rows, nil
}

func TestLoggingClient_ListTablesCapturesSQL(t *testing.T) {
	const listSQL = "SELECT table_name FROM pragma_table_list"
	stub := &recordingStubClient{
		stubClient: stubClient{tables: []TableEntry{{Name: "orders", Kind: KindTable}}},
		listSQL:    listSQL,
	}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	if _, err := lc.ListTables(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.SQL != listSQL {
		t.Errorf("want SQL=%q, got %q", listSQL, e.SQL)
	}
	if len(e.Statements) != 1 || e.Statements[0].SQL != listSQL {
		t.Errorf("want one recorded statement %q, got %+v", listSQL, e.Statements)
	}
}

func TestLoggingClient_QueryWithArgsCapturesStatement(t *testing.T) {
	const querySQL = "SELECT * FROM orders WHERE id = $1"
	stub := &recordingStubClient{
		stubClient: stubClient{rows: []map[string]any{{"id": 1}}},
		querySQL:   querySQL,
	}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	if _, err := lc.Query(context.Background(), querySQL, 1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if len(e.Statements) != 1 {
		t.Fatalf("want 1 statement, got %+v", e.Statements)
	}
	if len(e.Statements[0].Args) != 1 || e.Statements[0].Args[0] != 1 {
		t.Errorf("want args [1], got %v", e.Statements[0].Args)
	}
}

func TestLoggingClient_PrimaryKeyColumns(t *testing.T) {
	ql := NewQueryLog()
	lc := NewLoggingClient(&stubClient{}, ql)

	if _, err := lc.PrimaryKeyColumns(context.Background(), "orders"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	if history[0].Label != "pk orders" {
		t.Errorf("want label 'pk orders', got %q", history[0].Label)
	}
	if history[0].Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem, got %v", history[0].Kind)
	}
}

// sizesStubClient implements TableSizesProvider over the bare stubClient.
type sizesStubClient struct {
	stubClient
	sizes map[string]int64
}

func (s *sizesStubClient) TableSizes(_ context.Context) (map[string]int64, error) {
	return s.sizes, nil
}

func TestLoggingClient_TableSizes(t *testing.T) {
	stub := &sizesStubClient{sizes: map[string]int64{"orders": 42, "users": 7}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	sizes, err := lc.TableSizes(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sizes["orders"] != 42 || sizes["users"] != 7 {
		t.Fatalf("want orders=42 users=7, got %v", sizes)
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.Label != "sizes" {
		t.Errorf("want label 'sizes', got %q", e.Label)
	}
	if e.Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem, got %v", e.Kind)
	}
	if e.RowCount != 2 {
		t.Errorf("want rowCount=2, got %d", e.RowCount)
	}
}

func TestLoggingClient_TableSizesUnsupported(t *testing.T) {
	lc := NewLoggingClient(&stubClient{}, NewQueryLog())

	if _, err := lc.TableSizes(context.Background()); err == nil || err.Error() != "table sizes not available for this database" {
		t.Errorf("TableSizes error = %v, want table sizes not available for this database", err)
	}
}

// introspectingStubClient implements Introspector and records SQL through the
// ctx recorder, the way a real driver does.
type introspectingStubClient struct {
	stubClient
	schemas []TableSchema
}

func (s *introspectingStubClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
	for _, sql := range []string{
		"SELECT table_name FROM information_schema.tables",
		"SELECT column_name FROM information_schema.columns",
		"SELECT index_name FROM pg_index",
	} {
		finish := recordQuery(ctx, sql, nil)
		finish()
	}
	return s.schemas, nil
}

func TestLoggingClient_IntrospectSchema(t *testing.T) {
	stub := &introspectingStubClient{schemas: []TableSchema{
		{Name: "orders", Kind: KindTable},
		{Name: "active_orders", Kind: KindView},
	}}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	schemas, err := lc.IntrospectSchema(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(schemas) != 2 {
		t.Fatalf("want 2 tables, got %d", len(schemas))
	}

	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	e := history[0]
	if e.Label != "schema" {
		t.Errorf("want label 'schema', got %q", e.Label)
	}
	if e.Kind != QueryKindSystem {
		t.Errorf("want QueryKindSystem, got %v", e.Kind)
	}
	if e.RowCount != 2 {
		t.Errorf("want rowCount=2, got %d", e.RowCount)
	}
	if len(e.Statements) != 3 {
		t.Errorf("want 3 recorded statements, got %+v", e.Statements)
	}
}

func TestLoggingClient_IntrospectSchemaPerTable(t *testing.T) {
	stub := &stubClient{
		tables: []TableEntry{
			{Name: "orders", Kind: KindTable},
			{Name: "order_totals", Kind: KindView},
		},
		cols:    []Column{{Name: "id", Type: "integer"}},
		fks:     []ForeignKey{{Column: "user_id", ReferencedTable: "users", ReferencedColumn: "id"}},
		indexes: []Index{{Name: "orders_pkey", Columns: []string{"id"}, Unique: true}},
	}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	schemas, err := lc.IntrospectSchema(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(schemas) != 2 {
		t.Fatalf("want 2 tables, got %d", len(schemas))
	}
	if schemas[0].Name != "orders" || schemas[1].Name != "order_totals" {
		t.Errorf("want ListTables order, got %s, %s", schemas[0].Name, schemas[1].Name)
	}
	if len(schemas[0].Indexes) != 1 {
		t.Errorf("orders: want 1 index, got %+v", schemas[0].Indexes)
	}
	if len(schemas[1].Indexes) != 0 {
		t.Errorf("view: want no indexes, got %+v", schemas[1].Indexes)
	}

	_, history := ql.Snapshot()
	var labels []string
	for i := len(history) - 1; i >= 0; i-- {
		labels = append(labels, history[i].Label)
		if history[i].Kind != QueryKindSystem {
			t.Errorf("%q: want QueryKindSystem, got %v", history[i].Label, history[i].Kind)
		}
	}
	want := []string{
		"list tables",
		"describe orders", "FK orders", "indexes orders",
		"describe order_totals", "FK order_totals",
	}
	if !slices.Equal(labels, want) {
		t.Errorf("labels: got %v, want %v", labels, want)
	}
}

type serverInfoStub struct {
	*stubClient
	info ServerInfo
}

func (s *serverInfoStub) ServerInfo(_ context.Context) (ServerInfo, error) {
	return s.info, nil
}

func TestLoggingClient_ServerInfo(t *testing.T) {
	stub := &serverInfoStub{
		stubClient: &stubClient{},
		info:       ServerInfo{Version: "16.4", Variant: "PostgreSQL"},
	}
	ql := NewQueryLog()
	lc := NewLoggingClient(stub, ql)

	info, err := lc.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if info.Version != "16.4" {
		t.Errorf("Version = %q, want 16.4", info.Version)
	}
	_, history := ql.Snapshot()
	if len(history) != 1 {
		t.Fatalf("want 1 history entry, got %d", len(history))
	}
	if history[0].Kind != QueryKindSystem || history[0].Label != "server info" {
		t.Errorf("history entry = %+v, want a system server info entry", history[0])
	}

	unsupported := NewLoggingClient(&stubClient{}, NewQueryLog())
	if _, err := unsupported.ServerInfo(context.Background()); err == nil || err.Error() != "server info not available for this database" {
		t.Errorf("ServerInfo unsupported error = %v, want server info not available for this database", err)
	}
}
