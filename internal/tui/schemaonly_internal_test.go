package tui

import (
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
)

func TestSchemaOnlyOpenRowBrowserRefused(t *testing.T) {
	a := New(Config{Version: "test", SchemaOnly: true}, &stubClient{}, nil)
	a.width, a.height = 120, 40

	if !a.schemaOnly {
		t.Fatal("schemaOnly = false, want true from the startup flag")
	}
	cmd := a.openRowBrowser(dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable})
	if cmd != nil {
		t.Errorf("openRowBrowser cmd = %v, want nil", cmd)
	}
	if a.rowBrowserReady {
		t.Error("row browser ready in schema-only mode, want not ready")
	}
	if !strings.Contains(a.statusMsg, "schema-only") {
		t.Errorf("statusMsg = %q, want a schema-only message", a.statusMsg)
	}
	if header := a.renderHeader(); !strings.Contains(header, "schema-only") {
		t.Errorf("header does not show schema-only:\n%s", header)
	}
}

func TestSchemaOnlyFromDatasourceConfig(t *testing.T) {
	a := New(Config{
		Version:          "test",
		ActiveDatasource: "guarded",
		Datasources: []config.DatasourceConfig{
			{Name: "guarded", ConnectionString: "sqlite:///tmp/app.db", SchemaOnly: true},
		},
	}, &stubClient{}, nil)
	a.width, a.height = 120, 40

	if !a.schemaOnly {
		t.Fatal("schemaOnly = false, want true from the datasource config")
	}
	_ = a.openRowBrowser(dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable})
	if a.rowBrowserReady {
		t.Error("row browser ready for a schema-only datasource, want not ready")
	}
	if !strings.Contains(a.statusMsg, "schema-only") {
		t.Errorf("statusMsg = %q, want a schema-only message", a.statusMsg)
	}
}

func TestSchemaOnlySkipsVariablesPrompt(t *testing.T) {
	a := New(Config{Version: "test", SchemaOnly: true}, &stubClient{}, nil)
	a.width, a.height = 120, 40

	ds := dataset.Dataset{
		Name:      "recent",
		Kind:      dataset.KindDataset,
		SQL:       "select * from users where id > :min_id",
		Variables: []dataset.Variable{{Name: "min_id"}},
	}
	cmd := a.openDatasetOrPrompt(ds)
	if cmd != nil {
		t.Errorf("openDatasetOrPrompt cmd = %v, want nil", cmd)
	}
	if a.screen == screenVariables {
		t.Error("variables prompt opened in schema-only mode, want it skipped")
	}
	if a.rowBrowserReady {
		t.Error("row browser ready in schema-only mode, want not ready")
	}
	if !strings.Contains(a.statusMsg, "schema-only") {
		t.Errorf("statusMsg = %q, want a schema-only message", a.statusMsg)
	}
}

func TestSchemaOnlyOffOpensRowBrowser(t *testing.T) {
	a := New(Config{Version: "test"}, &stubClient{}, nil)
	a.width, a.height = 120, 40

	_ = a.openRowBrowser(dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable})
	if !a.rowBrowserReady {
		t.Fatal("row browser not ready without schema-only, want ready")
	}
}
