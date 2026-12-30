package db

import (
	"context"
	"fmt"
	"sync"
	"time"
)

var (
	_ Client              = (*RateLimitedClient)(nil)
	_ Introspector        = (*RateLimitedClient)(nil)
	_ QueryColumnProvider = (*RateLimitedClient)(nil)
	_ RowStreamer         = (*RateLimitedClient)(nil)
	_ StatsProvider       = (*RateLimitedClient)(nil)
	_ TableSizesProvider  = (*RateLimitedClient)(nil)
	_ ServerInfoProvider  = (*RateLimitedClient)(nil)
	_ TableDetailProvider = (*RateLimitedClient)(nil)
)

// RateLimitedClient wraps a db.Client and spaces catalog query starts by at
// least interval so opening a datasource cannot burst the database with
// back-to-back catalog queries. Row queries are not paced.
type RateLimitedClient struct {
	inner    Client
	interval time.Duration
	mu       sync.Mutex
	last     time.Time
}

// NewRateLimitedClient returns a Client that paces catalog calls from inner
// by at least interval between starts. An interval of zero or less disables
// pacing.
func NewRateLimitedClient(inner Client, interval time.Duration) *RateLimitedClient {
	return &RateLimitedClient{inner: inner, interval: interval}
}

func (c *RateLimitedClient) wait(ctx context.Context) error {
	if c.interval <= 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last.IsZero() {
		c.last = time.Now()
		return nil
	}
	delay := time.Until(c.last.Add(c.interval))
	if delay <= 0 {
		c.last = time.Now()
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	c.last = time.Now()
	return nil
}

func (c *RateLimitedClient) Ping(ctx context.Context) error {
	return c.inner.Ping(ctx)
}

func (c *RateLimitedClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return c.inner.ListTables(ctx)
}

func (c *RateLimitedClient) Describe(ctx context.Context, table string) ([]Column, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return c.inner.Describe(ctx, table)
}

func (c *RateLimitedClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return c.inner.ForeignKeys(ctx, table)
}

func (c *RateLimitedClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return c.inner.Indexes(ctx, table)
}

func (c *RateLimitedClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return c.inner.PrimaryKeyColumns(ctx, table)
}

// IntrospectSchema paces once and delegates when the wrapped client can
// introspect in bulk. Otherwise it falls back to the per-table methods on
// this wrapper, so each catalog call is paced.
func (c *RateLimitedClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
	inner, ok := c.inner.(Introspector)
	if !ok {
		return c.introspectPerTable(ctx)
	}
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return inner.IntrospectSchema(ctx)
}

func (c *RateLimitedClient) introspectPerTable(ctx context.Context) ([]TableSchema, error) {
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

func (c *RateLimitedClient) Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	return c.inner.Query(ctx, sql, args...)
}

func (c *RateLimitedClient) QueryColumnNames(ctx context.Context, sql string, args ...any) ([]string, error) {
	provider, ok := c.inner.(QueryColumnProvider)
	if !ok {
		return nil, ErrColumnNamesUnsupported
	}
	return provider.QueryColumnNames(ctx, sql, args...)
}

// QueryStream forwards to the wrapped client when it can stream. It returns
// ErrStreamUnsupported when it cannot, so callers fall back. It is a row
// query, so it is not paced.
func (c *RateLimitedClient) QueryStream(ctx context.Context, query string, args ...any) (RowStream, error) {
	streamer, ok := c.inner.(RowStreamer)
	if !ok {
		return nil, ErrStreamUnsupported
	}
	return streamer.QueryStream(ctx, query, args...)
}

func (c *RateLimitedClient) Placeholder(n int) string {
	return c.inner.Placeholder(n)
}

func (c *RateLimitedClient) Dialect() Dialect {
	return c.inner.Dialect()
}

func (c *RateLimitedClient) Close() error {
	return c.inner.Close()
}

func (c *RateLimitedClient) TableStats(ctx context.Context, table string) (TableStats, error) {
	sp, ok := c.inner.(StatsProvider)
	if !ok {
		return TableStats{}, fmt.Errorf("statistics not available for this database")
	}
	if err := c.wait(ctx); err != nil {
		return TableStats{}, err
	}
	return sp.TableStats(ctx, table)
}

func (c *RateLimitedClient) TableSizes(ctx context.Context) (map[string]int64, error) {
	sp, ok := c.inner.(TableSizesProvider)
	if !ok {
		return nil, fmt.Errorf("table sizes not available for this database")
	}
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	return sp.TableSizes(ctx)
}

func (c *RateLimitedClient) TableDetail(ctx context.Context, table string) (TableDetailInfo, error) {
	provider, ok := c.inner.(TableDetailProvider)
	if !ok {
		return TableDetailInfo{}, ErrTableDetailUnsupported
	}
	if err := c.wait(ctx); err != nil {
		return TableDetailInfo{}, err
	}
	return provider.TableDetail(ctx, table)
}

func (c *RateLimitedClient) ServerInfo(ctx context.Context) (ServerInfo, error) {
	provider, ok := c.inner.(ServerInfoProvider)
	if !ok {
		return ServerInfo{}, ErrServerInfoUnsupported
	}
	if err := c.wait(ctx); err != nil {
		return ServerInfo{}, err
	}
	return provider.ServerInfo(ctx)
}
