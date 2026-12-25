package views_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func pressExportKey(m views.TableListModel) (views.TableListModel, tea.Cmd) {
	return m.Update(pressKey('x'))
}

// TestAC_ExportMenuOpensFromTableList proves x on a selected dataset asks
// for an export without opening the menu itself, and that opening the menu
// shows the format bar in the pane at the same total height.
func TestAC_ExportMenuOpensFromTableList(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
		{Name: "orders", Table: "orders", Kind: dataset.KindTable},
	})
	heightBefore := lipgloss.Height(m.View())

	var cmd tea.Cmd
	m, cmd = pressExportKey(m)
	if cmd == nil {
		t.Fatal("x with a dataset selected returned no command")
	}
	msgs := runCmd(t, cmd)
	if len(msgs) != 1 {
		t.Fatalf("x produced %d messages, want one ExportRequestedMsg", len(msgs))
	}
	req, ok := msgs[0].(views.ExportRequestedMsg)
	if !ok {
		t.Fatalf("x produced %T, want views.ExportRequestedMsg", msgs[0])
	}
	if req.Dataset.Name != "users" {
		t.Errorf("ExportRequestedMsg dataset = %q, want users", req.Dataset.Name)
	}
	if m.ExportMenuActive() {
		t.Error("menu opened in the table list before the App answered the request")
	}

	// The App answers by opening the menu for that dataset.
	m = m.OpenExportMenu(req.Dataset)
	if !m.ExportMenuActive() {
		t.Fatal("export menu not active after OpenExportMenu")
	}
	v := style.Plain(m.View())
	for _, want := range []string{"CSV", "Excel", "cancel"} {
		if !strings.Contains(v, want) {
			t.Errorf("export menu view missing %q:\n%s", want, v)
		}
	}
	if got := lipgloss.Height(m.View()); got != heightBefore {
		t.Errorf("pane height with menu = %d lines, want unchanged %d", got, heightBefore)
	}
	if !m.BlocksGlobalKeys() {
		t.Error("BlocksGlobalKeys must be true while the export menu is open")
	}

	m, _ = pressEsc(m)
	if m.ExportMenuActive() {
		t.Error("esc must close the export menu")
	}
	if v := style.Plain(m.View()); strings.Contains(v, "CSV") {
		t.Errorf("export bar still shown after esc:\n%s", v)
	}
}

// TestTableListExport_NoExporterStatus proves choosing a format with no
// exporter wired reports that instead of starting an export.
func TestTableListExport_NoExporterStatus(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
	})
	m = m.OpenExportMenu(dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable})

	m, _ = m.Update(pressKey('c'))
	if got := m.StatusLine(); got != "No exporter available" {
		t.Errorf("StatusLine after c with no exporter = %q, want %q", got, "No exporter available")
	}
	if m.ExportMenuActive() {
		t.Error("menu must close when no exporter is available")
	}
}

// TestTableListExport_GroupRootIsNoop proves x on a group root, where no
// dataset is selected, requests nothing.
func TestTableListExport_GroupRootIsNoop(t *testing.T) {
	m := loadedGroupedModel(t)
	if !m.FocusedGroup() {
		t.Fatal("test setup: cursor should start on a group root")
	}

	var cmd tea.Cmd
	m, cmd = pressExportKey(m)
	if cmd != nil {
		t.Errorf("x on a group root produced a command (%v), want nil", cmd())
	}
	if m.ExportMenuActive() {
		t.Error("x on a group root opened the export menu")
	}
	if got := m.StatusLine(); got != "" {
		t.Errorf("StatusLine after group-root x = %q, want empty", got)
	}
}

// TestTableListExport_XTypesInFilter proves x typed in the filter input is
// text, not the export key.
func TestTableListExport_XTypesInFilter(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
		{Name: "xray", Table: "xray", Kind: dataset.KindTable},
	})
	m, _ = pressSlash(m)
	m, _ = typeText(m, "x")

	v := style.Plain(m.View())
	if !strings.Contains(v, "/x") {
		t.Errorf("filter view missing typed x:\n%s", v)
	}
	if m.ExportMenuActive() {
		t.Error("x typed in the filter opened the export menu")
	}
}
