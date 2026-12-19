package views_test

// Acceptance tests for refreshing the row browser view in place.

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

// RV01: pressing r keeps the old page, filters, pills, and held search visible
// behind a spinner, then swaps in the new result with a duration line.
func TestAC_RV01_RefreshViewKeepsViewAndShowsDuration(t *testing.T) {
	stub := &queryStub{
		columns: []db.Column{{Name: "id"}, {Name: "name"}},
		rows: []map[string]any{
			{"id": int64(1), "name": "Bobby"},
			{"id": int64(2), "name": "Carol"},
		},
	}
	m := newStubRowBrowser(perspectiveStubDataset(), stub)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// Real initial load through the model's command, so the activity line has a
	// measured duration.
	m = feedMessages(m, runCmd(t, m.Init()))
	if m.IsLoading() {
		t.Fatal("initial load did not finish")
	}
	initial := style.Plain(m.View())
	if !strings.Contains(initial, "Bobby") || !strings.Contains(initial, "query took ") {
		t.Fatalf("initial load should show rows and duration, got:\n%s", initial)
	}

	m = holdSearch(m, "ob")
	stub.rows = []map[string]any{
		{"id": int64(3), "name": "Robert"},
		{"id": int64(4), "name": "Carol"},
	}

	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	loadingView := style.Plain(m.View())
	for _, want := range []string{"Bobby", "querying…", "name = 'Alice'", "id ↓", `search: "ob"`} {
		if !strings.Contains(loadingView, want) {
			t.Errorf("view while refreshing must contain %q, got:\n%s", want, loadingView)
		}
	}
	if strings.Contains(loadingView, "query took ") {
		t.Errorf("view while refreshing must replace the old duration, got:\n%s", loadingView)
	}

	m = feedMessages(m, runCmd(t, cmd))
	if m.Page() != 1 {
		t.Errorf("refresh must stay on page 1, got page %d", m.Page())
	}
	refreshed := style.Plain(m.View())
	if !strings.Contains(refreshed, "Robert") || !strings.Contains(refreshed, "query took ") {
		t.Errorf("view after refresh must show new rows and duration, got:\n%s", refreshed)
	}
	if strings.Contains(refreshed, "Bobby") || strings.Contains(refreshed, "Carol") {
		t.Errorf("view after refresh must show the new result under the held search, got:\n%s", refreshed)
	}
	for _, want := range []string{"name = 'Alice'", "id ↓", `search: "ob"`} {
		if !strings.Contains(refreshed, want) {
			t.Errorf("view after refresh must keep %q, got:\n%s", want, refreshed)
		}
	}
}

// RV02: a failed refresh keeps the previous rows visible and shows the error
// in the activity line instead of blanking the table.
func TestAC_RV02_RefreshViewErrorKeepsOldRows(t *testing.T) {
	stub := &queryStub{
		columns: []db.Column{{Name: "id"}, {Name: "name"}},
		rows: []map[string]any{
			{"id": int64(1), "name": "Alice"},
			{"id": int64(2), "name": "Bob"},
		},
	}
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newStubRowBrowser(ds, stub)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = feedMessages(m, runCmd(t, m.Init()))
	if !strings.Contains(style.Plain(m.View()), "Alice") {
		t.Fatal("setup: initial load did not show rows")
	}

	stub.queryErr = errors.New("connection lost")
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = feedMessages(m, runCmd(t, cmd))

	v := style.Plain(m.View())
	for _, want := range []string{"Alice", "Bob", "Error:", "connection lost"} {
		if !strings.Contains(v, want) {
			t.Errorf("view after failed refresh must contain %q, got:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Loading...") {
		t.Errorf("failed refresh must not blank the table, got:\n%s", v)
	}
}

// RV03: r is bound as "refresh view" and appears in the help reference and the
// row browser footer.
func TestAC_RV03_RefreshViewBindingAndHelp(t *testing.T) {
	k := keys.Default()
	if got := k.RefreshView.Keys(); len(got) != 1 || got[0] != "r" {
		t.Errorf("RefreshView keys = %v, want [r]", got)
	}
	if got := k.RefreshView.Help().Desc; got != "refresh view" {
		t.Errorf("RefreshView help = %q, want %q", got, "refresh view")
	}
	h := views.NewHelpOverlayView(testTheme(), k)
	h.SetSize(120, 40)
	if !strings.Contains(style.Plain(h.View()), "refresh view") {
		t.Error("help overlay must list refresh view")
	}
	inFooter := false
	for _, b := range k.Footer(keys.ScopeRowBrowser) {
		if b.Help().Desc == "refresh view" {
			inFooter = true
			break
		}
	}
	if !inFooter {
		t.Error("row browser footer must include refresh view")
	}
}
