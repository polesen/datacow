package dataset_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

func TestLookup_DescriptionPreamble(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "multi-line join",
			sql:  "-- description: First part\n-- description: second part\nSELECT id FROM t",
			want: "First part second part",
		},
		{
			name: "case-insensitive prefix",
			sql:  "-- Description: Capitalised prefix\nSELECT id FROM t",
			want: "Capitalised prefix",
		},
		{
			name: "no space after dashes",
			sql:  "--description: Tight comment\nSELECT id FROM t",
			want: "Tight comment",
		},
		{
			name: "other leading comments tolerated",
			sql:  "-- a note about this query\n-- description: The real description\n-- another note\nSELECT id FROM t",
			want: "The real description",
		},
		{
			name: "blank lines tolerated",
			sql:  "\n\n-- description: After blanks\n\nSELECT id FROM t",
			want: "After blanks",
		},
		{
			name: "stops at first code line",
			sql:  "-- description: Before code\nSELECT id FROM t\n-- description: After code",
			want: "Before code",
		},
		{
			name: "empty when absent",
			sql:  "SELECT id FROM t",
			want: "",
		},
		{
			name: "description after code ignored",
			sql:  "SELECT id FROM t\n-- description: Too late",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := []config.DatasetConfig{{Name: "q", SQL: tc.sql}}
			got, err := dataset.Lookup(context.Background(), &stubClient{}, cfg, "", "q")
			if err != nil {
				t.Fatalf("Lookup: %v", err)
			}
			if got.Description != tc.want {
				t.Errorf("description = %q, want %q", got.Description, tc.want)
			}
			if got.SQL != tc.sql {
				t.Errorf("SQL mutated: got %q, want %q", got.SQL, tc.sql)
			}
		})
	}
}

func TestLookup_DescriptionPrecedence(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.DatasetConfig
		want string
	}{
		{
			name: "authored YAML wins over preamble",
			cfg:  config.DatasetConfig{Name: "q", Description: "Authored text.", SQL: "-- description: Preamble text.\nSELECT id FROM t"},
			want: "Authored text.",
		},
		{
			name: "authored text is trimmed",
			cfg:  config.DatasetConfig{Name: "q", Description: "  Padded text.  ", SQL: "SELECT id FROM t"},
			want: "Padded text.",
		},
		{
			name: "blank authored falls back to preamble",
			cfg:  config.DatasetConfig{Name: "q", Description: "   ", SQL: "-- description: Preamble text.\nSELECT id FROM t"},
			want: "Preamble text.",
		},
		{
			name: "authored description on a table dataset",
			cfg:  config.DatasetConfig{Name: "orders", Description: "Table text.", Table: "orders"},
			want: "Table text.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := dataset.Lookup(context.Background(), &stubClient{}, []config.DatasetConfig{tc.cfg}, "", tc.cfg.Name)
			if err != nil {
				t.Fatalf("Lookup: %v", err)
			}
			if got.Description != tc.want {
				t.Errorf("description = %q, want %q", got.Description, tc.want)
			}
		})
	}
}

func TestLookup_TableTierDescription(t *testing.T) {
	client := &stubClient{tables: []db.TableEntry{
		{Name: "events", Kind: db.KindTable, Description: "Catalog comment for events."},
	}}
	got, err := dataset.Lookup(context.Background(), client, nil, "", "events")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if got.Description != "Catalog comment for events." {
		t.Errorf("description = %q, want the catalog comment", got.Description)
	}
}

func TestLookup_ConfigTableCatalogDescriptionFallback(t *testing.T) {
	client := &stubClient{tables: []db.TableEntry{
		{Name: "events", Kind: db.KindTable, Description: "Catalog comment for events."},
	}}
	cfg := []config.DatasetConfig{{Name: "events", Table: "events"}}
	got, err := dataset.Lookup(context.Background(), client, cfg, "", "events")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if got.Description != "Catalog comment for events." {
		t.Errorf("description = %q, want the catalog fallback so describe matches list", got.Description)
	}
}

func TestLookup_PerspectiveCatalogDescriptionFallback(t *testing.T) {
	client := &stubClient{tables: []db.TableEntry{
		{Name: "events", Kind: db.KindTable, Description: "Catalog comment for events."},
	}}
	cfg := []config.DatasetConfig{{
		Name:         "events",
		Table:        "events",
		Perspectives: []config.PerspectiveConfig{{Name: "errors_only"}},
	}}
	got, err := dataset.Lookup(context.Background(), client, cfg, "", "errors_only")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if got.Kind != dataset.KindPerspective || got.Description != "Catalog comment for events." {
		t.Errorf("perspective = %+v, want KindPerspective with the parent catalog description", got)
	}
}

