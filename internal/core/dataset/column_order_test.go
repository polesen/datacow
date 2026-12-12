package dataset_test

import (
	"context"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
)

// TestQuery_SQLDatasetColumnOrder proves a SQL dataset keeps the query's column
// order instead of the map-random order a row scan would produce.
func TestQuery_SQLDatasetColumnOrder(t *testing.T) {
	ex := dataset.NewExecutor(sqliteClient(t))
	ds := dataset.Dataset{Name: "reordered", SQL: "SELECT name, id, price, tag FROM ds_products"}

	result, err := ex.Query(context.Background(), ds, dataset.QueryOptions{PageSize: 5})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	want := []string{"name", "id", "price", "tag"}
	if len(result.Columns) != len(want) {
		t.Fatalf("columns = %+v, want %v", result.Columns, want)
	}
	for i, name := range want {
		if result.Columns[i].Name != name {
			t.Errorf("column %d = %q, want %q", i, result.Columns[i].Name, name)
		}
	}
}

// TestQuery_SQLDatasetEmptyStillHasColumns covers the schema probe reading names
// from the driver, which works when no row exists to read map keys from.
func TestQuery_SQLDatasetEmptyStillHasColumns(t *testing.T) {
	ex := dataset.NewExecutor(sqliteClient(t))
	ds := dataset.Dataset{Name: "empty", SQL: "SELECT name, id FROM ds_products WHERE id = -1"}

	result, err := ex.Query(context.Background(), ds, dataset.QueryOptions{PageSize: 5})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(result.Rows) != 0 {
		t.Fatalf("rows = %d, want 0", len(result.Rows))
	}
	if len(result.Columns) != 2 || result.Columns[0].Name != "name" || result.Columns[1].Name != "id" {
		t.Errorf("columns = %+v, want [name id]", result.Columns)
	}
}
