package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// A query_file path resolves against the config file's directory, not the
// process working directory: the file exists only under the config subdir.
func TestLoad_QueryFileHydratesSQL(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "cfg")
	mustMkdir(t, filepath.Join(sub, "queries"))
	content := "SELECT marker_alpha, id FROM orders\n-- trailing comment\n"
	writeFile(t, filepath.Join(sub, "queries"), "big.sql", content)
	path := writeFile(t, sub, "datacow.yaml", `
datasets:
  - name: big_orders
    query_file: queries/big.sql
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 1 {
		t.Fatalf("expected 1 dataset, got %d", len(cfg.Datasets))
	}
	ds := cfg.Datasets[0]
	if ds.QueryFile != "queries/big.sql" {
		t.Errorf("query_file = %q, want queries/big.sql", ds.QueryFile)
	}
	if ds.SQL != content {
		t.Errorf("sql = %q, want file content verbatim %q", ds.SQL, content)
	}
}

func TestLoad_QueryFileVariablesAllowed(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "q.sql", "SELECT id FROM orders WHERE status = :status\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: by_status
    query_file: q.sql
    variables:
      - { name: status, default: shipped }
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 1 || len(cfg.Datasets[0].Variables) != 1 {
		t.Fatalf("expected 1 dataset with 1 variable, got %+v", cfg.Datasets)
	}
	if cfg.Datasets[0].Variables[0].Name != "status" {
		t.Errorf("variable name = %q, want status", cfg.Datasets[0].Variables[0].Name)
	}
}

func TestLoad_QueryFilePerspectivesRejected(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "q.sql", "SELECT id FROM orders\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: by_status
    query_file: q.sql
    perspectives:
      - name: Bad Perspective
`)
	if _, err := config.Load(path); err == nil {
		t.Fatal("expected error for perspectives on a query_file dataset")
	}
}

func TestLoad_QueryFileMissingNamesDataset(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: ghost
    query_file: nope/missing.sql
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for a missing query file")
	}
	if !strings.Contains(err.Error(), "ghost") || !strings.Contains(err.Error(), "nope/missing.sql") {
		t.Errorf("error = %q, want it to name the dataset and the query_file", err)
	}
}

func TestLoad_QueryFileEmpty(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "empty.sql", "  \n\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: blank
    query_file: empty.sql
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for an empty query file")
	}
	if !strings.Contains(err.Error(), "blank") {
		t.Errorf("error = %q, want it to name the dataset", err)
	}
}

func TestLoad_QueryFileWithSQLErrors(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: broken
    sql: SELECT 1
    query_file: q.sql
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for sql and query_file together")
	}
	if !strings.Contains(err.Error(), "query_file") {
		t.Errorf("error = %q, want it to name query_file", err)
	}
}

func TestLoad_QueryFileWithTableErrors(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: broken
    table: orders
    query_file: q.sql
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for table and query_file together")
	}
	if !strings.Contains(err.Error(), "query_file") {
		t.Errorf("error = %q, want it to name query_file", err)
	}
}

func TestLoad_NoSourceErrorNamesQueryFile(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: broken
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error when no source is set")
	}
	if !strings.Contains(err.Error(), "query_file") {
		t.Errorf("error = %q, want it to name query_file", err)
	}
}

func TestLoad_QueryFileTildeExpansion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeFile(t, home, "q.sql", "SELECT from_home\n")

	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: homed
    query_file: ~/q.sql
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 1 || cfg.Datasets[0].SQL != "SELECT from_home\n" {
		t.Fatalf("expected SQL from the home query file, got %+v", cfg.Datasets)
	}
}

// Save keeps only the query_file reference in YAML; the SQL stays in the file
// and a reload yields the same SQL. Save must not mutate the caller's Config.
func TestSaveLoad_QueryFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "big.sql", "SELECT marker_alpha FROM orders\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: big_orders
    query_file: big.sql
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	before := cfg.Datasets[0].SQL

	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if cfg.Datasets[0].SQL != before {
		t.Errorf("Save mutated the caller's Config: SQL = %q, want %q", cfg.Datasets[0].SQL, before)
	}

	text := readText(t, path)
	if !strings.Contains(text, "query_file: big.sql") {
		t.Errorf("saved YAML missing the query_file key:\n%s", text)
	}
	if strings.Contains(text, "marker_alpha") {
		t.Errorf("saved YAML inlines the file SQL:\n%s", text)
	}

	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if len(reloaded.Datasets) != 1 || reloaded.Datasets[0].SQL != before {
		t.Fatalf("reloaded SQL = %+v, want %q", reloaded.Datasets, before)
	}
}

