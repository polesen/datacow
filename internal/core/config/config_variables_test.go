package config_test

import (
	"path/filepath"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func TestLoad_VariablesOnlyOnSQLDatasets(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: plain
    table: users
    variables:
      - { name: plan, default: free }
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for variables on a table dataset")
	}
}

func TestLoad_VariablesInvalidName(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"", "1bad", "has-dash", "has space", "plan;drop"} {
		yaml := `
datasets:
  - name: q
    sql: SELECT 1
    variables:
      - { name: ` + quoteYAML(name) + `, default: free }
`
		path := writeFile(t, dir, "datacow.yaml", yaml)
		if _, err := config.Load(path); err == nil {
			t.Errorf("name %q: expected error, got nil", name)
		}
	}
}

func TestLoad_VariablesDuplicateName(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasets:
  - name: q
    sql: SELECT :plan
    variables:
      - { name: plan, default: free }
      - { name: plan, default: paid }
`)
	if _, err := config.Load(path); err == nil {
		t.Fatal("expected error for duplicate variable name")
	}
}

func TestLoad_VariablesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "datacow.yaml")

	cfg := &config.Config{
		Datasets: []config.DatasetConfig{{
			Name: "q",
			SQL:  "SELECT :plan, :year",
			Variables: []config.VariableConfig{
				{Name: "plan", Default: "free"},
				{Name: "year", Default: 2026},
			},
		}},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded.Datasets) != 1 {
		t.Fatalf("expected 1 dataset, got %d", len(loaded.Datasets))
	}
	ds := loaded.Datasets[0]
	if len(ds.Variables) != 2 {
		t.Fatalf("expected 2 variables, got %d", len(ds.Variables))
	}
	if ds.Variables[0].Name != "plan" || ds.Variables[0].Default != "free" {
		t.Errorf("variables[0] = %+v, want plan=free (string)", ds.Variables[0])
	}
	if ds.Variables[1].Name != "year" || ds.Variables[1].Default != 2026 {
		t.Errorf("variables[1] = %+v, want year=2026 (int)", ds.Variables[1])
	}
}

// quoteYAML wraps name as a single-quoted YAML scalar, escaping single quotes.
func quoteYAML(name string) string {
	out := "'"
	for _, r := range name {
		if r == '\'' {
			out += "''"
		} else {
			out += string(r)
		}
	}
	return out + "'"
}
