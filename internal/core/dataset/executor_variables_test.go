package dataset_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

// sqlVarClient is a db.Client that records every query and returns stable rows
// (id, name) so the schema probe resolves columns without a database. It does
// not implement QueryColumnProvider, so Columns falls back to Query, exactly
// like the recordingClient in executor_property_test.go.
type sqlVarClient struct {
	mu      sync.Mutex
	ph      string // placeholder style: "$" for $n, "?" for position-independent
	queries []recordedQuery
}

func (c *sqlVarClient) Ping(context.Context) error { return nil }
func (c *sqlVarClient) Close() error               { return nil }
func (c *sqlVarClient) ListTables(context.Context) ([]db.TableEntry, error) {
	return nil, nil
}

func (c *sqlVarClient) Describe(context.Context, string) ([]db.Column, error) {
	return []db.Column{{Name: "id"}, {Name: "name"}}, nil
}

func (c *sqlVarClient) ForeignKeys(context.Context, string) ([]db.ForeignKey, error) {
	return nil, nil
}
func (c *sqlVarClient) Indexes(context.Context, string) ([]db.Index, error) { return nil, nil }
func (c *sqlVarClient) PrimaryKeyColumns(context.Context, string) ([]string, error) {
	return nil, nil
}
func (c *sqlVarClient) Dialect() db.Dialect { return db.DialectPostgres }

func (c *sqlVarClient) Placeholder(n int) string {
	if c.ph == "?" {
		return "?"
	}
	return fmt.Sprintf("$%d", n)
}

func (c *sqlVarClient) Query(_ context.Context, sql string, args ...any) ([]map[string]any, error) {
	c.mu.Lock()
	c.queries = append(c.queries, recordedQuery{sql: sql, args: append([]any(nil), args...)})
	c.mu.Unlock()
	switch {
	case strings.Contains(sql, "COUNT(*)"):
		return []map[string]any{{"_dc_count": int64(1)}}, nil
	default:
		return []map[string]any{{"id": int64(1), "name": "x"}}, nil
	}
}

func (c *sqlVarClient) find(sub string) (recordedQuery, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.queries) - 1; i >= 0; i-- {
		if strings.Contains(c.queries[i].sql, sub) {
			return c.queries[i], true
		}
	}
	return recordedQuery{}, false
}

func sqlDataset() dataset.Dataset {
	return dataset.Dataset{
		Name:   "q",
		SQL:    "SELECT * FROM t WHERE year = :year",
		Params: map[string]any{"year": 2026},
	}
}

func TestSQLDatasetVariableBindsValue(t *testing.T) {
	c := &sqlVarClient{ph: "$"}
	e := dataset.NewExecutor(c)

	_, err := e.Query(context.Background(), sqlDataset(), dataset.QueryOptions{PageSize: 10})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	data, ok := c.find("OFFSET")
	if !ok {
		t.Fatal("no data query recorded")
	}
	if !strings.Contains(data.sql, "year = $1") {
		t.Errorf("data SQL = %q, want variable substituted as $1", data.sql)
	}
	if !strings.Contains(data.sql, "LIMIT $2 OFFSET $3") {
		t.Errorf("data SQL = %q, want LIMIT $2 OFFSET $3", data.sql)
	}
	if len(data.args) != 3 || data.args[0] != 2026 || data.args[1] != 10 || data.args[2] != 0 {
		t.Errorf("data args = %v, want [2026 10 0]", data.args)
	}

	count, ok := c.find("COUNT(*)")
	if !ok {
		t.Fatal("no count query recorded")
	}
	if !strings.Contains(count.sql, "year = $1") {
		t.Errorf("count SQL = %q, want variable substituted as $1", count.sql)
	}
	if len(count.args) != 1 || count.args[0] != 2026 {
		t.Errorf("count args = %v, want [2026]", count.args)
	}
}

func TestSQLDatasetVariableFilterLimitNumbering(t *testing.T) {
	c := &sqlVarClient{ph: "$"}
	e := dataset.NewExecutor(c)

	_, err := e.Query(context.Background(), sqlDataset(), dataset.QueryOptions{
		PageSize: 10,
		Filters:  []dataset.Filter{{Column: "name", Operator: "=", Value: "x"}},
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	data, ok := c.find("OFFSET")
	if !ok {
		t.Fatal("no data query recorded")
	}
	want := "SELECT * FROM (SELECT * FROM t WHERE year = $1\n) AS _dc_dataset WHERE name = $2 LIMIT $3 OFFSET $4"
	if data.sql != want {
		t.Errorf("data SQL = %q\nwant %q", data.sql, want)
	}
	if len(data.args) != 4 || data.args[0] != 2026 || data.args[1] != "x" || data.args[2] != 10 || data.args[3] != 0 {
		t.Errorf("data args = %v, want [2026 x 10 0]", data.args)
	}
}

func TestSQLDatasetVariableQuestionPlaceholder(t *testing.T) {
	c := &sqlVarClient{ph: "?"}
	e := dataset.NewExecutor(c)

	_, err := e.Query(context.Background(), sqlDataset(), dataset.QueryOptions{PageSize: 10})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	data, ok := c.find("OFFSET")
	if !ok {
		t.Fatal("no data query recorded")
	}
	if !strings.Contains(data.sql, "year = ?") {
		t.Errorf("data SQL = %q, want variable substituted as ?", data.sql)
	}
	if len(data.args) != 3 || data.args[0] != 2026 {
		t.Errorf("data args = %v, want [2026 ...]", data.args)
	}
}

func TestSQLDatasetVariableDistinctValues(t *testing.T) {
	c := &sqlVarClient{ph: "$"}
	e := dataset.NewExecutor(c)

	_, err := e.DistinctValues(context.Background(), sqlDataset(), "name", 7)
	if err != nil {
		t.Fatalf("DistinctValues: %v", err)
	}

	distinct, ok := c.find("DISTINCT")
	if !ok {
		t.Fatal("no distinct query recorded")
	}
	if !strings.Contains(distinct.sql, "year = $1") {
		t.Errorf("distinct SQL = %q, want variable substituted as $1", distinct.sql)
	}
	if !strings.Contains(distinct.sql, "LIMIT $2") {
		t.Errorf("distinct SQL = %q, want LIMIT $2 after variable arg", distinct.sql)
	}
	if len(distinct.args) != 2 || distinct.args[0] != 2026 || distinct.args[1] != 7 {
		t.Errorf("distinct args = %v, want [2026 7]", distinct.args)
	}
}

func TestSQLDatasetMissingVariableErrors(t *testing.T) {
	c := &sqlVarClient{ph: "$"}
	e := dataset.NewExecutor(c)

	ds := dataset.Dataset{Name: "q", SQL: "SELECT * FROM t WHERE year = :year"}
	if _, err := e.Query(context.Background(), ds, dataset.QueryOptions{}); err == nil {
		t.Fatal("expected error for missing variable, got nil")
	} else if !strings.Contains(err.Error(), `missing value for variable "year"`) {
		t.Errorf("error = %q, want it to name the variable", err.Error())
	}
}
