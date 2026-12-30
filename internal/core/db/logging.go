package db

import (
	"context"
	"fmt"
	"strings"
)

var (
	_ Client              = (*LoggingClient)(nil)
	_ Introspector        = (*LoggingClient)(nil)
	_ StatsProvider       = (*LoggingClient)(nil)
	_ TableSizesProvider  = (*LoggingClient)(nil)
	_ QueryColumnProvider = (*LoggingClient)(nil)
	_ RowStreamer         = (*LoggingClient)(nil)
	_ ServerInfoProvider  = (*LoggingClient)(nil)
	_ TableDetailProvider = (*LoggingClient)(nil)
)

// LoggingClient wraps a db.Client and logs all calls to a QueryLog.
type LoggingClient struct {
	inner Client
	log   *QueryLog
}

// NewLoggingClient returns a Client that records every call in the QueryLog.
func NewLoggingClient(inner Client, log *QueryLog) *LoggingClient {
	return &LoggingClient{inner: inner, log: log}
}

func (c *LoggingClient) Ping(ctx context.Context) error {
	return c.inner.Ping(ctx)
}

func (c *LoggingClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	ctx, id := c.log.begin(ctx, "list tables", "", QueryKindSystem)
	entries, err := c.inner.ListTables(ctx)
	c.log.end(id, int64(len(entries)), err)
	return entries, err
}

func (c *LoggingClient) Describe(ctx context.Context, table string) ([]Column, error) {
	ctx, id := c.log.begin(ctx, "describe "+table, "", QueryKindSystem)
	cols, err := c.inner.Describe(ctx, table)
	c.log.end(id, int64(len(cols)), err)
	return cols, err
}

func (c *LoggingClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	ctx, id := c.log.begin(ctx, "FK "+table, "", QueryKindSystem)
	fks, err := c.inner.ForeignKeys(ctx, table)
	c.log.end(id, int64(len(fks)), err)
	return fks, err
}

func (c *LoggingClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	ctx, id := c.log.begin(ctx, "indexes "+table, "", QueryKindSystem)
	idx, err := c.inner.Indexes(ctx, table)
	c.log.end(id, int64(len(idx)), err)
	return idx, err
}

// IntrospectSchema logs the whole introspect as one entry when the wrapped
// client can do it in bulk, and falls back to the per-table methods, which log
// one entry each, when it cannot.
func (c *LoggingClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
	inner, ok := c.inner.(Introspector)
	if !ok {
		return c.introspectPerTable(ctx)
	}
	ctx, id := c.log.begin(ctx, "schema", "", QueryKindSystem)
	schemas, err := inner.IntrospectSchema(ctx)
	c.log.end(id, int64(len(schemas)), err)
	return schemas, err
}

func (c *LoggingClient) introspectPerTable(ctx context.Context) ([]TableSchema, error) {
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

func (c *LoggingClient) Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	ctx, id := c.log.begin(ctx, "query", sql, kindFromSQL(sql))
	rows, err := c.inner.Query(ctx, sql, args...)
	c.log.end(id, int64(len(rows)), err)
	return rows, err
}

// QueryStream forwards to the wrapped client and logs the call. The log
// entry ends when the stream closes, with the rows delivered and the stream
// error. It returns ErrStreamUnsupported when the wrapped client cannot
// stream, so callers fall back instead of seeing a driver error.
func (c *LoggingClient) QueryStream(ctx context.Context, sql string, args ...any) (RowStream, error) {
	streamer, ok := c.inner.(RowStreamer)
	if !ok {
		return nil, ErrStreamUnsupported
	}
	ctx, id := c.log.begin(ctx, "query", sql, kindFromSQL(sql))
	inner, err := streamer.QueryStream(ctx, sql, args...)
	if err != nil {
		c.log.end(id, 0, err)
		return nil, err
	}
	return &loggingRowStream{inner: inner, log: c.log, id: id}, nil
}

type loggingRowStream struct {
	inner RowStream
	log   *QueryLog
	id    int
	rows  int64
	ended bool
}