func TestResolve_Descriptions(t *testing.T) {
	t.Run("auto entry carries catalog description", func(t *testing.T) {
		sc := &stubClient{tables: []db.TableEntry{
			{Name: "events", Kind: db.KindTable, Description: "Catalog comment."},
		}}
		got, err := dataset.NewResolver(sc, nil, "").Resolve(context.Background())
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(got) != 1 || got[0].Description != "Catalog comment." {
			t.Fatalf("got %+v, want one auto entry with the catalog description", got)
		}
	})

	t.Run("config plain table authored description wins over catalog in dedup", func(t *testing.T) {
		sc := &stubClient{tables: []db.TableEntry{
			{Name: "events", Kind: db.KindTable, Description: "Catalog comment."},
		}}
		cfg := []config.DatasetConfig{{Name: "events", Table: "events", Description: "Authored text."}}
		got, err := dataset.NewResolver(sc, cfg, "").Resolve(context.Background())
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d datasets, want the deduped single entry: %+v", len(got), got)
		}
		if got[0].Description != "Authored text." {
			t.Errorf("description = %q, want authored text to win", got[0].Description)
		}
	})

	t.Run("dedup keeps catalog description when config is silent", func(t *testing.T) {
		sc := &stubClient{tables: []db.TableEntry{
			{Name: "events", Kind: db.KindTable, Description: "Catalog comment."},
		}}
		cfg := []config.DatasetConfig{{Name: "events", Table: "events"}}
		got, err := dataset.NewResolver(sc, cfg, "").Resolve(context.Background())
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(got) != 1 || got[0].Description != "Catalog comment." {
			t.Fatalf("got %+v, want the catalog description retained", got)
		}
	})

	t.Run("config SQL entry carries preamble description", func(t *testing.T) {
		cfg := []config.DatasetConfig{{Name: "q", SQL: "-- description: Preamble text.\nSELECT id FROM t"}}
		got, err := dataset.NewResolver(&stubClient{}, cfg, "").Resolve(context.Background())
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(got) != 1 || got[0].Description != "Preamble text." {
			t.Fatalf("got %+v, want the preamble description", got)
		}
	})

	t.Run("perspective inherits catalog description when parent is silent", func(t *testing.T) {
		sc := &stubClient{tables: []db.TableEntry{
			{Name: "logs", Kind: db.KindTable, Description: "Catalog comment."},
		}}
		cfg := []config.DatasetConfig{{
			Name:         "logs",
			Table:        "logs",
			Perspectives: []config.PerspectiveConfig{{Name: "errors"}},
		}}
		got, err := dataset.NewResolver(sc, cfg, "").Resolve(context.Background())
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("got %+v, want parent plus perspective", got)
		}
		if got[1].Kind != dataset.KindPerspective || got[1].Description != "Catalog comment." {
			t.Errorf("perspective = %+v, want KindPerspective with the catalog description", got[1])
		}
	})

	t.Run("perspective inherits parent description", func(t *testing.T) {
		cfg := []config.DatasetConfig{{
			Name:        "logs",
			Table:       "logs",
			Description: "Parent text.",
			Perspectives: []config.PerspectiveConfig{
				{Name: "errors"},
			},
		}}
		got, err := dataset.NewResolver(&stubClient{}, cfg, "").Resolve(context.Background())
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("got %+v, want parent plus perspective", got)
		}
		if got[1].Kind != dataset.KindPerspective || got[1].Description != "Parent text." {
			t.Errorf("perspective = %+v, want KindPerspective inheriting the parent description", got[1])
		}
	})
}

func TestExecutor_PreambleExecutesAsPlainSQL(t *testing.T) {
	client := sqliteClient(t)
	ex := dataset.NewExecutor(client)
	ctx := context.Background()

	plain := dataset.Dataset{Name: "plain", SQL: "SELECT name FROM ds_products ORDER BY id"}
	withPreamble := dataset.Dataset{
		Name: "with_preamble",
		SQL:  "-- description: All product names, filtered by :ghost in prose only.\nSELECT name FROM ds_products ORDER BY id",
	}

	unbound, err := withPreamble.UnboundVariables()
	if err != nil {
		t.Fatalf("UnboundVariables: %v", err)
	}
	if len(unbound) != 0 {
		t.Errorf("unbound variables = %v, want none: a :var in the preamble is not a query variable", unbound)
	}

	wantResult, err := ex.Query(ctx, plain, dataset.QueryOptions{PageSize: 100})
	if err != nil {
		t.Fatalf("Query plain: %v", err)
	}
	gotResult, err := ex.Query(ctx, withPreamble, dataset.QueryOptions{PageSize: 100})
	if err != nil {
		t.Fatalf("Query with preamble: %v", err)
	}
	if !reflect.DeepEqual(gotResult.Rows, wantResult.Rows) {
		t.Errorf("rows differ:\n got %v\nwant %v", gotResult.Rows, wantResult.Rows)
	}
	if len(gotResult.Rows) != 5 {
		t.Errorf("rows = %d, want 5 seeded products", len(gotResult.Rows))
	}
}
