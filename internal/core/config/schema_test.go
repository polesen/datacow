package config_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

type schemaDoc struct {
	Schema     string                          `json:"$schema"`
	Type       any                             `json:"type"`
	Properties map[string]json.RawMessage      `json:"properties"`
	Defs       map[string]schemaDef            `json:"$defs"`
}

type schemaDef struct {
	Properties map[string]schemaProperty `json:"properties"`
}

type schemaProperty struct {
	Enum []string `json:"enum"`
}

func loadSchema(t *testing.T) schemaDoc {
	t.Helper()
	var doc schemaDoc
	if err := json.Unmarshal(config.SchemaJSON(), &doc); err != nil {
		t.Fatalf("parse SchemaJSON: %v", err)
	}
	return doc
}

// yamlKeys returns the yaml key for every exported field of sample, with any
// tag options such as omitempty stripped.
func yamlKeys(sample any) []string {
	typ := reflect.TypeOf(sample)
	var keys []string
	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("yaml")
		if tag == "" || tag == "-" {
			continue
		}
		key, _, _ := strings.Cut(tag, ",")
		if key == "" || key == "-" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func propertyKeys[V any](properties map[string]V) []string {
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func assertKeysMatch(t *testing.T, structName string, sample any, schemaKeys []string) {
	t.Helper()
	want := yamlKeys(sample)
	for _, key := range want {
		if !contains(schemaKeys, key) {
			t.Errorf("%s field %q has no schema property", structName, key)
		}
	}
	for _, key := range schemaKeys {
		if !contains(want, key) {
			t.Errorf("schema property %q has no %s field", key, structName)
		}
	}
}

func contains(keys []string, want string) bool {
	for _, key := range keys {
		if key == want {
			return true
		}
	}
	return false
}

func TestSchemaMatchesConfigStructs(t *testing.T) {
	doc := loadSchema(t)

	assertKeysMatch(t, "Config", config.Config{}, propertyKeys(doc.Properties))

	defs := []struct {
		name   string
		sample any
	}{
		{"DatasourceConfig", config.DatasourceConfig{}},
		{"TLSConfig", config.TLSConfig{}},
		{"DatasetConfig", config.DatasetConfig{}},
		{"VariableConfig", config.VariableConfig{}},
		{"PerspectiveConfig", config.PerspectiveConfig{}},
		{"FilterConfig", config.FilterConfig{}},
		{"SortConfig", config.SortConfig{}},
	}
	schemaDefFor := map[string]string{
		"DatasourceConfig":  "datasource",
		"TLSConfig":         "tls",
		"DatasetConfig":     "dataset",
		"VariableConfig":    "variable",
		"PerspectiveConfig": "perspective",
		"FilterConfig":      "filter",
		"SortConfig":        "sort",
	}

	for _, tc := range defs {
		t.Run(tc.name, func(t *testing.T) {
			defName := schemaDefFor[tc.name]
			def, ok := doc.Defs[defName]
			if !ok {
				t.Fatalf("schema has no $def %q for %s", defName, tc.name)
			}
			assertKeysMatch(t, tc.name, tc.sample, propertyKeys(def.Properties))
		})
	}
}

func TestSchemaTLSModeEnumAndDatasetSources(t *testing.T) {
	doc := loadSchema(t)

	tls, ok := doc.Defs["tls"]
	if !ok {
		t.Fatal("schema has no $def tls")
	}
	mode, ok := tls.Properties["mode"]
	if !ok {
		t.Fatal("tls schema has no mode property")
	}
	wantModes := []string{"disable", "require", "verify-full"}
	if !reflect.DeepEqual(mode.Enum, wantModes) {
		t.Errorf("tls.mode enum = %v, want %v", mode.Enum, wantModes)
	}

	dataset, ok := doc.Defs["dataset"]
	if !ok {
		t.Fatal("schema has no $def dataset")
	}
	for _, source := range []string{"table", "sql", "query_file"} {
		if _, ok := dataset.Properties[source]; !ok {
			t.Errorf("dataset schema missing source key %q", source)
		}
	}
}
