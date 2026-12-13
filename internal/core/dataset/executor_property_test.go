package dataset_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/quick"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

type recordedQuery struct {
	sql  string
	args []any
}

// recordingClient is a db.Client that records every query and returns
// deterministic rows for pagination tests. It never touches a database.
type recordingClient struct {
	mu      sync.Mutex
	columns []db.Column
	total   int64
	queries []recordedQuery
}

func (c *recordingClient) Ping(context.Context) error                          { return nil }
func (c *recordingClient) Close() error                                        { return nil }
func (c *recordingClient) ListTables(context.Context) ([]db.TableEntry, error) { return nil, nil }
func (c *recordingClient) Describe(context.Context, string) ([]db.Column, error) {
	return c.columns, nil
}

func (c *recordingClient) ForeignKeys(context.Context, string) ([]db.ForeignKey, error) {
	return nil, nil
}

func (c *recordingClient) Indexes(context.Context, string) ([]db.Index, error) {
	return nil, nil
}

func (c *recordingClient) PrimaryKeyColumns(context.Context, string) ([]string, error) {
	return nil, nil
}

func (c *recordingClient) Placeholder(n int) string { return fmt.Sprintf("$%d", n) }
func (c *recordingClient) Dialect() db.Dialect      { return db.DialectPostgres }

func (c *recordingClient) Query(_ context.Context, sql string, args ...any) ([]map[string]any, error) {
	c.mu.Lock()
	c.queries = append(c.queries, recordedQuery{sql: sql, args: append([]any(nil), args...)})
	total := c.total
	c.mu.Unlock()

	if strings.Contains(sql, "COUNT(*)") {
		return []map[string]any{{"_dc_count": total}}, nil
	}

	limit, offset := window(args)
	rows := make([]map[string]any, 0, limit)
	for i := 0; i < limit && int64(offset+i) < total; i++ {
		n := int64(offset + i)
		rows = append(rows, map[string]any{
			"id":   n,
			"name": fmt.Sprintf("name-%d", n),
		})
	}
	return rows, nil
}

// window returns the LIMIT and OFFSET arguments. The executor appends them
// after any filter parameters, so they are always the last two arguments.
func window(args []any) (limit, offset int) {
	if len(args) < 2 {
		return 0, 0
	}
	limit, _ = args[len(args)-2].(int)
	offset, _ = args[len(args)-1].(int)
	return limit, offset
}

func (c *recordingClient) dataQuery() (recordedQuery, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.queries) - 1; i >= 0; i-- {
		if strings.Contains(c.queries[i].sql, " LIMIT ") {
			return c.queries[i], true
		}
	}
	return recordedQuery{}, false
}

func (c *recordingClient) lastQueryContaining(sub string) (recordedQuery, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.queries) - 1; i >= 0; i-- {
		if strings.Contains(c.queries[i].sql, sub) {
			return c.queries[i], true
		}
	}
	return recordedQuery{}, false
}

func newExecutor(c *recordingClient) *dataset.Executor {
	return dataset.NewExecutor(c)
}

func columns() []db.Column {
	return []db.Column{{Name: "id"}, {Name: "name"}}
}

func TestFilterValuesAreNeverInterpolated(t *testing.T) {
	property := func(raw string) bool {
		value := "dc_" + raw
		c := &recordingClient{columns: columns()}
		e := newExecutor(c)

		_, err := e.Query(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{
			Filters: []dataset.Filter{{Column: "name", Operator: "=", Value: value}},
		})
		if err != nil {
			return false
		}

		q, ok := c.dataQuery()
		if !ok {
			return false
		}
		if strings.Contains(q.sql, value) {
			return false
		}
		if len(q.args) != 3 || q.args[0] != value {
			return false
		}
		if !strings.Contains(q.sql, "WHERE name = $1") {
			return false
		}
		return strings.Contains(q.sql, "LIMIT $2 OFFSET $3")
	}

	if err := quick.Check(property, &quick.Config{MaxCount: 300}); err != nil {
		t.Error(err)
	}
}

