package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type rateLimitFake struct {
	tables  []TableEntry
	cols    []Column
	fks     []ForeignKey
	indexes []Index
	rows    []map[string]any
	stats   TableStats

	listCalls       int
	describeCalls   int
	fkCalls         int
	indexCalls      int
	pkCalls         int
	queryCalls      int
	pingCalls       int
	statsCalls      int
	sizesCalls      int
	introspectCalls int
}

func (f *rateLimitFake) Ping(_ context.Context) error { f.pingCalls++; return nil }
func (f *rateLimitFake) ListTables(_ context.Context) ([]TableEntry, error) {
	f.listCalls++
	return f.tables, nil
}

func (f *rateLimitFake) Describe(_ context.Context, _ string) ([]Column, error) {
	f.describeCalls++
	return f.cols, nil
}

func (f *rateLimitFake) ForeignKeys(_ context.Context, _ string) ([]ForeignKey, error) {
	f.fkCalls++
	return f.fks, nil
}

func (f *rateLimitFake) Indexes(_ context.Context, _ string) ([]Index, error) {
	f.indexCalls++
	return f.indexes, nil
}

func (f *rateLimitFake) PrimaryKeyColumns(_ context.Context, _ string) ([]string, error) {
	f.pkCalls++
	return nil, nil
}

func (f *rateLimitFake) Query(_ context.Context, _ string, _ ...any) ([]map[string]any, error) {
	f.queryCalls++
	return f.rows, nil
}
func (f *rateLimitFake) Placeholder(n int) string { return fmt.Sprintf("$%d", n) }
func (f *rateLimitFake) Dialect() Dialect         { return DialectPostgres }
func (f *rateLimitFake) Close() error             { return nil }

type rateLimitIntrospectingFake struct {
	*rateLimitFake
	schemas []TableSchema
}

func (f *rateLimitIntrospectingFake) IntrospectSchema(_ context.Context) ([]TableSchema, error) {
	f.introspectCalls++
	return f.schemas, nil
}

type rateLimitStatsFake struct {
	*rateLimitFake
}

func (f *rateLimitStatsFake) TableStats(_ context.Context, _ string) (TableStats, error) {
	f.statsCalls++
	return f.stats, nil
}

type rateLimitSizesFake struct {
	*rateLimitFake
	sizes map[string]int64
}

func (f *rateLimitSizesFake) TableSizes(_ context.Context) (map[string]int64, error) {
	f.sizesCalls++
	return f.sizes, nil
}

type rateLimitStreamStub struct{}

func (rateLimitStreamStub) Columns() []string   { return []string{"id"} }
func (rateLimitStreamStub) Next() bool          { return false }
func (rateLimitStreamStub) Row() map[string]any { return nil }
func (rateLimitStreamStub) Err() error          { return nil }
func (rateLimitStreamStub) Close() error        { return nil }

type rateLimitStreamingFake struct {
	*rateLimitFake
	stream RowStream
	calls  int
}

func (f *rateLimitStreamingFake) QueryStream(_ context.Context, _ string, _ ...any) (RowStream, error) {
	f.calls++
	return f.stream, nil
}

func TestRateLimitedClient_FirstCallNoWaitSecondWaits(t *testing.T) {
	fake := &rateLimitFake{tables: []TableEntry{{Name: "orders", Kind: KindTable}}}
	client := NewRateLimitedClient(fake, 60*time.Millisecond)
	ctx := context.Background()

	start := time.Now()
	if _, err := client.ListTables(ctx); err != nil {
		t.Fatalf("first ListTables: %v", err)
	}
	if first := time.Since(start); first >= 30*time.Millisecond {
		t.Errorf("first call took %v, want well under the 60ms interval", first)
	}

	start = time.Now()
	if _, err := client.ListTables(ctx); err != nil {
		t.Fatalf("second ListTables: %v", err)
	}
	if second := time.Since(start); second < 50*time.Millisecond {
		t.Errorf("second call took %v, want at least ~50ms after the first", second)
	}
	if fake.listCalls != 2 {
		t.Errorf("inner ListTables calls = %d, want 2", fake.listCalls)
	}
}

