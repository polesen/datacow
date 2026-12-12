package schema_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/schema"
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

func TestLoadTable_PerTableFallback(t *testing.T) {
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

// The introspector path must not call any per-table method.
func TestLoadTable_IntrospectorPath(t *testing.T) {
	client := &bulkStubClient{schemas: []db.TableSchema{
		{Name: "categories", Kind: db.KindTable, Columns: []db.Column{{Name: "id"}}},
	}}
	detail, err := schema.LoadTable(context.Background(), client, "categories")
	if err != nil {
		t.Fatalf("LoadTable: %v", err)
	}
	if detail.Name != "categories" || len(detail.Columns) != 1 {
		t.Errorf("detail = %+v", detail)
	}
}
