package dataset

import (
	"strings"
	"testing"
)

func TestApplyPresetOverlay(t *testing.T) {
	preset := &QueryOptionsPreset{
		Columns: []string{"id", "name"},
		Filters: []Filter{{Column: "status", Operator: "=", Value: "active"}},
		Sort:    []Sort{{Column: "id", Desc: true}},
	}
	ds := Dataset{Name: "p", Kind: KindPerspective, Preset: preset}

	opts := QueryOptions{}
	ApplyPreset(&opts, ds, nil, nil, nil)
	if strings.Join(opts.Columns, ",") != "id,name" {
		t.Errorf("columns = %v", opts.Columns)
	}
	if len(opts.Filters) != 1 || len(opts.Sort) != 1 {
		t.Fatalf("filters/sort = %v/%v", opts.Filters, opts.Sort)
	}

	flagFilter := Filter{Column: "status", Operator: "=", Value: "closed"}
	flagSort := Sort{Column: "name"}
	opts = QueryOptions{
		Columns: []string{"email"},
		Filters: []Filter{flagFilter},
		Sort:    []Sort{flagSort},
	}
	ApplyPreset(&opts, ds, []Filter{flagFilter}, []Sort{flagSort}, []string{"email"})
	if len(opts.Columns) != 1 || opts.Columns[0] != "email" {
		t.Errorf("provided columns did not replace the preset: %v", opts.Columns)
	}
	if len(opts.Filters) != 1 || opts.Filters[0].Value != "closed" {
		t.Errorf("provided filter did not replace the preset on that column: %v", opts.Filters)
	}
	if len(opts.Sort) != 1 || opts.Sort[0].Column != "name" || opts.Sort[0].Desc {
		t.Errorf("provided sort did not replace the preset: %v", opts.Sort)
	}
}