func TestRateLimitedClient_QueryAndPingNotPaced(t *testing.T) {
	fake := &rateLimitFake{rows: []map[string]any{{"id": 1}}}
	client := NewRateLimitedClient(fake, time.Second)
	ctx := context.Background()

	start := time.Now()
	for i := 0; i < 2; i++ {
		if _, err := client.Query(ctx, "SELECT * FROM orders"); err != nil {
			t.Fatalf("Query: %v", err)
		}
		if err := client.Ping(ctx); err != nil {
			t.Fatalf("Ping: %v", err)
		}
	}
	if elapsed := time.Since(start); elapsed >= 200*time.Millisecond {
		t.Errorf("Query/Ping took %v with a 1s interval, want far less", elapsed)
	}
	if fake.queryCalls != 2 || fake.pingCalls != 2 {
		t.Errorf("inner calls: query=%d ping=%d, want 2 and 2", fake.queryCalls, fake.pingCalls)
	}
}

func TestRateLimitedClient_CancelledWhileWaiting(t *testing.T) {
	fake := &rateLimitFake{tables: []TableEntry{{Name: "orders", Kind: KindTable}}}
	client := NewRateLimitedClient(fake, 500*time.Millisecond)
	ctx := context.Background()

	if _, err := client.ListTables(ctx); err != nil {
		t.Fatalf("first ListTables: %v", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := client.ListTables(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("second ListTables error = %v, want context.Canceled", err)
	}
	if fake.listCalls != 1 {
		t.Errorf("inner ListTables calls = %d, want 1 (cancelled call must not delegate)", fake.listCalls)
	}
}

func TestRateLimitedClient_ZeroIntervalDisablesPacing(t *testing.T) {
	fake := &rateLimitFake{tables: []TableEntry{{Name: "orders", Kind: KindTable}}}
	client := NewRateLimitedClient(fake, 0)
	ctx := context.Background()

	start := time.Now()
	for i := 0; i < 2; i++ {
		if _, err := client.ListTables(ctx); err != nil {
			t.Fatalf("ListTables: %v", err)
		}
	}
	if elapsed := time.Since(start); elapsed >= 200*time.Millisecond {
		t.Errorf("two calls took %v with pacing disabled, want fast", elapsed)
	}
	if fake.listCalls != 2 {
		t.Errorf("inner ListTables calls = %d, want 2", fake.listCalls)
	}
}

func TestRateLimitedClient_IntrospectSchemaDelegatesOnce(t *testing.T) {
	fake := &rateLimitIntrospectingFake{
		rateLimitFake: &rateLimitFake{},
		schemas: []TableSchema{
			{Name: "orders", Kind: KindTable},
			{Name: "active_orders", Kind: KindView},
		},
	}
	client := NewRateLimitedClient(fake, 60*time.Millisecond)
	ctx := context.Background()

	start := time.Now()
	schemas, err := client.IntrospectSchema(ctx)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	if first := time.Since(start); first >= 30*time.Millisecond {
		t.Errorf("first IntrospectSchema took %v, want well under the 60ms interval", first)
	}
	if len(schemas) != 2 {
		t.Fatalf("want 2 schemas, got %d", len(schemas))
	}
	if fake.introspectCalls != 1 || fake.listCalls != 0 {
		t.Errorf("inner calls: introspect=%d list=%d, want 1 and 0", fake.introspectCalls, fake.listCalls)
	}

	start = time.Now()
	if _, err := client.IntrospectSchema(ctx); err != nil {
		t.Fatalf("second IntrospectSchema: %v", err)
	}
	if second := time.Since(start); second < 50*time.Millisecond {
		t.Errorf("second IntrospectSchema took %v, want at least ~50ms after the first", second)
	}
	if fake.introspectCalls != 2 {
		t.Errorf("inner IntrospectSchema calls = %d, want 2", fake.introspectCalls)
	}
}

func TestRateLimitedClient_IntrospectSchemaPerTableFallbackPaces(t *testing.T) {
	fake := &rateLimitFake{
		tables: []TableEntry{
			{Name: "orders", Kind: KindTable},
			{Name: "order_totals", Kind: KindView},
		},
		cols:    []Column{{Name: "id", Type: "integer"}},
		fks:     []ForeignKey{{Column: "user_id", ReferencedTable: "users", ReferencedColumn: "id"}},
		indexes: []Index{{Name: "orders_pkey", Columns: []string{"id"}, Unique: true}},
	}
	if _, ok := any(fake).(Introspector); ok {
		t.Fatal("rateLimitFake must not implement Introspector; the fallback path depends on it")
	}
	client := NewRateLimitedClient(fake, 60*time.Millisecond)

	start := time.Now()
	schemas, err := client.IntrospectSchema(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	if len(schemas) != 2 {
		t.Fatalf("want 2 schemas, got %d", len(schemas))
	}
	if schemas[0].Name != "orders" || schemas[1].Name != "order_totals" {
		t.Errorf("want ListTables order, got %s, %s", schemas[0].Name, schemas[1].Name)
	}
	if len(schemas[0].Columns) != 1 || len(schemas[0].ForeignKeys) != 1 {
		t.Errorf("orders: want 1 column and 1 FK, got %+v", schemas[0])
	}
	if len(schemas[0].Indexes) != 1 {
		t.Errorf("orders: want 1 index, got %+v", schemas[0].Indexes)
	}
	if len(schemas[1].Indexes) != 0 {
		t.Errorf("view: want no indexes, got %+v", schemas[1].Indexes)
	}
	if elapsed < 250*time.Millisecond {
		t.Errorf("IntrospectSchema took %v, want at least ~250ms for 5 paced gaps at 60ms", elapsed)
	}
	if fake.listCalls != 1 || fake.describeCalls != 2 || fake.fkCalls != 2 || fake.indexCalls != 1 {
		t.Errorf("inner calls: list=%d describe=%d fk=%d indexes=%d, want 1, 2, 2, 1",
			fake.listCalls, fake.describeCalls, fake.fkCalls, fake.indexCalls)
	}
}

func TestRateLimitedClient_TableStatsForwards(t *testing.T) {
	rowEstimate := int64(42)
	fake := &rateLimitStatsFake{rateLimitFake: &rateLimitFake{
		stats: TableStats{RowEstimate: &rowEstimate},
	}}
	client := NewRateLimitedClient(fake, 60*time.Millisecond)
	ctx := context.Background()

	stats, err := client.TableStats(ctx, "orders")
	if err != nil {
		t.Fatalf("TableStats: %v", err)
	}
	if stats.RowEstimate == nil || *stats.RowEstimate != 42 {
		t.Errorf("TableStats RowEstimate = %v, want 42", stats.RowEstimate)
	}
	if fake.statsCalls != 1 {
		t.Errorf("inner TableStats calls = %d, want 1", fake.statsCalls)
	}

	start := time.Now()
	if _, err := client.TableStats(ctx, "orders"); err != nil {
		t.Fatalf("second TableStats: %v", err)
	}
	if second := time.Since(start); second < 50*time.Millisecond {
		t.Errorf("second TableStats took %v, want at least ~50ms after the first", second)
	}
}

func TestRateLimitedClient_TableStatsUnsupported(t *testing.T) {
	fake := &rateLimitFake{}
	if _, ok := any(fake).(StatsProvider); ok {
		t.Fatal("rateLimitFake must not implement StatsProvider; this test depends on it")
	}
	client := NewRateLimitedClient(fake, time.Millisecond)

	_, err := client.TableStats(context.Background(), "orders")
	if err == nil || err.Error() != "statistics not available for this database" {
		t.Errorf("TableStats error = %v, want statistics not available for this database", err)
	}
}

func TestRateLimitedClient_TableSizesForwards(t *testing.T) {
	fake := &rateLimitSizesFake{
		rateLimitFake: &rateLimitFake{},
		sizes:         map[string]int64{"orders": 42, "users": 7},
	}
	client := NewRateLimitedClient(fake, 60*time.Millisecond)
	ctx := context.Background()

	sizes, err := client.TableSizes(ctx)
	if err != nil {
		t.Fatalf("TableSizes: %v", err)
	}
	if sizes["orders"] != 42 || sizes["users"] != 7 {
		t.Errorf("TableSizes = %v, want orders=42 users=7", sizes)
	}
	if fake.sizesCalls != 1 {
		t.Errorf("inner TableSizes calls = %d, want 1", fake.sizesCalls)
	}

	start := time.Now()
	if _, err := client.TableSizes(ctx); err != nil {
		t.Fatalf("second TableSizes: %v", err)
	}
	if second := time.Since(start); second < 50*time.Millisecond {
		t.Errorf("second TableSizes took %v, want at least ~50ms after the first", second)
	}
}

func TestRateLimitedClient_TableSizesUnsupported(t *testing.T) {
	fake := &rateLimitFake{}
	if _, ok := any(fake).(TableSizesProvider); ok {
		t.Fatal("rateLimitFake must not implement TableSizesProvider; this test depends on it")
	}
	client := NewRateLimitedClient(fake, time.Millisecond)

	_, err := client.TableSizes(context.Background())
	if err == nil || err.Error() != "table sizes not available for this database" {
		t.Errorf("TableSizes error = %v, want table sizes not available for this database", err)
	}
}

func TestRateLimitedClient_PassThrough(t *testing.T) {
	client := NewRateLimitedClient(&rateLimitFake{}, time.Second)

	if client.Placeholder(2) != "$2" {
		t.Errorf("Placeholder(2) = %q, want $2", client.Placeholder(2))
	}
	if client.Dialect() != DialectPostgres {
		t.Errorf("Dialect = %q, want postgres", client.Dialect())
	}
	if err := client.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if _, err := client.QueryColumnNames(context.Background(), "SELECT * FROM orders"); !errors.Is(err, ErrColumnNamesUnsupported) {
		t.Errorf("QueryColumnNames error = %v, want ErrColumnNamesUnsupported", err)
	}
}

func TestRateLimitedClient_QueryStreamForwards(t *testing.T) {
	stream := rateLimitStreamStub{}
	fake := &rateLimitStreamingFake{rateLimitFake: &rateLimitFake{}, stream: stream}
	client := NewRateLimitedClient(fake, time.Second)
	ctx := context.Background()

	start := time.Now()
	for i := 0; i < 2; i++ {
		got, err := client.QueryStream(ctx, "SELECT * FROM orders")
		if err != nil {
			t.Fatalf("QueryStream: %v", err)
		}
		if got != stream {
			t.Errorf("QueryStream returned %v, want the inner stream", got)
		}
	}
	if elapsed := time.Since(start); elapsed >= 200*time.Millisecond {
		t.Errorf("QueryStream took %v with a 1s interval, want not paced", elapsed)
	}
	if fake.calls != 2 {
		t.Errorf("inner QueryStream calls = %d, want 2", fake.calls)
	}
}

func TestRateLimitedClient_QueryStreamUnsupported(t *testing.T) {
	client := NewRateLimitedClient(&rateLimitFake{}, time.Millisecond)

	if _, err := client.QueryStream(context.Background(), "SELECT * FROM orders"); !errors.Is(err, ErrStreamUnsupported) {
		t.Errorf("QueryStream error = %v, want ErrStreamUnsupported", err)
	}
}

type rateLimitServerInfoFake struct {
	*rateLimitFake
	info  ServerInfo
	calls int
}

func (f *rateLimitServerInfoFake) ServerInfo(_ context.Context) (ServerInfo, error) {
	f.calls++
	return f.info, nil
}

func TestRateLimitedClient_ServerInfoForwards(t *testing.T) {
	fake := &rateLimitServerInfoFake{
		rateLimitFake: &rateLimitFake{},
		info:          ServerInfo{Version: "16.4", Variant: "PostgreSQL"},
	}
	client := NewRateLimitedClient(fake, 60*time.Millisecond)
	ctx := context.Background()

	info, err := client.ServerInfo(ctx)
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if info.Version != "16.4" || info.Variant != "PostgreSQL" {
		t.Errorf("ServerInfo = %+v, want PostgreSQL 16.4", info)
	}
	if fake.calls != 1 {
		t.Errorf("inner ServerInfo calls = %d, want 1", fake.calls)
	}

	start := time.Now()
	if _, err := client.ServerInfo(ctx); err != nil {
		t.Fatalf("second ServerInfo: %v", err)
	}
	if second := time.Since(start); second < 50*time.Millisecond {
		t.Errorf("second ServerInfo took %v, want at least ~50ms after the first", second)
	}
}

func TestRateLimitedClient_ServerInfoUnsupported(t *testing.T) {
	fake := &rateLimitFake{}
	if _, ok := any(fake).(ServerInfoProvider); ok {
		t.Fatal("rateLimitFake must not implement ServerInfoProvider; this test depends on it")
	}
	client := NewRateLimitedClient(fake, time.Millisecond)

	_, err := client.ServerInfo(context.Background())
	if err == nil || err.Error() != "server info not available for this database" {
		t.Errorf("ServerInfo error = %v, want server info not available for this database", err)
	}
}
