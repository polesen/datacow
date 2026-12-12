package dataset_test

import (
	"context"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
)

// TestQuery_SQLDatasetTrailingSemicolon covers the common copy-paste shape: the
// statement ends with a terminator. The executor embeds dataset SQL as a
// subquery, so the terminator and its surrounding whitespace must come off
// before the wrapper is built, for both the column probe and the data query.
func TestQuery_SQLDatasetTrailingSemicolon(t *testing.T) {
	ex := dataset.NewExecutor(sqliteClient(t))

	cases := []struct {
		name string
		sql  string
	}{
		{"terminator", "SELECT name, id FROM ds_products ORDER BY id;"},
		{"trailing spaces", "SELECT name, id FROM ds_products ORDER BY id;   "},
		{"trailing newline", "SELECT name, id FROM ds_products ORDER BY id;\n"},
		{"whitespace both sides", "SELECT name, id FROM ds_products ORDER BY id ;\n\t"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ds := dataset.Dataset{Name: "terminated", SQL: tc.sql}

			cols, err := ex.Columns(context.Background(), ds)
			if err != nil {
				t.Fatalf("Columns: %v", err)
			}
			if len(cols) != 2 || cols[0].Name != "name" || cols[1].Name != "id" {
				t.Fatalf("columns = %+v, want [name id]", cols)
			}

			result, err := ex.Query(context.Background(), ds, dataset.QueryOptions{PageSize: 100})
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			if len(result.Rows) != 5 {
				t.Errorf("rows = %d, want 5", len(result.Rows))
			}
		})
	}
}

// TestQuery_SQLDatasetMultipleStatementsRejected keeps the fix narrow: only one
// trailing terminator is accepted, so a second statement still fails.
func TestQuery_SQLDatasetMultipleStatementsRejected(t *testing.T) {
	ex := dataset.NewExecutor(sqliteClient(t))
	ds := dataset.Dataset{
		Name: "multi",
		SQL:  "SELECT id FROM ds_products; SELECT id FROM ds_products;",
	}

	if _, err := ex.Query(context.Background(), ds, dataset.QueryOptions{}); err == nil {
		t.Fatal("Query accepted multiple statements, want an error")
	}
}