// Editing a file-backed dataset writes the .sql file and leaves the YAML
// holding only the reference.
func TestUpdateDatasetSQL_QueryFileWritesFile(t *testing.T) {
	dir := t.TempDir()
	queryPath := writeFile(t, dir, "big.sql", "SELECT marker_before FROM orders\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: big_orders
    query_file: big.sql
`)
	if err := config.UpdateDatasetSQL(path, "big_orders", "SELECT updated_marker FROM orders\n"); err != nil {
		t.Fatalf("UpdateDatasetSQL: %v", err)
	}
	if got := readText(t, queryPath); got != "SELECT updated_marker FROM orders\n" {
		t.Errorf("query file = %q, want the new SQL", got)
	}
	text := readText(t, path)
	if strings.Contains(text, "updated_marker") || strings.Contains(text, "marker_before") {
		t.Errorf("config YAML carries inline SQL:\n%s", text)
	}
	if !strings.Contains(text, "query_file: big.sql") {
		t.Errorf("config YAML lost the query_file reference:\n%s", text)
	}

	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load after update: %v", err)
	}
	if len(reloaded.Datasets) != 1 || reloaded.Datasets[0].SQL != "SELECT updated_marker FROM orders\n" {
		t.Fatalf("reloaded datasets = %+v, want the updated SQL", reloaded.Datasets)
	}
}

func TestLoad_QueriesDirDiscovery(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "cfg")
	queries := filepath.Join(sub, "queries")
	mustMkdir(t, queries)
	writeFile(t, queries, "b_second.sql", "SELECT second\n")
	writeFile(t, queries, "a_first.sql", "SELECT first\n")
	writeFile(t, queries, "ignore.txt", "SELECT ignored\n")
	writeFile(t, queries, ".hidden.sql", "SELECT hidden\n")
	mustMkdir(t, filepath.Join(queries, "subdir.sql"))

	path := writeFile(t, sub, "datacow.yaml", `
queries_dir: queries
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 2 {
		t.Fatalf("expected 2 discovered datasets, got %+v", cfg.Datasets)
	}
	first, second := cfg.Datasets[0], cfg.Datasets[1]
	if first.Name != "a_first" || second.Name != "b_second" {
		t.Errorf("names = [%q %q], want [a_first b_second] in sorted order", first.Name, second.Name)
	}
	if first.SQL != "SELECT first\n" || second.SQL != "SELECT second\n" {
		t.Errorf("sql = [%q %q], want the file contents", first.SQL, second.SQL)
	}
	if first.Datasource != "" || second.Datasource != "" {
		t.Errorf("discovered datasets must be unscoped, got datasource %q and %q", first.Datasource, second.Datasource)
	}
	if want := filepath.Join("queries", "a_first.sql"); first.QueryFile != want {
		t.Errorf("query_file = %q, want %q", first.QueryFile, want)
	}
}

// An explicit dataset wins over a discovered file with the same stem.
func TestLoad_QueriesDirExplicitWins(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a_first.sql", "SELECT discovered\n")
	path := writeFile(t, dir, "datacow.yaml", `
queries_dir: .

datasets:
  - name: a_first
    table: orders
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 1 {
		t.Fatalf("expected 1 dataset, got %+v", cfg.Datasets)
	}
	ds := cfg.Datasets[0]
	if ds.Table != "orders" || ds.SQL != "" {
		t.Errorf("dataset = %+v, want the explicit table entry", ds)
	}
}

// Editing a discovered dataset writes its .sql file like any query_file.
func TestUpdateDatasetSQL_DiscoveredWritesFile(t *testing.T) {
	dir := t.TempDir()
	queryPath := writeFile(t, dir, "zz_discovered.sql", "SELECT before\n")
	path := writeFile(t, dir, "datacow.yaml", `
queries_dir: .
`)
	if err := config.UpdateDatasetSQL(path, "zz_discovered", "SELECT after\n"); err != nil {
		t.Fatalf("UpdateDatasetSQL: %v", err)
	}
	if got := readText(t, queryPath); got != "SELECT after\n" {
		t.Errorf("query file = %q, want the new SQL", got)
	}
	text := readText(t, path)
	if strings.Contains(text, "SELECT after") {
		t.Errorf("config YAML should not gain the new SQL:\n%s", text)
	}
}

// Discovered datasets never reach YAML on Save; the directory still yields
// them on the next Load.
func TestSaveLoad_DiscoveredAbsentFromYAML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "zz_discovered.sql", "SELECT marker_discovered\n")
	path := writeFile(t, dir, "datacow.yaml", `
queries_dir: .
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 1 || cfg.Datasets[0].Name != "zz_discovered" {
		t.Fatalf("expected the discovered dataset, got %+v", cfg.Datasets)
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	text := readText(t, path)
	if strings.Contains(text, "zz_discovered") || strings.Contains(text, "marker_discovered") {
		t.Errorf("saved YAML carries the discovered dataset or its SQL:\n%s", text)
	}
	if !strings.Contains(text, "queries_dir: .") {
		t.Errorf("saved YAML lost queries_dir:\n%s", text)
	}

	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if len(reloaded.Datasets) != 1 || reloaded.Datasets[0].SQL != "SELECT marker_discovered\n" {
		t.Fatalf("reloaded datasets = %+v, want the discovered dataset back", reloaded.Datasets)
	}
}

func TestLoad_QueriesDirMissingErrors(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
queries_dir: no_such_dir
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for a missing queries_dir")
	}
	if !strings.Contains(err.Error(), "queries_dir") || !strings.Contains(err.Error(), "no_such_dir") {
		t.Errorf("error = %q, want it to name queries_dir and its value", err)
	}
}

func TestLoad_PerDatasourceQueriesDirDiscovery(t *testing.T) {
	dir := t.TempDir()
	prodQueries := filepath.Join(dir, "prodqueries")
	mustMkdir(t, prodQueries)
	writeFile(t, prodQueries, "a_first.sql", "SELECT first\n")
	writeFile(t, prodQueries, "b_second.sql", "SELECT second\n")

	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: prod
    connection_string: "sqlite:///prod.db"
    queries_dir: prodqueries
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 2 {
		t.Fatalf("expected 2 discovered datasets, got %+v", cfg.Datasets)
	}
	for i, want := range []struct{ name, sql string }{
		{"a_first", "SELECT first\n"},
		{"b_second", "SELECT second\n"},
	} {
		ds := cfg.Datasets[i]
		if ds.Name != want.name || ds.SQL != want.sql {
			t.Errorf("dataset %d = %+v, want name %q sql %q", i, ds, want.name, want.sql)
		}
		if ds.Datasource != "prod" {
			t.Errorf("dataset %d datasource = %q, want prod", i, ds.Datasource)
		}
		if wantFile := filepath.Join("prodqueries", want.name+".sql"); ds.QueryFile != wantFile {
			t.Errorf("dataset %d query_file = %q, want %q", i, ds.QueryFile, wantFile)
		}
	}
}

func TestLoad_PerDatasourceQueriesDirSameStemBothKept(t *testing.T) {
	dir := t.TempDir()
	prodQueries := filepath.Join(dir, "prodq")
	stagingQueries := filepath.Join(dir, "stageq")
	mustMkdir(t, prodQueries)
	mustMkdir(t, stagingQueries)
	writeFile(t, prodQueries, "shared.sql", "SELECT prod_shared\n")
	writeFile(t, stagingQueries, "shared.sql", "SELECT staging_shared\n")

	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: prod
    connection_string: "sqlite:///prod.db"
    queries_dir: prodq
  - name: staging
    connection_string: "sqlite:///staging.db"
    queries_dir: stageq
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Datasets) != 2 {
		t.Fatalf("expected both scoped datasets, got %+v", cfg.Datasets)
	}
	byDatasource := map[string]config.DatasetConfig{}
	for _, ds := range cfg.Datasets {
		byDatasource[ds.Datasource] = ds
	}
	prod, staging := byDatasource["prod"], byDatasource["staging"]
	if prod.Name != "shared" || prod.SQL != "SELECT prod_shared\n" || prod.QueryFile != filepath.Join("prodq", "shared.sql") {
		t.Errorf("prod dataset = %+v", prod)
	}
	if staging.Name != "shared" || staging.SQL != "SELECT staging_shared\n" || staging.QueryFile != filepath.Join("stageq", "shared.sql") {
		t.Errorf("staging dataset = %+v", staging)
	}
}

func TestLoad_PerDatasourceQueriesDirExplicitOverlap(t *testing.T) {
	cases := []struct {
		name    string
		scoped  string
		wantLen int
	}{
		{"same scope wins", "    datasource: prod\n", 1},
		{"other scope does not block", "    datasource: staging\n", 2},
		{"unscoped blocks", "", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			prodQueries := filepath.Join(dir, "prodq")
			mustMkdir(t, prodQueries)
			writeFile(t, prodQueries, "shared.sql", "SELECT discovered\n")
			path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: prod
    connection_string: "sqlite:///prod.db"
    queries_dir: prodq
  - name: staging
    connection_string: "sqlite:///staging.db"

datasets:
  - name: shared
`+tc.scoped+`    table: orders
`)
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if len(cfg.Datasets) != tc.wantLen {
				t.Fatalf("expected %d datasets, got %+v", tc.wantLen, cfg.Datasets)
			}
			explicit := cfg.Datasets[0]
			if explicit.Table != "orders" || explicit.SQL != "" {
				t.Errorf("explicit dataset = %+v, want the table entry to win first", explicit)
			}
			if tc.wantLen == 2 {
				discovered := cfg.Datasets[1]
				if discovered.Datasource != "prod" || discovered.SQL != "SELECT discovered\n" || discovered.QueryFile != filepath.Join("prodq", "shared.sql") {
					t.Errorf("discovered dataset = %+v, want prod scoped file entry", discovered)
				}
			}
		})
	}
}

func TestLoad_PerDatasourceQueriesDirMissingErrors(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: prod
    connection_string: "sqlite:///prod.db"
    queries_dir: no_such_prod_dir
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for a missing per-datasource queries_dir")
	}
	for _, want := range []string{"datasource", `"prod"`, "queries_dir", "no_such_prod_dir"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to contain %q", err, want)
		}
	}
}

func TestSaveLoad_PerDatasourceQueriesDirRoundTrip(t *testing.T) {
	dir := t.TempDir()
	prodQueries := filepath.Join(dir, "prodq")
	mustMkdir(t, prodQueries)
	writeFile(t, prodQueries, "prod_only.sql", "SELECT marker_prod_only\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: prod
    connection_string: "sqlite:///prod.db"
    queries_dir: prodq
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	text := readText(t, path)
	if !strings.Contains(text, "queries_dir: prodq") {
		t.Errorf("saved YAML lost the per-datasource queries_dir:\n%s", text)
	}
	if strings.Contains(text, "prod_only") || strings.Contains(text, "marker_prod_only") {
		t.Errorf("saved YAML carries the discovered dataset or its SQL:\n%s", text)
	}

	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if len(reloaded.Datasources) != 1 || reloaded.Datasources[0].QueriesDir != "prodq" {
		t.Fatalf("reloaded datasources = %+v, want queries_dir prodq preserved", reloaded.Datasources)
	}
	if len(reloaded.Datasets) != 1 || reloaded.Datasets[0].Datasource != "prod" || reloaded.Datasets[0].SQL != "SELECT marker_prod_only\n" {
		t.Fatalf("reloaded datasets = %+v, want the discovered prod dataset back", reloaded.Datasets)
	}
}

func TestUpdateDatasetSQL_AmbiguousPerDatasourceWritesNeither(t *testing.T) {
	dir := t.TempDir()
	prodQueries := filepath.Join(dir, "prodq")
	stagingQueries := filepath.Join(dir, "stageq")
	mustMkdir(t, prodQueries)
	mustMkdir(t, stagingQueries)
	prodPath := writeFile(t, prodQueries, "shared.sql", "SELECT prod_before\n")
	stagingPath := writeFile(t, stagingQueries, "shared.sql", "SELECT staging_before\n")
	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: prod
    connection_string: "sqlite:///prod.db"
    queries_dir: prodq
  - name: staging
    connection_string: "sqlite:///staging.db"
    queries_dir: stageq
`)
	err := config.UpdateDatasetSQL(path, "shared", "SELECT updated\n")
	if err == nil {
		t.Fatal("expected an ambiguity error")
	}
	if !strings.Contains(err.Error(), "shared") || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("error = %q, want it to name the dataset as ambiguous", err)
	}
	if got := readText(t, prodPath); got != "SELECT prod_before\n" {
		t.Errorf("prod query file = %q, want unchanged", got)
	}
	if got := readText(t, stagingPath); got != "SELECT staging_before\n" {
		t.Errorf("staging query file = %q, want unchanged", got)
	}
}
