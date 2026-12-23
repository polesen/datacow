package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func runAppCmd(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, runAppCmd(t, c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func groupedTestApp(t *testing.T) *App {
	t.Helper()
	return appWithDatasets(t, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "shop.products", Table: "shop.products", Kind: dataset.KindTable},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
		{Name: "blog.comments", Table: "blog.comments", Kind: dataset.KindTable},
	})
}

func appWithDatasets(t *testing.T, datasets []dataset.Dataset) *App {
	t.Helper()
	a := newCursorApp()
	a.screen = screenSplit
	a.focus = focusTables
	a.tableList = views.NewTableListModel(a.theme, a.keys, nil, nil, nil, nil)
	a.tableList, _ = a.tableList.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
	a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg(datasets))
	return a
}

func sendKeys(t *testing.T, a *App, keys string) tea.Cmd {
	t.Helper()
	var cmd tea.Cmd
	for _, r := range keys {
		_, cmd = a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return cmd
}

func TestApp_DatabasePicker_OpensAndAppliesScope(t *testing.T) {
	a := groupedTestApp(t)

	sendKeys(t, a, "d")
	if a.screen != screenDatabasePicker {
		t.Fatalf("screen after d = %d, want the database picker", a.screen)
	}
	if v := style.Plain(a.View().Content); !strings.Contains(v, "Database") || !strings.Contains(v, "All databases/schemas") {
		t.Fatalf("picker view missing title or entries:\n%s", v)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenSplit {
		t.Fatalf("screen after Esc = %d, want split", a.screen)
	}
	if a.tableList.Scope() != "" {
		t.Fatalf("Esc must not apply a scope, got %q", a.tableList.Scope())
	}

	sendKeys(t, a, "d")
	sendKeys(t, a, "blog")
	_, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msgs := runAppCmd(t, cmd)
	if len(msgs) != 1 {
		t.Fatalf("Enter should emit one selection message, got %v", msgs)
	}
	for _, msg := range msgs {
		_, _ = a.Update(msg)
	}
	if a.screen != screenSplit {
		t.Fatalf("screen after selecting a scope = %d, want split", a.screen)
	}
	if a.tableList.Scope() != "blog" {
		t.Fatalf("scope after selecting blog = %q, want blog", a.tableList.Scope())
	}
	ds := a.tableList.SelectedDataset()
	if ds == nil || ds.Name != "blog.posts" {
		t.Fatalf("scoped cursor should land on blog.posts, got %+v", ds)
	}
	if v := style.Plain(a.View().Content); !strings.Contains(v, "db blog") {
		t.Fatalf("scoped view should show the scope banner:\n%s", v)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.tableList.Scope() != "" {
		t.Fatalf("Esc should clear the scope, got %q", a.tableList.Scope())
	}
	if a.screen != screenSplit {
		t.Fatalf("screen after clearing the scope = %d, want split", a.screen)
	}
}

func TestApp_DatabasePicker_OpensWithSingleQualifier(t *testing.T) {
	a := appWithDatasets(t, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "shop.products", Table: "shop.products", Kind: dataset.KindTable},
	})
	if a.tableList.HasGroups() {
		t.Fatal("pre-condition: one qualifier must not group the list")
	}

	sendKeys(t, a, "d")
	if a.screen != screenDatabasePicker {
		t.Fatalf("screen after d with one qualifier = %d, want the database picker", a.screen)
	}
	if v := style.Plain(a.View().Content); !strings.Contains(v, "shop") {
		t.Fatalf("picker view should list the only qualifier:\n%s", v)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenSplit {
		t.Fatalf("screen after Esc = %d, want split", a.screen)
	}
}
