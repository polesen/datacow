package config_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/polesen/datacow/internal/core/config"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()

	property := func(a, b uint64) bool {
		name := fmt.Sprintf("ds-%x", a)
		table := fmt.Sprintf("tbl_%x", b)
		cfg := &config.Config{
			Datasources: []config.DatasourceConfig{{
				Name:             name,
				ConnectionString: "postgres://user:pass@host:5432/db?sslmode=disable",
			}},
			Datasets: []config.DatasetConfig{{
				Name:       name,
				Datasource: name,
				Table:      table,
				Perspectives: []config.PerspectiveConfig{{
					Name:    "recent",
					Columns: []string{"id", "name"},
					Filters: []config.FilterConfig{{
						Column:   "name",
						Operator: "like",
						Value:    "%example%",
					}},
					Sort: []config.SortConfig{{Column: "id", Desc: true}},
				}},
			}},
		}

		path := filepath.Join(dir, fmt.Sprintf("%x.yaml", a))
		if err := config.Save(path, cfg); err != nil {
			return false
		}
		got, err := config.Load(path)
		if err != nil {
			return false
		}
		return reflect.DeepEqual(cfg, got)
	}

	if err := quick.Check(property, &quick.Config{MaxCount: 100}); err != nil {
		t.Error(err)
	}
}

func TestAppendPerspectiveIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	p := config.PerspectiveConfig{
		Name:    "recent",
		Columns: []string{"id", "name"},
		Sort:    []config.SortConfig{{Column: "id", Desc: true}},
	}

	if err := config.AppendPerspective(path, "prod", "orders", p); err != nil {
		t.Fatalf("first append: %v", err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := config.AppendPerspective(path, "prod", "orders", p); err != nil {
		t.Fatalf("second append: %v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(first, second) {
		t.Errorf("AppendPerspective changed the file on a repeated call:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

func TestUpdateDatasetSQLRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	cfg := &config.Config{
		Datasets: []config.DatasetConfig{{
			Name: "active",
			SQL:  "SELECT 1",
		}},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := config.UpdateDatasetSQL(path, "active", "SELECT 2"); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Datasets) != 1 || got.Datasets[0].SQL != "SELECT 2" {
		t.Fatalf("unexpected config: %+v", got)
	}
}