func TestIdentifierValidationRejectsInjection(t *testing.T) {
	bad := []string{
		"name; DROP TABLE t",
		"name OR 1=1",
		`"name"`,
		"name--",
		"1name",
		"",
		"na me",
		"name$",
		"name\n",
		"name)",
	}

	for _, col := range bad {
		c := &recordingClient{columns: columns()}
		e := newExecutor(c)
		ds := dataset.Dataset{Name: "t", Table: "t"}

		if _, err := e.Query(context.Background(), ds, dataset.QueryOptions{
			Filters: []dataset.Filter{{Column: col, Operator: "=", Value: "x"}},
		}); err == nil {
			t.Errorf("filter column %q: expected validation error", col)
		}
		if _, err := e.Query(context.Background(), ds, dataset.QueryOptions{
			Sort: []dataset.Sort{{Column: col}},
		}); err == nil {
			t.Errorf("sort column %q: expected validation error", col)
		}
		if _, err := e.Query(context.Background(), ds, dataset.QueryOptions{
			Columns: []string{col},
		}); err == nil {
			t.Errorf("projected column %q: expected validation error", col)
		}
	}
}

func TestCountAndDistinctValuesBindArguments(t *testing.T) {
	const value = "x' OR '1'='1"
	c := &recordingClient{columns: columns(), total: 3}
	e := newExecutor(c)
	ds := dataset.Dataset{Name: "t", Table: "t"}

	if _, err := e.Count(context.Background(), ds, []dataset.Filter{
		{Column: "name", Operator: "=", Value: value},
	}); err != nil {
		t.Fatalf("Count: %v", err)
	}
	count, ok := c.lastQueryContaining("COUNT(*)")
	if !ok {
		t.Fatal("Count sent no count query")
	}
	if strings.Contains(count.sql, value) {
		t.Errorf("Count interpolated the value: %q", count.sql)
	}
	if !strings.Contains(count.sql, "WHERE name = $1") {
		t.Errorf("Count SQL = %q, want a bound WHERE name = $1", count.sql)
	}
	if len(count.args) != 1 || count.args[0] != value {
		t.Errorf("Count args = %v, want [%q]", count.args, value)
	}

	if _, err := e.DistinctValues(context.Background(), ds, "name", 7); err != nil {
		t.Fatalf("DistinctValues: %v", err)
	}
	distinct, ok := c.lastQueryContaining("DISTINCT")
	if !ok {
		t.Fatal("DistinctValues sent no distinct query")
	}
	want := "SELECT DISTINCT name AS _dc_value FROM t WHERE name IS NOT NULL ORDER BY name LIMIT $1"
	if distinct.sql != want {
		t.Errorf("DistinctValues SQL = %q, want %q", distinct.sql, want)
	}
	if len(distinct.args) != 1 || distinct.args[0] != 7 {
		t.Errorf("DistinctValues args = %v, want [7]", distinct.args)
	}
}

// TestCountAndDistinctValuesRejectBeforeQuery proves the column guard runs
// before any SQL reaches the client, not that the database happens to reject it.
func TestCountAndDistinctValuesRejectBeforeQuery(t *testing.T) {
	const attack = "name) FROM t; DROP TABLE t; --"
	cases := []struct {
		name string
		run  func(*dataset.Executor) error
	}{
		{"count", func(e *dataset.Executor) error {
			_, err := e.Count(context.Background(), dataset.Dataset{Name: "t", Table: "t"},
				[]dataset.Filter{{Column: attack, Operator: "=", Value: "x"}})
			return err
		}},
		{"distinct", func(e *dataset.Executor) error {
			_, err := e.DistinctValues(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, attack, 7)
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &recordingClient{columns: columns()}
			if err := tc.run(newExecutor(c)); err == nil {
				t.Fatal("expected a validation error for an injection-shaped column")
			}
			c.mu.Lock()
			sent := len(c.queries)
			c.mu.Unlock()
			if sent != 0 {
				t.Errorf("sent %d queries before rejecting the column", sent)
			}
		})
	}
}

