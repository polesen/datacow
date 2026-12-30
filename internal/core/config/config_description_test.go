package config_test

import (
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func TestDatasetDescription_SaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "big.sql", "SELECT id FROM orders\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: inline_sql
    description: Inline SQL description.
    sql: SELECT id FROM orders
  - name: file_sql
    description: File SQL description.
    query_file: big.sql
  - name: table_ref
    description: Table description.
    table: orders
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 3 {
		t.Fatalf("expected 3 datasets, got %+v", cfg.Datasets)
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	want := map[string]string{
		"inline_sql": "Inline SQL description.",
		"file_sql":   "File SQL description.",
		"table_ref":  "Table description.",
	}
	if len(reloaded.Datasets) != len(want) {
		t.Fatalf("expected %d datasets after round trip, got %+v", len(want), reloaded.Datasets)
	}
	for _, ds := range reloaded.Datasets {
		if ds.Description != want[ds.Name] {
			t.Errorf("dataset %q description = %q, want %q", ds.Name, ds.Description, want[ds.Name])
		}
	}
}