func (s *loggingRowStream) Columns() []string { return s.inner.Columns() }

func (s *loggingRowStream) Next() bool {
	if !s.inner.Next() {
		return false
	}
	s.rows++
	return true
}

func (s *loggingRowStream) Row() map[string]any { return s.inner.Row() }

func (s *loggingRowStream) Err() error { return s.inner.Err() }

func (s *loggingRowStream) Close() error {
	err := s.inner.Err()
	closeErr := s.inner.Close()
	if !s.ended {
		s.ended = true
		if err == nil {
			err = closeErr
		}
		s.log.end(s.id, s.rows, err)
	}
	return closeErr
}

// QueryColumnNames forwards to the wrapped client and logs the call. It returns
// ErrColumnNamesUnsupported when the wrapped client cannot report names, so
// callers fall back instead of seeing a driver error.
func (c *LoggingClient) QueryColumnNames(ctx context.Context, sql string, args ...any) ([]string, error) {
	provider, ok := c.inner.(QueryColumnProvider)
	if !ok {
		return nil, ErrColumnNamesUnsupported
	}
	ctx, id := c.log.begin(ctx, "columns", sql, QueryKindSystem)
	names, err := provider.QueryColumnNames(ctx, sql, args...)
	c.log.end(id, int64(len(names)), err)
	return names, err
}

func (c *LoggingClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	ctx, id := c.log.begin(ctx, "pk "+table, "", QueryKindSystem)
	cols, err := c.inner.PrimaryKeyColumns(ctx, table)
	c.log.end(id, int64(len(cols)), err)
	return cols, err
}

func (c *LoggingClient) Placeholder(n int) string {
	return c.inner.Placeholder(n)
}

func (c *LoggingClient) Dialect() Dialect {
	return c.inner.Dialect()
}

func (c *LoggingClient) Close() error {
	return c.inner.Close()
}

func (c *LoggingClient) TableStats(ctx context.Context, table string) (TableStats, error) {
	sp, ok := c.inner.(StatsProvider)
	if !ok {
		return TableStats{}, fmt.Errorf("statistics not available for this database")
	}
	ctx, id := c.log.begin(ctx, "info "+table, "", QueryKindSystem)
	stats, err := sp.TableStats(ctx, table)
	c.log.end(id, 0, err)
	return stats, err
}

func (c *LoggingClient) TableSizes(ctx context.Context) (map[string]int64, error) {
	sp, ok := c.inner.(TableSizesProvider)
	if !ok {
		return nil, fmt.Errorf("table sizes not available for this database")
	}
	ctx, id := c.log.begin(ctx, "sizes", "", QueryKindSystem)
	sizes, err := sp.TableSizes(ctx)
	c.log.end(id, int64(len(sizes)), err)
	return sizes, err
}

func kindFromSQL(sql string) QueryKind {
	up := strings.ToUpper(sql)
	if strings.Contains(up, "INFORMATION_SCHEMA") ||
		strings.Contains(up, "PG_CATALOG") ||
		strings.Contains(up, "_DC_SCHEMA") ||
		strings.Contains(up, "_DC_COUNT") {
		return QueryKindSystem
	}
	return QueryKindUser
}

func (c *LoggingClient) TableDetail(ctx context.Context, table string) (TableDetailInfo, error) {
	provider, ok := c.inner.(TableDetailProvider)
	if !ok {
		return TableDetailInfo{}, ErrTableDetailUnsupported
	}
	ctx, id := c.log.begin(ctx, "detail "+table, "", QueryKindSystem)
	info, err := provider.TableDetail(ctx, table)
	c.log.end(id, 0, err)
	return info, err
}

func (c *LoggingClient) ServerInfo(ctx context.Context) (ServerInfo, error) {
	provider, ok := c.inner.(ServerInfoProvider)
	if !ok {
		return ServerInfo{}, ErrServerInfoUnsupported
	}
	ctx, id := c.log.begin(ctx, "server info", "", QueryKindSystem)
	info, err := provider.ServerInfo(ctx)
	c.log.end(id, 0, err)
	return info, err
}
