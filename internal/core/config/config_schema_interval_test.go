package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/config"
)

func TestLoad_SchemaQueryInterval(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: paced
    connection_string: postgres://user:pass@prod/mydb
    schema_query_interval: 250ms
  - name: off
    connection_string: postgres://user:pass@prod/mydb
    schema_query_interval: 0s
  - name: plain
    connection_string: postgres://user:pass@prod/mydb
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tests := []struct {
		name string
		want time.Duration
		ok   bool
	}{
		{"paced", 250 * time.Millisecond, true},
		{"off", 0, true},
		{"plain", 0, false},
		{"unknown", 0, false},
	}
	for _, tt := range tests {
		got, ok := config.SchemaQueryIntervalDatasource(cfg.Datasources, tt.name)
		if ok != tt.ok || got != tt.want {
			t.Errorf("SchemaQueryIntervalDatasource(%q) = (%v, %v), want (%v, %v)", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

func TestLoad_NegativeSchemaQueryInterval(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "datacow.yaml", `
datasources:
  - name: paced
    connection_string: postgres://user:pass@prod/mydb
    schema_query_interval: -5ms
`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for negative schema_query_interval")
	}
	if !strings.Contains(err.Error(), "schema_query_interval") {
		t.Errorf("error %q does not mention schema_query_interval", err)
	}
}

func TestSaveLoad_SchemaQueryIntervalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/datacow.yaml"
	paced := 250 * time.Millisecond
	off := time.Duration(0)
	cfg := &config.Config{
		Datasources: []config.DatasourceConfig{
			{Name: "paced", ConnectionString: "postgres://user:pass@prod/mydb", SchemaQueryInterval: &paced},
			{Name: "off", ConnectionString: "postgres://user:pass@prod/mydb", SchemaQueryInterval: &off},
			{Name: "plain", ConnectionString: "postgres://user:pass@prod/mydb"},
		},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	tests := []struct {
		name string
		want time.Duration
		ok   bool
	}{
		{"paced", 250 * time.Millisecond, true},
		{"off", 0, true},
		{"plain", 0, false},
	}
	for _, tt := range tests {
		got, ok := config.SchemaQueryIntervalDatasource(loaded.Datasources, tt.name)
		if ok != tt.ok || got != tt.want {
			t.Errorf("after round trip, SchemaQueryIntervalDatasource(%q) = (%v, %v), want (%v, %v)", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}
