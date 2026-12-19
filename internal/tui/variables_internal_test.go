package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/views"
)

// stubClient is a minimal db.Client for driving the app without a database.
type stubClient struct {
	tables  []db.TableEntry
	queries []string
}

func (s *stubClient) Ping(context.Context) error { return nil }
func (s *stubClient) ListTables(context.Context) ([]db.TableEntry, error) {
	return s.tables, nil
}
func (s *stubClient) Describe(context.Context, string) ([]db.Column, error) { return nil, nil }
func (s *stubClient) ForeignKeys(context.Context, string) ([]db.ForeignKey, error) {
	return nil, nil
}
func (s *stubClient) Indexes(context.Context, string) ([]db.Index, error) { return nil, nil }
func (s *stubClient) PrimaryKeyColumns(context.Context, string) ([]string, error) {
	return nil, nil
}

func (s *stubClient) Query(_ context.Context, sql string, _ ...any) ([]map[string]any, error) {
	s.queries = append(s.queries, sql)
	return nil, nil
}
func (s *stubClient) Placeholder(int) string { return "?" }
func (s *stubClient) Dialect() db.Dialect    { return db.DialectSQLite }
func (s *stubClient) Close() error           { return nil }

// TestAC_VariablesPromptGatesDatasetOpen proves that opening a SQL dataset with
// an unbound variable shows the variable prompt before any query runs, and that
// submitting the prompt opens the row browser with the collected values.
func TestAC_VariablesPromptGatesDatasetOpen(t *testing.T) {
	client := &stubClient{}
	dsCfg := config.DatasetConfig{
		Name:      "by_plan",
		SQL:       "SELECT name FROM organizations WHERE plan = :plan",
		Variables: []config.VariableConfig{{Name: "plan"}},
	}
	a := New(Config{Version: "test", ConfigDatasets: []config.DatasetConfig{dsCfg}}, client, nil)
	a.width, a.height = 120, 40
	a.screen = screenSplit
	a.focus = focusTables

	// Populate the table list through the resolver, so the config dataset's
	// VariableConfig values flow through variablesFromConfig.
	resolver := dataset.NewResolver(client, a.cfg.ConfigDatasets, "")
	datasets, err := resolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg(datasets))

	// Enter on the dataset must open the variable prompt, not the row browser.
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if a.screen != screenVariables {
		t.Fatalf("screen = %v, want screenVariables", a.screen)
	}
	if a.rowBrowserReady {
		t.Fatal("row browser must not open before variables are collected")
	}
	if len(client.queries) != 0 {
		t.Fatalf("no query may run before the prompt; got %d", len(client.queries))
	}
	if a.pendingDataset.Name != "by_plan" {
		t.Fatalf("pendingDataset = %+v, want by_plan", a.pendingDataset)
	}

	// Fill the value and submit.
	for _, r := range "paid" {
		_, _ = a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if a.screen != screenSplit {
		t.Fatalf("screen = %v, want screenSplit after submit", a.screen)
	}
	if !a.rowBrowserReady {
		t.Fatal("row browser must open after the prompt submits")
	}
	if got := a.rowBrowser.DatasetName(); got != "by_plan" {
		t.Fatalf("row browser dataset = %q, want by_plan", got)
	}
}

// variablesApp builds an App whose table list holds the resolved config dataset
// (name "q"), ready to receive Enter on the dataset row.
func variablesApp(t *testing.T, client db.Client, dsCfg config.DatasetConfig) *App {
	t.Helper()
	a := New(Config{Version: "test", ConfigDatasets: []config.DatasetConfig{dsCfg}}, client, nil)
	a.width, a.height = 120, 40
	a.screen = screenSplit
	a.focus = focusTables

	resolver := dataset.NewResolver(client, a.cfg.ConfigDatasets, "")
	datasets, err := resolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg(datasets))
	return a
}

// TestAC_VariablesPromptShowsPrefilledDefault proves a declared default still
// opens the prompt prefilled, and Enter accepts the default with its declared
// type.
func TestAC_VariablesPromptShowsPrefilledDefault(t *testing.T) {
	dsCfg := config.DatasetConfig{
		Name:      "q",
		SQL:       "SELECT name FROM organizations WHERE year = :year",
		Variables: []config.VariableConfig{{Name: "year", Default: 2026}},
	}
	a := variablesApp(t, &stubClient{}, dsCfg)

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.screen != screenVariables {
		t.Fatalf("screen = %v, want screenVariables even with a default", a.screen)
	}
	if got := a.variablesPrompt.Values()["year"]; got != 2026 {
		t.Fatalf("prefilled year = %#v, want int 2026", got)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.screen != screenSplit || !a.rowBrowserReady {
		t.Fatalf("screen=%v ready=%v, want split row browser after accepting", a.screen, a.rowBrowserReady)
	}
}

// TestAC_VariablesPromptOverridesDefault proves editing a prefilled default
// replaces it with the edited value.
func TestAC_VariablesPromptOverridesDefault(t *testing.T) {
	dsCfg := config.DatasetConfig{
		Name:      "q",
		SQL:       "SELECT name FROM organizations WHERE year = :year",
		Variables: []config.VariableConfig{{Name: "year", Default: 2026}},
	}
	a := variablesApp(t, &stubClient{}, dsCfg)

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.screen != screenVariables {
		t.Fatalf("screen = %v, want screenVariables", a.screen)
	}
	for range len("2026") {
		_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	for _, r := range "2025" {
		_, _ = a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := a.variablesPrompt.Values()["year"]; got != "2025" {
		t.Fatalf("edited year = %#v, want \"2025\"", got)
	}
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.screen != screenSplit || !a.rowBrowserReady {
		t.Fatalf("screen=%v ready=%v, want split row browser after overriding", a.screen, a.rowBrowserReady)
	}
}

// TestAC_VariablesPromptEscReturnsToTableList proves Esc closes the prompt and
// returns focus to the table list without opening the row browser.
func TestAC_VariablesPromptEscReturnsToTableList(t *testing.T) {
	client := &stubClient{}
	dsCfg := config.DatasetConfig{
		Name:      "by_plan",
		SQL:       "SELECT name FROM organizations WHERE plan = :plan",
		Variables: []config.VariableConfig{{Name: "plan"}},
	}
	a := New(Config{Version: "test", ConfigDatasets: []config.DatasetConfig{dsCfg}}, client, nil)
	a.width, a.height = 120, 40
	a.screen = screenSplit
	a.focus = focusTables

	resolver := dataset.NewResolver(client, a.cfg.ConfigDatasets, "")
	datasets, err := resolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg(datasets))

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.screen != screenVariables {
		t.Fatalf("screen = %v, want screenVariables", a.screen)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	if a.screen != screenSplit {
		t.Fatalf("screen = %v, want screenSplit after Esc", a.screen)
	}
	if a.focus != focusTables {
		t.Fatalf("focus = %v, want focusTables after Esc", a.focus)
	}
	if a.rowBrowserReady {
		t.Fatal("row browser must not open when the prompt is cancelled")
	}
}