func TestPaginationArithmetic(t *testing.T) {
	property := func(page, pageSize int, total int64) bool {
		p := 1 + ((page%1000)+1000)%1000
		ps := 1 + ((pageSize%1000)+1000)%1000
		tot := ((total % 1_000_000) + 1_000_000) % 1_000_000

		c := &recordingClient{columns: columns(), total: tot}
		e := newExecutor(c)
		res, err := e.Query(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{
			Page:     p,
			PageSize: ps,
		})
		if err != nil {
			return false
		}

		wantPages := int((tot + int64(ps) - 1) / int64(ps))
		if wantPages < 1 {
			wantPages = 1
		}
		if res.TotalRows == nil || *res.TotalRows != tot {
			return false
		}
		if res.TotalPages == nil || *res.TotalPages != wantPages {
			return false
		}
		if res.HasMore != (p < wantPages) {
			return false
		}

		q, ok := c.dataQuery()
		if !ok {
			return false
		}
		limit, offset := window(q.args)
		if limit != ps || offset != (p-1)*ps || offset < 0 {
			return false
		}

		wantRows := 0
		if int64(offset) < tot {
			wantRows = ps
			if int64(offset+wantRows) > tot {
				wantRows = int(tot - int64(offset))
			}
		}
		return len(res.Rows) == wantRows
	}

	if err := quick.Check(property, &quick.Config{MaxCount: 300}); err != nil {
		t.Error(err)
	}
}

func TestPaginationDefaults(t *testing.T) {
	c := &recordingClient{columns: columns()}
	e := newExecutor(c)
	res, err := e.Query(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if res.Page != 1 || res.PageSize != 50 {
		t.Fatalf("expected page 1 size 50, got page %d size %d", res.Page, res.PageSize)
	}
	q, ok := c.dataQuery()
	if !ok {
		t.Fatal("no data query recorded")
	}
	limit, offset := window(q.args)
	if limit != 50 || offset != 0 {
		t.Fatalf("expected LIMIT 50 OFFSET 0, got LIMIT %d OFFSET %d", limit, offset)
	}
}

func TestSkipCountPagination(t *testing.T) {
	property := func(page, pageSize int, total int64) bool {
		p := 1 + ((page%1000)+1000)%1000
		ps := 1 + ((pageSize%1000)+1000)%1000
		tot := ((total % 1_000_000) + 1_000_000) % 1_000_000

		c := &recordingClient{columns: columns(), total: tot}
		e := newExecutor(c)
		res, err := e.Query(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{
			Page:      p,
			PageSize:  ps,
			SkipCount: true,
		})
		if err != nil {
			return false
		}
		if res.TotalRows != nil || res.TotalPages != nil {
			return false
		}

		q, ok := c.dataQuery()
		if !ok {
			return false
		}
		limit, offset := window(q.args)
		if limit != ps+1 || offset != (p-1)*ps {
			return false
		}

		wantHasMore := int64(offset)+int64(ps) < tot
		if res.HasMore != wantHasMore {
			return false
		}
		wantRows := 0
		if int64(offset) < tot {
			wantRows = ps
			if int64(offset+wantRows) > tot {
				wantRows = int(tot - int64(offset))
			}
		}
		return len(res.Rows) == wantRows
	}

	if err := quick.Check(property, &quick.Config{MaxCount: 300}); err != nil {
		t.Error(err)
	}
}

func TestOnlyCountReturnsNoRows(t *testing.T) {
	c := &recordingClient{columns: columns(), total: 7}
	e := newExecutor(c)
	res, err := e.Query(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{
		OnlyCount: true,
		PageSize:  3,
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if res.Rows != nil {
		t.Errorf("expected no rows, got %d", len(res.Rows))
	}
	if res.TotalRows == nil || *res.TotalRows != 7 {
		t.Errorf("expected TotalRows 7, got %v", res.TotalRows)
	}
	if res.TotalPages == nil || *res.TotalPages != 3 {
		t.Errorf("expected TotalPages 3, got %v", res.TotalPages)
	}
}
