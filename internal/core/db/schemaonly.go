package db

import (
	"context"
	"errors"
	"fmt"
)

// ErrSchemaOnly reports that row data is unavailable because the client is
// running in schema-only mode. Callers can match it with errors.Is.
var ErrSchemaOnly = errors.New("schema-only mode: row data is not available")

var (
	_ Client              = (*SchemaOnlyClient)(nil)
	_ Introspector        = (*SchemaOnlyClient)(nil)
	_ QueryColumnProvider = (*SchemaOnlyClient)(nil)
	_ StatsProvider       = (*SchemaOnlyClient)(nil)
	_ TableSizesProvider  = (*SchemaOnlyClient)(nil)
	_ RowStreamer         = (*SchemaOnlyClient)(nil)
	_ ServerInfoProvider  = (*SchemaOnlyClient)(nil)
	_ TableDetailProvider = (*SchemaOnlyClient)(nil)
)

// SchemaOnlyClient wraps a Client and refuses every row-returning call with
// ErrSchemaOnly. Catalog calls, IntrospectSchema, TableStats, TableSizes
// and ServerInfo delegate to the wrapped client, so schema, statistics and sizes stay available.
type SchemaOnlyClient struct {
	inner Client
}

// NewSchemaOnlyClient returns a Client that exposes only the schema of inner.
func NewSchemaOnlyClient(inner Client) *SchemaOnlyClient {
	return &SchemaOnlyClient{inner: inner}
}

func (c *SchemaOnlyClient) Ping(ctx context.Context) error {
	return c.inner.Ping(ctx)
}

func (c *SchemaOnlyClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	return c.inner.ListTables(ctx)
}

func (c *SchemaOnlyClient) Describe(ctx context.Context, table string) ([]Column, error) {
	return c.inner.Describe(ctx, table)
}

func (c *SchemaOnlyClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	return c.inner.ForeignKeys(ctx, table)
}

func (c *SchemaOnlyClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	return c.inner.Indexes(ctx, table)
}

func (c *SchemaOnlyClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	return c.inner.PrimaryKeyColumns(ctx, table)
}

func (c *SchemaOnlyClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
	inner, ok := c.inner.(Introspector)
	if !ok {
		return c.introspectPerTable(ctx)
	}
	return inner.IntrospectSchema(ctx)
}

func (c *SchemaOnlyClient) introspectPerTable(ctx context.Context) ([]TableSchema, error) {
	entries, err := c.ListTables(ctx)
	if err != nil {
		return nil, err
	}
	schemas := make([]TableSchema, 0, len(entries))
	for _, e := range entries {
		cols, err := c.Describe(ctx, e.Name)
		if err != nil {
			return nil, err
		}
		fks, err := c.ForeignKeys(ctx, e.Name)
		if err != nil {
			return nil, err
		}
		s := TableSchema{Name: e.Name, Kind: e.Kind, Columns: cols, ForeignKeys: fks}
		if e.Kind != KindView {
			idxs, err := c.Indexes(ctx, e.Name)
			if err != nil {
				return nil, err
			}
			s.Indexes = idxs
		}
		schemas = append(schemas, s)
	}
	return schemas, nil
}

func (c *SchemaOnlyClient) Query(_ context.Context, _ string, _ ...any) ([]map[string]any, error) {
	return nil, ErrSchemaOnly
}

func (c *SchemaOnlyClient) QueryColumnNames(_ context.Context, _ string, _ ...any) ([]string, error) {
	return nil, ErrSchemaOnly
}

func (c *SchemaOnlyClient) QueryStream(_ context.Context, _ string, _ ...any) (RowStream, error) {
	return nil, ErrSchemaOnly
}

func (c *SchemaOnlyClient) Placeholder(n int) string {
	return c.inner.Placeholder(n)
}

func (c *SchemaOnlyClient) Dialect() Dialect {
	return c.inner.Dialect()
}

func (c *SchemaOnlyClient) Close() error {
	return c.inner.Close()
}

func (c *SchemaOnlyClient) TableStats(ctx context.Context, table string) (TableStats, error) {
	sp, ok := c.inner.(StatsProvider)
	if !ok {
		return TableStats{}, fmt.Errorf("statistics not available for this database")
	}
	return sp.TableStats(ctx, table)
}

func (c *SchemaOnlyClient) TableSizes(ctx context.Context) (map[string]int64, error) {
	sp, ok := c.inner.(TableSizesProvider)
	if !ok {
		return nil, fmt.Errorf("table sizes not available for this database")
	}
	return sp.TableSizes(ctx)
}

func (c *SchemaOnlyClient) TableDetail(ctx context.Context, table string) (TableDetailInfo, error) {
	provider, ok := c.inner.(TableDetailProvider)
	if !ok {
		return TableDetailInfo{}, ErrTableDetailUnsupported
	}
	return provider.TableDetail(ctx, table)
}

func (c *SchemaOnlyClient) ServerInfo(ctx context.Context) (ServerInfo, error) {
	provider, ok := c.inner.(ServerInfoProvider)
	if !ok {
		return ServerInfo{}, ErrServerInfoUnsupported
	}
	return provider.ServerInfo(ctx)
}
