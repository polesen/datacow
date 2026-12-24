package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func writeSuggestionConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prodQueries := filepath.Join(dir, "prodq")
	stagingQueries := filepath.Join(dir, "stageq")
	if err := os.MkdirAll(prodQueries, 0o755); err != nil {
		t.Fatalf("mkdir prod queries: %v", err)
	}
	if err := os.MkdirAll(stagingQueries, 0o755); err != nil {
		t.Fatalf("mkdir staging queries: %v", err)
	}
	if err := os.WriteFile(filepath.Join(prodQueries, "prod_query.sql"), []byte("SELECT 1 AS id\n"), 0o600); err != nil {
		t.Fatalf("write prod query: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stagingQueries, "staging_query.sql"), []byte("SELECT 1 AS id\n"), 0o600); err != nil {
		t.Fatalf("write staging query: %v", err)
	}
	prodDSN := "sqlite://" + filepath.Join(dir, "prod.db")
	stagingDSN := "sqlite://" + filepath.Join(dir, "staging.db")
	return writeConfig(t, filepath.Join(dir, "datacow.yaml"), fmt.Sprintf(`
datasources:
  - name: prod
    connection_string: %q
    queries_dir: prodq
  - name: staging
    connection_string: %q
    queries_dir: stageq

datasets:
  - name: prod_only
    datasource: prod
    sql: "SELECT 1 AS id"
  - name: staging_only
    datasource: staging
    sql: "SELECT 1 AS id"
  - name: shared_unscoped
    sql: "SELECT 1 AS id"
`, prodDSN, stagingDSN))
}

func TestDatasourceSuggestionNarrowsToDatasetOwners(t *testing.T) {
	configPath := writeSuggestionConfig(t)
	setTerminal(t, false)
	t.Setenv("DATACOW_DATASOURCE", "")
	t.Setenv("DATACOW_DATASET", "")

	t.Run("no datasource selected lists only the prod owner", func(t *testing.T) {
		_, stderr, err := runCLI(t, "query", "prod_query", "--config", configPath, "-o", "jsonl")
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d (stderr %q)", err, exitUsage, stderr)
		}
		if !strings.Contains(stderr, "prod") || !strings.Contains(stderr, "prod_query") {
			t.Fatalf("stderr = %q, want prod and the dataset name", stderr)
		}
		if strings.Contains(stderr, "staging") {
			t.Fatalf("stderr = %q, must not list staging", stderr)
		}
		if !strings.Contains(stderr, "multiple datasources configured; pass --datasource or set DATACOW_DATASOURCE") {
			t.Fatalf("stderr = %q, want the selection hint kept", stderr)
		}
	})

	t.Run("unknown datasource lists only the prod owner", func(t *testing.T) {
		_, stderr, err := runCLI(t, "query", "prod_query", "--datasource", "nope", "--config", configPath, "-o", "jsonl")
		if err == nil || exitCode(err) != exitUnknownObject {
			t.Fatalf("got %v, want exit %d (stderr %q)", err, exitUnknownObject, stderr)
		}
		if !strings.Contains(stderr, "prod") {
			t.Fatalf("stderr = %q, want prod listed", stderr)
		}
		if strings.Contains(stderr, "staging") {
			t.Fatalf("stderr = %q, must not list staging", stderr)
		}
	})

	t.Run("unscoped dataset lists both", func(t *testing.T) {
		_, stderr, err := runCLI(t, "query", "shared_unscoped", "--config", configPath, "-o", "jsonl")
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d (stderr %q)", err, exitUsage, stderr)
		}
		if !strings.Contains(stderr, "prod") || !strings.Contains(stderr, "staging") {
			t.Fatalf("stderr = %q, want both datasources listed", stderr)
		}
	})

	t.Run("name absent from config falls back to both", func(t *testing.T) {
		_, stderr, err := runCLI(t, "query", "physical_only_table", "--config", configPath, "-o", "jsonl")
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d (stderr %q)", err, exitUsage, stderr)
		}
		if !strings.Contains(stderr, "prod") || !strings.Contains(stderr, "staging") {
			t.Fatalf("stderr = %q, want both datasources listed", stderr)
		}
	})

	t.Run("schema list without a name lists both", func(t *testing.T) {
		_, stderr, err := runCLI(t, "schema", "list", "--config", configPath)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("got %v, want exit %d (stderr %q)", err, exitUsage, stderr)
		}
		if !strings.Contains(stderr, "prod") || !strings.Contains(stderr, "staging") {
			t.Fatalf("stderr = %q, want both datasources listed", stderr)
		}
	})
}

