package dataset_test

import (
	"context"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
)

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
		{"line comment after terminator", "SELECT name, id FROM ds_products ORDER BY id; -- done"},
		{"block comment after terminator", "SELECT name, id FROM ds_products ORDER BY id; /* done */"},
		{"terminator after block comment", "SELECT name, id FROM ds_products ORDER BY id /* done */;"},
		{"terminator after line comment", "SELECT name, id FROM ds_products ORDER BY id -- done\n;"},
		{"semicolon in string", "SELECT ';' AS name, id FROM ds_products ORDER BY id;"},
		{"trailing line comment no terminator", "SELECT name, id FROM ds_products ORDER BY id -- done"},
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

func TestQuery_SQLDatasetMultipleStatementsRejected(t *testing.T) {
	ex := dataset.NewExecutor(sqliteClient(t))
	for _, sql := range []string{
		"SELECT id FROM ds_products; SELECT id FROM ds_products;",
		"SELECT id FROM ds_products; SELECT id FROM ds_products",
		"SELECT id FROM ds_products;;",
		"SELECT id FROM ds_products; -- done\nSELECT id FROM ds_products;",
	} {
		ds := dataset.Dataset{Name: "multi", SQL: sql}
		if _, err := ex.Query(context.Background(), ds, dataset.QueryOptions{}); err == nil {
			t.Errorf("Query accepted %q, want an error", sql)
		}
	}
}
