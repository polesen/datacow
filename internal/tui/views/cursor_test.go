package views_test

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

func pressKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// assertCursorPrefix checks a cursor against the frame it describes: the plain
// text up to the cursor column must end with want. Reading the rendered view
// keeps the assertion from becoming a second copy of the layout arithmetic.
func assertCursorPrefix(t *testing.T, view string, c *tea.Cursor, want string) {
	t.Helper()
	if c == nil {
		t.Fatalf("cursor is nil, want a cursor after %q", want)
	}
	lines := strings.Split(style.Plain(view), "\n")
	if c.Y < 0 || c.Y >= len(lines) {
		t.Fatalf("cursor row %d outside a %d-line view", c.Y, len(lines))
	}
	prefix, width := cellsBefore(lines[c.Y], c.X)
	if width != c.X {
		t.Fatalf("row has %d cells before column %d. Row:\n%s", width, c.X, lines[c.Y])
	}
	if !strings.HasSuffix(prefix, want) {
		t.Fatalf("prefix %q does not end with %q. Row:\n%s", prefix, want, lines[c.Y])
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

// inputCursorCases is keyed by the view model type that implements
// InputCursor. internal/architecture checks that every InputCursor method in
// the package has an entry here, so a new input model cannot ship without a
// cursor-position test.
var inputCursorCases = map[string]func(t *testing.T){
	"TableListModel": func(t *testing.T) {
		t.Run("filter bar", func(t *testing.T) {
			m := views.NewTableListModel(testTheme(), keys.Default(), nil, nil, nil, nil)
			m, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
			m, _ = m.Update(views.TablesLoadedMsg{{Name: "users", Table: "users", Kind: dataset.KindTable}})
			m, _ = m.Update(pressKey('/'))
			m, _ = m.Update(pressKey('a'))
			m, _ = m.Update(pressKey('l'))

			assertCursorPrefix(t, m.View(), m.InputCursor(), "/al")
		})

		t.Run("filter with a wide rune", func(t *testing.T) {
			m := views.NewTableListModel(testTheme(), keys.Default(), nil, nil, nil, nil)
			m, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
			m, _ = m.Update(views.TablesLoadedMsg{{Name: "users", Table: "users", Kind: dataset.KindTable}})
			m, _ = m.Update(pressKey('/'))
			m, _ = m.Update(pressKey('表'))

			// The helper also checks that the prefix's display width equals X, which
			// is where a rune-counted cursor would go wrong.
			assertCursorPrefix(t, m.View(), m.InputCursor(), "/表")
		})
	},
	"RowBrowserModel": func(t *testing.T) {
		t.Run("local search bar", func(t *testing.T) {
			m := newModel(dataset.Dataset{Name: "users", Table: "users"})
			m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
			m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
				[]db.Column{{Name: "id"}}, nil)))
			m, _ = m.Update(pressKey('/'))
			m, _ = m.Update(pressKey('a'))
			m, _ = m.Update(pressKey('b'))

			assertCursorPrefix(t, m.View(), m.InputCursor(), "/ab")
		})

		t.Run("page size bar", func(t *testing.T) {
			m := newModel(dataset.Dataset{Name: "users", Table: "users"})
			m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
			m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
				[]db.Column{{Name: "id"}}, nil)))
			m, _ = m.Update(pressKey('N'))

			assertCursorPrefix(t, m.View(), m.InputCursor(), "Page size: > 50")
		})

		t.Run("page size over a held search", func(t *testing.T) {
			m := newModel(dataset.Dataset{Name: "users", Table: "users"})
			m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
			m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
				[]db.Column{{Name: "id"}}, nil)))
			m, _ = m.Update(pressKey('/'))
			m, _ = m.Update(pressKey('a'))
			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m, _ = m.Update(pressKey('N'))

			if v := style.Plain(m.View()); !strings.Contains(v, "Page size: ") {
				t.Fatalf("page-size prompt hidden by the held search:\n%s", v)
			}
			assertCursorPrefix(t, m.View(), m.InputCursor(), "Page size: > 50")

			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
			if v := style.Plain(m.View()); !strings.Contains(v, `search: "a"`) {
				t.Fatalf("closing the page-size prompt lost the search:\n%s", v)
			}
			if c := m.InputCursor(); c != nil {
				t.Fatalf("cursor = %+v after closing the prompt, want nil", c)
			}
		})

		t.Run("filter modal column field", func(t *testing.T) {
			m := newModel(dataset.Dataset{Name: "users", Table: "users"})
			m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
				[]db.Column{{Name: "id"}, {Name: "name"}}, nil)))
			m, _ = m.Update(pressKey('f'))
			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m, _ = m.Update(pressKey('i'))
			m, _ = m.Update(pressKey('d'))

			if v := style.Plain(m.View()); strings.Contains(v, "> >") {
				t.Fatalf("filter modal renders a double prompt:\n%s", v)
			}
			assertCursorPrefix(t, m.View(), m.InputCursor(), "▸ id")
		})

		t.Run("filter modal value field", func(t *testing.T) {
			m := newModel(dataset.Dataset{Name: "users", Table: "users"})
			m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
				[]db.Column{{Name: "id"}, {Name: "name"}}, nil)))
			m, _ = m.Update(pressKey('f'))
			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			for _, r := range "name" {
				m, _ = m.Update(pressKey(r))
			}
			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // operator
			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // value
			for _, r := range "alice" {
				m, _ = m.Update(pressKey(r))
			}

			assertCursorPrefix(t, m.View(), m.InputCursor(), "alice")
		})

		t.Run("save perspective", func(t *testing.T) {
			m := newModel(dataset.Dataset{Name: "users", Table: "users", Kind: dataset.KindTable})
			m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
			m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
				[]db.Column{{Name: "id"}}, nil)))
			m, _ = m.Update(pressKey('P'))
			m, _ = m.Update(pressKey('a'))
			m, _ = m.Update(pressKey('b'))

			assertCursorPrefix(t, m.View(), m.InputCursor(), "Name: > ab")
		})
	},
	"FilterModalModel": func(t *testing.T) {
		m := views.NewFilterModal(testTheme(), dataset.Dataset{Name: "users"},
			[]db.Column{{Name: "id", Type: "integer"}, {Name: "name", Type: "text"}}, nil, nil).
			SetSize(100, 30)
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		for _, r := range "name" {
			m, _ = m.Update(pressKey(r))
		}
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		for _, r := range "alice" {
			m, _ = m.Update(pressKey(r))
		}

		assertCursorPrefix(t, m.View(), m.InputCursor(), "alice")
	},
	"LocalSearchState": func(t *testing.T) {
		// LocalSearchState is constructed only by RowBrowserModel; drive its
		// bottom-bar cursor through the model that owns it.
		m := newModel(dataset.Dataset{Name: "users", Table: "users"})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 0,
			[]db.Column{{Name: "id"}}, nil)))
		m, _ = m.Update(pressKey('/'))
		m, _ = m.Update(pressKey('a'))
		m, _ = m.Update(pressKey('b'))

		assertCursorPrefix(t, m.View(), m.InputCursor(), "/ab")
	},
	"RefByPickerModel": func(t *testing.T) {
		m := views.NewRefByPickerModel(testTheme(), makePickerEntries(),
			"customers", "id", "42")
		m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m, _ = m.Focus()

		assertCursorPrefix(t, m.View(), m.InputCursor(), "> ")
	},
	"SavePerspectiveModel": func(t *testing.T) {
		m := views.NewSavePerspectiveModel(testTheme())
		m, _ = m.Focus()
		m, _ = m.Update(pressKey('a'))
		m, _ = m.Update(pressKey('b'))

		assertCursorPrefix(t, m.View(), m.InputCursor(), "Name: > ab")
	},
	"CellViewerModel": func(t *testing.T) {
		m := views.NewCellViewerModel(testTheme(), keys.Default(), views.OpenCellViewerMsg{
			TableName:  "users",
			ColumnName: "name",
			Raw:        []byte("hello"),
		})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
		m, _ = m.Update(pressKey('s'))

		assertCursorPrefix(t, m.View(), m.InputCursor(), "Save as: users-name.txt")
	},
	"DatabasePickerModel": func(t *testing.T) {
		m := views.NewDatabasePickerModel(testTheme(), []views.TableGroup{
			{Name: "shop", Count: 2}, {Name: "blog", Count: 1},
		}, "", 3)
		m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m, _ = m.Focus()

		assertCursorPrefix(t, m.View(), m.InputCursor(), "│> ")
	},
	"GotoModel": func(t *testing.T) {
		m := views.NewGotoModel(testTheme(), makeTestCache(), nil)
		m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m, _ = m.Focus()

		assertCursorPrefix(t, m.View(), m.InputCursor(), "│> ")
	},
	"SQLEditorModel": func(t *testing.T) {
		m := views.NewSQLEditorModel(testTheme(), dataset.Dataset{
			Name: "active_users",
			Kind: dataset.KindDataset,
			SQL:  "SELECT 1",
		}, nil, "")
		m = m.SetSize(80, 30)

		assertCursorPrefix(t, m.View(), m.InputCursor(), "SELECT 1")
	},
	"PasswordPromptModel": func(t *testing.T) {
		m := views.NewPasswordPrompt(testTheme(), "prod", 80, 20)
		m, _ = m.Focus()
		m, _ = m.Update(pressKey('s'))

		assertCursorPrefix(t, m.View(), m.InputCursor(), "> *")
	},
	"ServerInfoModel": func(t *testing.T) {
		m := loadedServerInfoModel(t, db.ServerInfo{
			Variant: "PostgreSQL",
			Version: "16.4",
			Settings: []db.ServerSetting{
				{Name: "max_connections", Value: "100", Scope: db.SettingScopeServer},
			},
		}, 80, 24)
		m, _ = m.Update(pressKey('/'))
		m, _ = m.Update(pressKey('m'))
		m, _ = m.Update(pressKey('a'))

		assertCursorPrefix(t, m.View(), m.InputCursor(), "/ma")
	},
	"VariablesPromptModel": func(t *testing.T) {
		m := views.NewVariablesPromptModel(testTheme(),
			[]dataset.Variable{{Name: "plan"}}, 80, 20)
		m, _ = m.Focus()
		for _, r := range "paid" {
			m, _ = m.Update(pressKey(r))
		}

		assertCursorPrefix(t, m.View(), m.InputCursor(), "> paid")
	},
}

func TestInputCursor(t *testing.T) {
	names := make([]string, 0, len(inputCursorCases))
	for name := range inputCursorCases {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		t.Run(name, inputCursorCases[name])
	}
}

func TestInputCursorNilWithoutInput(t *testing.T) {
	m := newModel(dataset.Dataset{Name: "users", Table: "users"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	if c := m.InputCursor(); c != nil {
		t.Fatalf("row browser cursor = %+v, want nil", c)
	}

	tl := views.NewTableListModel(testTheme(), keys.Default(), nil, nil, nil, nil)
	tl, _ = tl.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if c := tl.InputCursor(); c != nil {
		t.Fatalf("table list cursor = %+v, want nil", c)
	}
}
