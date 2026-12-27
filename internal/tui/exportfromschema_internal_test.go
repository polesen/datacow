package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

// deliverExportRequest presses x in the tables pane and feeds the resulting
// ExportRequestedMsg back into the App, as Bubble Tea would.
func deliverExportRequest(t *testing.T, a *App) {
	t.Helper()
	_, cmd := a.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	msgs := runAppCmd(t, cmd)
	for _, msg := range msgs {
		if _, ok := msg.(views.ExportRequestedMsg); ok {
			_, _ = a.Update(msg)
			return
		}
	}
	t.Fatalf("x produced no ExportRequestedMsg (messages: %v)", msgs)
}

// TestAC_ExportFromSchemaOpensMenuWithoutRowBrowser proves x on a plain
// table in the schema browser opens the export menu in pane 1 and keeps
// the row browser closed.
func TestAC_ExportFromSchemaOpensMenuWithoutRowBrowser(t *testing.T) {
	a := appWithDatasets(t, []dataset.Dataset{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
	})

	deliverExportRequest(t, a)

	if a.screen != screenSplit {
		t.Fatalf("screen = %v, want screenSplit", a.screen)
	}
	if a.focus != focusTables {
		t.Fatalf("focus = %v, want focusTables", a.focus)
	}
	if a.rowBrowserReady {
		t.Fatal("row browser must stay closed when exporting from the schema browser")
	}
	if !a.tableList.ExportMenuActive() {
		t.Fatal("export menu must be open in the tables pane")
	}
	v := style.Plain(a.View().Content)
	for _, want := range []string{"CSV", "Excel", "cancel"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen missing %q:\n%s", want, v)
		}
	}
}

// TestAC_ExportFromSchemaOnlyRefused proves x in schema-only mode shows the
// schema-only status and opens no menu.
func TestAC_ExportFromSchemaOnlyRefused(t *testing.T) {
	a := New(Config{Version: "test", SchemaOnly: true}, &stubClient{}, nil)
	a.width, a.height = 120, 40
	a.screen = screenSplit
	a.focus = focusTables
	a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg([]dataset.Dataset{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
	}))
	a.pushNormalSizes()

	deliverExportRequest(t, a)

	if a.statusMsg != db.ErrSchemaOnly.Error() {
		t.Errorf("statusMsg = %q, want %q", a.statusMsg, db.ErrSchemaOnly.Error())
	}
	if a.tableList.ExportMenuActive() {
		t.Error("export menu must not open in schema-only mode")
	}
	if a.screen != screenSplit || a.rowBrowserReady {
		t.Errorf("screen=%v rowBrowserReady=%v, want split with no row browser", a.screen, a.rowBrowserReady)
	}
	v := style.Plain(a.View().Content)
	if strings.Contains(v, "CSV") {
		t.Errorf("screen shows an export menu in schema-only mode:\n%s", v)
	}
}

// variablesExportApp builds an App over a SQL dataset with one unbound
// variable, then presses x on it so the variables prompt is open for the
// export.
func variablesExportApp(t *testing.T) *App {
	t.Helper()
	dsCfg := config.DatasetConfig{
		Name:      "by_plan",
		SQL:       "SELECT name FROM organizations WHERE plan = :plan",
		Variables: []config.VariableConfig{{Name: "plan"}},
	}
	a := variablesApp(t, &stubClient{}, dsCfg)
	a.pushNormalSizes()
	deliverExportRequest(t, a)
	if a.screen != screenVariables {
		t.Fatalf("screen = %v, want screenVariables after x on a variable dataset", a.screen)
	}
	if !a.pendingExport {
		t.Fatal("pendingExport must be set while the prompt is open for an export")
	}
	return a
}

// TestAC_ExportFromSchemaVariablesPrompt proves x on a SQL dataset with
// variables collects them first, then opens the export menu in the tables
// pane instead of the row browser.
func TestAC_ExportFromSchemaVariablesPrompt(t *testing.T) {
	a := variablesExportApp(t)
	if a.rowBrowserReady {
		t.Fatal("row browser must not open before variables are collected")
	}

	for _, r := range "paid" {
		_, _ = a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if a.screen != screenSplit {
		t.Fatalf("screen = %v, want screenSplit after submitting variables", a.screen)
	}
	if a.focus != focusTables {
		t.Fatalf("focus = %v, want focusTables after submitting variables", a.focus)
	}
	if a.rowBrowserReady {
		t.Fatal("row browser must stay closed after variables for an export submit")
	}
	if a.pendingExport {
		t.Error("pendingExport must clear after the prompt submits")
	}
	if !a.tableList.ExportMenuActive() {
		t.Fatal("export menu must open in the tables pane after variables submit")
	}
	v := style.Plain(a.View().Content)
	for _, want := range []string{"CSV", "cancel"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen missing %q after variables submit:\n%s", want, v)
		}
	}
}

// TestAC_ExportFromSchemaVariablesCancel proves cancelling the variables
// prompt for an export clears the pending export and opens no menu.
func TestAC_ExportFromSchemaVariablesCancel(t *testing.T) {
	a := variablesExportApp(t)

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	if a.screen != screenSplit || a.focus != focusTables {
		t.Fatalf("screen=%v focus=%v, want split with tables focused after cancel", a.screen, a.focus)
	}
	if a.pendingExport {
		t.Error("pendingExport must clear when the prompt is cancelled")
	}
	if a.tableList.ExportMenuActive() {
		t.Error("export menu must not open when the prompt is cancelled")
	}
	if a.rowBrowserReady {
		t.Fatal("row browser must stay closed when the prompt is cancelled")
	}
}