func TestPerDatasourceQueriesDirListedOnlyOnOwner(t *testing.T) {
	dir := t.TempDir()
	prodQueries := filepath.Join(dir, "prodq")
	stagingQueries := filepath.Join(dir, "stageq")
	if err := os.MkdirAll(prodQueries, 0o755); err != nil {
		t.Fatalf("mkdir prod queries: %v", err)
	}
	if err := os.MkdirAll(stagingQueries, 0o755); err != nil {
		t.Fatalf("mkdir staging queries: %v", err)
	}
	if err := os.WriteFile(filepath.Join(prodQueries, "prod_query.sql"), []byte("SELECT id FROM t_prod\n"), 0o600); err != nil {
		t.Fatalf("write prod query: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stagingQueries, "staging_query.sql"), []byte("SELECT id FROM t_staging\n"), 0o600); err != nil {
		t.Fatalf("write staging query: %v", err)
	}
	prodDB := filepath.Join(dir, "prod.db")
	stagingDB := filepath.Join(dir, "staging.db")
	writeSQLiteDB(t, prodDB, []string{"CREATE TABLE t_prod (id INTEGER PRIMARY KEY)"})
	writeSQLiteDB(t, stagingDB, []string{"CREATE TABLE t_staging (id INTEGER PRIMARY KEY)"})
	configPath := writeConfig(t, filepath.Join(dir, "datacow.yaml"), fmt.Sprintf(`
datasources:
  - name: prod
    connection_string: "sqlite://%s"
    queries_dir: prodq
  - name: staging
    connection_string: "sqlite://%s"
    queries_dir: stageq
`, prodDB, stagingDB))
	setTerminal(t, false)
	t.Setenv("DATACOW_DATASOURCE", "")

	cases := []struct{ datasource, present, absent string }{
		{"prod", "prod_query", "staging_query"},
		{"staging", "staging_query", "prod_query"},
	}
	for _, tc := range cases {
		stdout, stderr, err := runCLI(t, "datasets", "list", "--datasource", tc.datasource, "--config", configPath, "-o", "jsonl")
		if err != nil {
			t.Fatalf("datasets list on %s: %v\n%s", tc.datasource, err, stderr)
		}
		if !strings.Contains(stdout, tc.present) || strings.Contains(stdout, tc.absent) {
			t.Errorf("datasets list on %s = %q, want %q and not %q", tc.datasource, stdout, tc.present, tc.absent)
		}
	}
}

func TestDatasourcesWithDatasetPerspective(t *testing.T) {
	cfg := &config.Config{
		Datasources: []config.DatasourceConfig{{Name: "prod"}, {Name: "staging"}},
		Datasets: []config.DatasetConfig{
			{Name: "orders", Datasource: "prod", Table: "orders", Perspectives: []config.PerspectiveConfig{{Name: "prod_recent"}}},
			{Name: "users", Table: "users", Perspectives: []config.PerspectiveConfig{{Name: "everywhere"}}},
		},
	}
	if got := datasourcesWithDataset(cfg, "prod_recent"); len(got) != 1 || got[0] != "prod" {
		t.Errorf("prod_recent owners = %v, want [prod]", got)
	}
	if got := datasourcesWithDataset(cfg, "everywhere"); len(got) != 2 {
		t.Errorf("everywhere owners = %v, want both datasources", got)
	}
	if got := datasourcesWithDataset(cfg, "nope"); len(got) != 0 {
		t.Errorf("unknown owners = %v, want none", got)
	}
}
