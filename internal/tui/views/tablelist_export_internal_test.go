package views

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

// TestAC_ExportFromSchemaPerspectivePreset proves opening the export menu
// for a perspective captures the preset filters, sort, and columns, and
// that a plain table honours the registry's column projection.
func TestAC_ExportFromSchemaPerspectivePreset(t *testing.T) {
	preset := &dataset.QueryOptionsPreset{
		Columns: []string{"id", "name"},
		Filters: []dataset.Filter{{Column: "name", Operator: "=", Value: "Alice"}},
		Sort:    []dataset.Sort{{Column: "id", Desc: true}},
	}
	ds := dataset.Dataset{
		Name:        "active_users",
		Table:       "users",
		Kind:        dataset.KindPerspective,
		ParentTable: "users",
		Preset:      preset,
	}

	m := NewTableListModel(style.New(true), keys.Default(), nil, nil, nil, nil)
	m = m.OpenExportMenu(ds)
	if !m.export.MenuActive() {
		t.Fatal("export menu not active after OpenExportMenu")
	}
	if m.export.ds.Name != "active_users" {
		t.Errorf("captured dataset = %q, want active_users", m.export.ds.Name)
	}
	if !reflect.DeepEqual(m.export.opts.Filters, preset.Filters) {
		t.Errorf("captured filters = %+v, want preset %+v", m.export.opts.Filters, preset.Filters)
	}
	if !reflect.DeepEqual(m.export.opts.Sort, preset.Sort) {
		t.Errorf("captured sort = %+v, want preset %+v", m.export.opts.Sort, preset.Sort)
	}
	if !reflect.DeepEqual(m.export.opts.Columns, preset.Columns) {
		t.Errorf("captured columns = %v, want preset %v", m.export.opts.Columns, preset.Columns)
	}

	// A plain table has no preset, so the registry projection is the
	// selection, matching what the row browser would export.
	registry := NewColumnRegistry()
	registry.Seed("users", []db.Column{{Name: "id"}, {Name: "name"}, {Name: "email"}})
	registry.Set("users", []ColumnSelection{
		{Name: "id", Visible: true},
		{Name: "name", Visible: false},
		{Name: "email", Visible: true},
	})
	m = NewTableListModel(style.New(true), keys.Default(), nil, nil, nil, nil).
		WithExport(nil, registry)
	m = m.OpenExportMenu(dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable})
	if want := []string{"id", "email"}; !reflect.DeepEqual(m.export.opts.Columns, want) {
		t.Errorf("plain table captured columns = %v, want registry projection %v", m.export.opts.Columns, want)
	}
}

// TestTableListExport_EscWhileExportingCancels proves esc during a running
// table-list export cancels it and shows the cancelled status.
func TestTableListExport_EscWhileExportingCancels(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable}
	m := NewTableListModel(style.New(true), keys.Default(), nil, nil, nil, nil)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m, _ = m.Update(TablesLoadedMsg{ds})

	m.export = m.export.Open(ds, dataset.QueryOptions{})
	m.export.state = exportExporting

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if got := m.StatusLine(); got != "Export cancelled" {
		t.Errorf("StatusLine after esc = %q, want %q", got, "Export cancelled")
	}
	if m.export.state != exportIdle {
		t.Error("session must return to idle after esc cancels the export")
	}
}
