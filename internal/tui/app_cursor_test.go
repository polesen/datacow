package tui

import (
	"slices"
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

// allScreens lists every screen constant in app.go. TestScreenCursorOffsets
// walks it, so a new screen has no cursor case until this list and
// screenCursorCases both name it; TestEveryScreenIsRegistered in
// internal/architecture keeps this list equal to the const block.
var allScreens = []screen{
	screenDatasourcePicker,
	screenSplit,
	screenQueryLog,
	screenCellViewer,
	screenError,
	screenGoto,
	screenHelp,
	screenTableInfo,
	screenServerInfo,
	screenSQLEditor,
	screenPassword,
	screenVariables,
	screenDatabasePicker,
}

// screenCursorCase drives one screen into its focused state and either names
// the text the composed terminal cursor must follow or marks the screen
// cursorless.
type screenCursorCase struct {
	name    string
	setup   func(t *testing.T, a *App)
	wantNil bool
	want    string
}

// screenCursorCases must have at least one case for every screen in
// allScreens. A cursorless screen is written out so leaving it out cannot pass
// by silence.
var screenCursorCases = map[screen][]screenCursorCase{
	screenDatasourcePicker: {{
		name:    "datasource picker has no cursor",
		wantNil: true,
		setup: func(t *testing.T, a *App) {
			a.datasourcePicker = views.NewDatasourceListModel(a.theme, a.keys, nil)
			a.datasourcePicker, _ = a.datasourcePicker.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
		},
	}},
	screenSplit: {
		{
			name: "split tables bottom bar",
			setup: func(t *testing.T, a *App) {
				a.focus = focusTables
				a.tableList = views.NewTableListModel(a.theme, a.keys, nil, nil, nil, nil)
				a.tableList, _ = a.tableList.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
				a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg{{Name: "users", Kind: dataset.KindTable}})
				a.tableList, _ = a.tableList.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
				a.tableList, _ = a.tableList.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
				a.tableList, _ = a.tableList.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
			},
			want: "/al",
		},
		{
			name: "split row browser bottom bar",
			setup: func(t *testing.T, a *App) {
				a.focus = focusRowBrowser
				a.rowBrowser = views.NewRowBrowserModel(a.theme, a.keys, nil, nil,
					dataset.Dataset{Name: "users", Table: "users"}, nil, nil)
				a.rowBrowser, _ = a.rowBrowser.Update(tea.WindowSizeMsg{Width: a.rightInnerW(), Height: a.modelH()})
				a.rowBrowser, _ = a.rowBrowser.Update(views.RowsLoadedMsg(&dataset.QueryResult{Columns: []db.Column{{Name: "id"}}, Page: 1, PageSize: 50}))
				a.rowBrowser, _ = a.rowBrowser.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
				a.rowBrowserReady = true
			},
			want: "Page size: > 50",
		},
		{
			name: "maximized row browser",
			setup: func(t *testing.T, a *App) {
				a.focus = focusRowBrowser
				a.maximized = true
				a.rowBrowser = views.NewRowBrowserModel(a.theme, a.keys, nil, nil,
					dataset.Dataset{Name: "users", Table: "users"}, nil, nil)
				a.rowBrowser, _ = a.rowBrowser.Update(tea.WindowSizeMsg{Width: a.maximizedPanelInnerW(), Height: a.maximizedPanelH()})
				a.rowBrowser, _ = a.rowBrowser.Update(views.RowsLoadedMsg(&dataset.QueryResult{Columns: []db.Column{{Name: "id"}}, Page: 1, PageSize: 50}))
				a.rowBrowser, _ = a.rowBrowser.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
				a.rowBrowserReady = true
			},
			want: "Page size: > 50",
		},
	},
	screenQueryLog: {{
		name:    "query log has no cursor",
		wantNil: true,
		setup: func(t *testing.T, a *App) {
			a.queryLogView = views.NewQueryLogView(a.theme, a.keys, db.NewQueryLog())
			a.queryLogView, _ = a.queryLogView.Update(tea.WindowSizeMsg{Width: a.width - 1, Height: a.contentHeight()})
		},
	}},
	screenCellViewer: {{
		name: "cell viewer save prompt",
		setup: func(t *testing.T, a *App) {
			a.cellViewer = views.NewCellViewerModel(a.theme, a.keys, views.OpenCellViewerMsg{
				TableName:  "users",
				ColumnName: "name",
				Raw:        []byte("hello"),
			})
			a.cellViewer, _ = a.cellViewer.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
			a.cellViewer, _ = a.cellViewer.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		},
		want: "Save as: users-name.txt",
	}},
	screenError: {{
		name:    "error screen has no cursor",
		wantNil: true,
	}},
	screenGoto: {{
		name: "goto dialog",
		setup: func(t *testing.T, a *App) {
			a.gotoModel = views.NewGotoModel(a.theme, nil, nil)
			a.gotoModel, _ = a.gotoModel.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
			a.gotoModel, _ = a.gotoModel.Focus()
		},
		want: "│> ",
	}},
	screenHelp: {{
		name:    "help overlay has no cursor",
		wantNil: true,
		setup: func(t *testing.T, a *App) {
			a.helpView = views.NewHelpOverlayView(a.theme, a.keys)
			a.helpView.SetSize(a.width, a.contentHeight())
		},
	}},
	screenTableInfo: {{
		name:    "table info has no cursor",
		wantNil: true,
		setup: func(t *testing.T, a *App) {
			a.tableInfoModel = views.NewTableInfoModel(a.theme)
			a.tableInfoModel.SetSize(a.width, a.contentHeight())
		},
	}},
	screenServerInfo: {
		{
			name:    "server info has no cursor",
			wantNil: true,
			setup: func(t *testing.T, a *App) {
				a.serverInfoModel = views.NewServerInfoModel(a.theme, a.keys)
				a.serverInfoModel.SetSize(a.width, a.contentHeight())
			},
		},
		{
			name: "server info filter bar",
			setup: func(t *testing.T, a *App) {
				a.serverInfoModel = views.NewServerInfoModel(a.theme, a.keys)
				a.serverInfoModel.SetSize(a.width, a.contentHeight())
				loadCmd := a.serverInfoModel.Load(&serverInfoAppStub{
					stubClient: &stubClient{},
					info: db.ServerInfo{
						Variant: "PostgreSQL",
						Version: "16.4",
						Settings: []db.ServerSetting{
							{Name: "max_connections", Value: "100", Scope: db.SettingScopeServer},
						},
					},
				})
				a.serverInfoModel, _ = a.serverInfoModel.Update(loadCmd())
				a.serverInfoModel, _ = a.serverInfoModel.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
				a.serverInfoModel, _ = a.serverInfoModel.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
				a.serverInfoModel, _ = a.serverInfoModel.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
			},
			want: "/ma",
		},
	},
	screenSQLEditor: {{
		name: "SQL editor",
		setup: func(t *testing.T, a *App) {
			a.sqlEditor = views.NewSQLEditorModel(a.theme, dataset.Dataset{
				Name: "q",
				Kind: dataset.KindDataset,
				SQL:  "SELECT 1",
			}, nil, "")
			a.sqlEditor = a.sqlEditor.SetSize(a.width, a.contentHeight())
		},
		want: "SELECT 1",
	}},
	screenPassword: {{
		name: "password prompt",
		setup: func(t *testing.T, a *App) {
			a.pwPrompt = views.NewPasswordPrompt(a.theme, "prod", a.width, a.contentHeight())
			a.pwPrompt, _ = a.pwPrompt.Focus()
		},
		want: "> ",
	}},
	screenDatabasePicker: {{
		name: "database picker dialog",
		setup: func(t *testing.T, a *App) {
			a.databasePicker = views.NewDatabasePickerModel(a.theme, []views.TableGroup{
				{Name: "shop", Count: 2}, {Name: "blog", Count: 1},
			}, "", 3)
			a.databasePicker, _ = a.databasePicker.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
			a.databasePicker, _ = a.databasePicker.Focus()
		},
		want: "│> ",
	}},
	screenVariables: {{
		name: "variables prompt",
		setup: func(t *testing.T, a *App) {
			a.variablesPrompt = views.NewVariablesPromptModel(a.theme,
				[]dataset.Variable{{Name: "plan", Default: "free"}}, a.width, a.contentHeight())
			a.variablesPrompt, _ = a.variablesPrompt.Focus()
			for _, r := range "paid" {
				a.variablesPrompt, _ = a.variablesPrompt.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		},
		want: "> freepaid",
	}},
}

func newCursorApp() *App {
	return &App{
		theme:  style.New(true),
		keys:   keys.Default(),
		width:  120,
		height: 40,
		screen: screenSplit,
	}
}

func TestScreenCursorOffsets(t *testing.T) {
	for _, s := range allScreens {
		cases, ok := screenCursorCases[s]
		if !ok || len(cases) == 0 {
			t.Errorf("screen %d has no cursor case; add one to screenCursorCases in app_cursor_test.go", s)
			continue
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				a := newCursorApp()
				a.screen = s
				if c.setup != nil {
					c.setup(t, a)
				}
				if c.wantNil {
					v := a.View()
					if v.Cursor != nil {
						t.Fatalf("cursor = %+v, want nil for a cursorless screen", v.Cursor)
					}
					if strings.TrimSpace(style.Plain(v.Content)) == "" {
						t.Fatal("cursorless screen rendered empty content")
					}
					return
				}
				assertAppCursorPrefix(t, a, c.want)
			})
		}
	}
	for s := range screenCursorCases {
		if !slices.Contains(allScreens, s) {
			t.Errorf("screenCursorCases has cases for screen %d, which is not in allScreens", s)
		}
	}
}
