package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

// assertAppCursorPrefix checks the composed frame: the cursor the App hands the
// terminal must sit on the screen row and column its own text ends at. This
// covers the panel and header offsets without restating their arithmetic.
func assertAppCursorPrefix(t *testing.T, a *App, want string) {
	t.Helper()
	v := a.View()
	if v.Cursor == nil {
		t.Fatalf("cursor is nil, want a cursor after %q", want)
	}
	lines := strings.Split(style.Plain(v.Content), "\n")
	if v.Cursor.Y < 0 || v.Cursor.Y >= len(lines) {
		t.Fatalf("cursor row %d outside a %d-line frame", v.Cursor.Y, len(lines))
	}
	prefix, width := cellsBefore(lines[v.Cursor.Y], v.Cursor.X)
	if width != v.Cursor.X {
		t.Fatalf("row has %d cells before column %d. Row:\n%s", width, v.Cursor.X, lines[v.Cursor.Y])
	}
	if !strings.HasSuffix(prefix, want) {
		t.Fatalf("prefix %q does not end with %q. Row:\n%s", prefix, want, lines[v.Cursor.Y])
	}
}

// cellsBefore returns the text a cursor at column x sits after. Columns are
// display cells, so a wide rune advances two.
func cellsBefore(line string, x int) (string, int) {
	var b strings.Builder
	width := 0
	for _, r := range line {
		rw := lipgloss.Width(string(r))
		if width+rw > x {
			break
		}
		b.WriteRune(r)
		width += rw
	}
	return b.String(), width
}

func TestScreenCursorOffsets(t *testing.T) {
	newApp := func() *App {
		return &App{
			theme:  style.New(true),
			keys:   keys.Default(),
			width:  120,
			height: 40,
			screen: screenSplit,
		}
	}

	t.Run("split tables bottom bar", func(t *testing.T) {
		a := newApp()
		a.focus = focusTables
		a.tableList = views.NewTableListModel(a.theme, a.keys, nil, nil, nil, nil)
		a.tableList, _ = a.tableList.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
		a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg{{Name: "users", Kind: dataset.KindTable}})
		a.tableList, _ = a.tableList.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
		a.tableList, _ = a.tableList.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
		a.tableList, _ = a.tableList.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})

		assertAppCursorPrefix(t, a, "/al")
	})

	t.Run("split row browser bottom bar", func(t *testing.T) {
		a := newApp()
		a.focus = focusRowBrowser
		a.rowBrowser = views.NewRowBrowserModel(a.theme, a.keys, nil, nil,
			dataset.Dataset{Name: "users", Table: "users"}, nil, nil)
		a.rowBrowser, _ = a.rowBrowser.Update(tea.WindowSizeMsg{Width: a.rightInnerW(), Height: a.modelH()})
		a.rowBrowser, _ = a.rowBrowser.Update(views.RowsLoadedMsg(&dataset.QueryResult{Columns: []db.Column{{Name: "id"}}, Page: 1, PageSize: 50}))
		a.rowBrowser, _ = a.rowBrowser.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
		a.rowBrowserReady = true

		assertAppCursorPrefix(t, a, "Page size: > 50")
	})

	t.Run("maximized row browser", func(t *testing.T) {
		a := newApp()
		a.focus = focusRowBrowser
		a.maximized = true
		a.rowBrowser = views.NewRowBrowserModel(a.theme, a.keys, nil, nil,
			dataset.Dataset{Name: "users", Table: "users"}, nil, nil)
		a.rowBrowser, _ = a.rowBrowser.Update(tea.WindowSizeMsg{Width: a.maximizedPanelInnerW(), Height: a.maximizedPanelH()})
		a.rowBrowser, _ = a.rowBrowser.Update(views.RowsLoadedMsg(&dataset.QueryResult{Columns: []db.Column{{Name: "id"}}, Page: 1, PageSize: 50}))
		a.rowBrowser, _ = a.rowBrowser.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
		a.rowBrowserReady = true

		assertAppCursorPrefix(t, a, "Page size: > 50")
	})

	t.Run("full-content overlay", func(t *testing.T) {
		a := newApp()
		a.screen = screenCellViewer
		a.cellViewer = views.NewCellViewerModel(a.theme, a.keys, views.OpenCellViewerMsg{
			TableName:  "users",
			ColumnName: "name",
			Raw:        []byte("hello"),
		})
		a.cellViewer, _ = a.cellViewer.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
		a.cellViewer, _ = a.cellViewer.Update(tea.KeyPressMsg{Code: 's', Text: "s"})

		assertAppCursorPrefix(t, a, "Save as: users-name.txt")
	})

	t.Run("password prompt", func(t *testing.T) {
		a := newApp()
		a.screen = screenPassword
		a.pwPrompt = views.NewPasswordPrompt(a.theme, "prod", a.width, a.contentHeight())
		a.pwPrompt, _ = a.pwPrompt.Focus()

		assertAppCursorPrefix(t, a, "> ")
	})

	t.Run("variables prompt", func(t *testing.T) {
		a := newApp()
		a.screen = screenVariables
		a.variablesPrompt = views.NewVariablesPromptModel(a.theme,
			[]dataset.Variable{{Name: "plan", Default: "free"}}, a.width, a.contentHeight())
		a.variablesPrompt, _ = a.variablesPrompt.Focus()
		for _, r := range "paid" {
			a.variablesPrompt, _ = a.variablesPrompt.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}

		assertAppCursorPrefix(t, a, "> freepaid")
	})
}
