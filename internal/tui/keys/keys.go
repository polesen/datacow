package keys

import "charm.land/bubbles/v2/key"

// Map holds every keybinding used by the TUI. All key handling must go
// through this map — never hardcode key checks in view or model code.
type Map struct {
	Quit            key.Binding
	Help            key.Binding
	QueryFilter     key.Binding
	LocalSearch     key.Binding
	TableListFilter key.Binding
	DatabaseScope   key.Binding
	TableListSort   key.Binding
	QuickFilterCell key.Binding
	Sort            key.Binding
	Export          key.Binding
	QueryLog        key.Binding
	QueryLogShowAll key.Binding
	Maximize        key.Binding
	SwitchFocus     key.Binding
	SwitchFocusBack key.Binding
	Pane1           key.Binding
	Pane2           key.Binding
	Pane3           key.Binding
	Up              key.Binding
	Down            key.Binding
	Left            key.Binding
	Right           key.Binding
	Enter           key.Binding
	Back            key.Binding
	NextPage        key.Binding
	PrevPage        key.Binding
	FirstPage       key.Binding
	LastPage        key.Binding
	PageSize        key.Binding
	ViewCell        key.Binding
	Goto            key.Binding
	Refresh         key.Binding
	RefreshView     key.Binding
	TableInfo       key.Binding
	ServerInfo      key.Binding
	DrillFwd        key.Binding
	DrillReverse    key.Binding
	ColumnPicker    key.Binding
	SavePerspective key.Binding
	SortManager     key.Binding
	EditSQL         key.Binding
}

// Scope names the part of the screen that is asking for key hints. The footer
// and the help overlay both read the same declaration, so they cannot disagree.
type Scope int

const (
	ScopeTables Scope = iota
	ScopeRowBrowser
	ScopeSQL
	ScopeTableInfo
	ScopeServerInfo
	ScopeQueryLog
	ScopeGoto
	ScopeCellViewer
	ScopeSQLEditor
	ScopeDatasourcePicker
	ScopeModal
	ScopePassword
	ScopeError
	ScopeHelp
)

// AllScopes lets a test walk every footer.
func AllScopes() []Scope {
	return []Scope{
		ScopeTables, ScopeRowBrowser, ScopeSQL, ScopeTableInfo, ScopeServerInfo, ScopeQueryLog,
		ScopeGoto, ScopeCellViewer, ScopeSQLEditor, ScopeDatasourcePicker,
		ScopeModal, ScopePassword, ScopeError, ScopeHelp,
	}
}

// Footer returns the hints shown for a scope, most important first. The footer
// keeps only the leading few, so order is priority: what you would miss first
// on a narrow terminal goes last.
func (m Map) Footer(s Scope) []key.Binding {
	switch s {
	case ScopeTables:
		return []key.Binding{m.Enter, m.TableListFilter, m.DatabaseScope, m.TableListSort, m.TableInfo, m.ServerInfo, m.Export, m.Up, m.Down, m.FirstPage, m.LastPage, m.SwitchFocus}
	case ScopeRowBrowser:
		return []key.Binding{m.QueryFilter, m.Sort, m.Export, m.Up, m.Down, m.Left, m.Right, m.ColumnPicker, m.DrillReverse, m.SavePerspective, m.LocalSearch, m.PrevPage, m.NextPage, m.RefreshView}
	case ScopeSQL:
		return []key.Binding{m.Up, m.Down, m.SwitchFocus}
	case ScopeTableInfo:
		return []key.Binding{m.Back}
	case ScopeServerInfo:
		return []key.Binding{m.Up, m.Down, m.LocalSearch, m.ServerInfo, m.Back}
	case ScopeQueryLog:
		return []key.Binding{m.Up, m.Down, m.QueryLogShowAll, m.QueryLog, m.Back}
	case ScopeGoto:
		return []key.Binding{m.Up, m.Down, m.Enter, m.Back}
	case ScopeCellViewer:
		return []key.Binding{m.Up, m.Down, m.Back}
	case ScopeSQLEditor:
		return []key.Binding{m.Back}
	case ScopeDatasourcePicker:
		return []key.Binding{m.Up, m.Down, m.Enter}
	case ScopeModal:
		return []key.Binding{m.Back}
	case ScopePassword:
		return []key.Binding{m.Enter, m.Back}
	case ScopeHelp:
		return []key.Binding{m.Back}
	}
	return nil
}

// Group is one titled block of the full help reference.
type Group struct {
	Title    string
	Bindings []key.Binding
}

// Groups returns the complete reference. Every binding in Map appears exactly
// once; TestGroupsCoverEveryBinding enforces it.
func (m Map) Groups() []Group {
	return []Group{
		{"Navigation", []key.Binding{
			m.Up, m.Down, m.Left, m.Right, m.Enter, m.Back,
			m.PrevPage, m.NextPage, m.FirstPage, m.LastPage, m.PageSize,
		}},
		{"Query Filter", []key.Binding{m.QueryFilter, m.LocalSearch, m.QuickFilterCell}},
		{"Table List", []key.Binding{m.TableListFilter, m.DatabaseScope, m.TableListSort}},
		{"Data", []key.Binding{
			m.Sort, m.SortManager, m.Export, m.ViewCell, m.ColumnPicker, m.SavePerspective,
		}},
		{"Dataset", []key.Binding{m.DrillFwd, m.DrillReverse, m.EditSQL}},
		{"Layout", []key.Binding{
			m.SwitchFocus, m.SwitchFocusBack, m.Pane1, m.Pane2, m.Pane3, m.Maximize, m.Goto,
		}},
		{"System", []key.Binding{
			m.QueryLog, m.QueryLogShowAll, m.Refresh, m.RefreshView, m.TableInfo, m.ServerInfo, m.Help, m.Quit,
		}},
	}
}

// Default returns the default keybindings.
func Default() Map {
	return Map{
		Quit: key.NewBinding(
			key.WithKeys("q", "Q", "ctrl+c"),
			key.WithHelp("q", "quit"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
		QueryFilter: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", "query filter"),
		),
		LocalSearch: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "local search"),
		),
		TableListFilter: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "filter tables"),
		),
		DatabaseScope: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "database scope"),
		),
		TableListSort: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "sort by size"),
		),
		QuickFilterCell: key.NewBinding(
			key.WithKeys("="),
			key.WithHelp("=", "quick filter cell"),
		),
		Sort: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "sort"),
		),
		Export: key.NewBinding(
			key.WithKeys("x"),
			key.WithHelp("x", "export"),
		),
		QueryLog: key.NewBinding(
			key.WithKeys("L"),
			key.WithHelp("L", "query log"),
		),
		QueryLogShowAll: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "show all"),
		),
		Maximize: key.NewBinding(
			key.WithKeys("z"),
			key.WithHelp("z", "maximize"),
		),
		SwitchFocus: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "next pane"),
		),
		SwitchFocusBack: key.NewBinding(
			key.WithKeys("shift+tab"),
			key.WithHelp("shift+tab", "prev pane"),
		),
		Pane1: key.NewBinding(
			key.WithKeys("1"),
			key.WithHelp("1", "tables"),
		),
		Pane2: key.NewBinding(
			key.WithKeys("2"),
			key.WithHelp("2", "browser"),
		),
		Pane3: key.NewBinding(
			key.WithKeys("3"),
			key.WithHelp("3", "sql"),
		),
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑/k", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓/j", "down"),
		),
		Left: key.NewBinding(
			key.WithKeys("left", "h"),
			key.WithHelp("←/h", "left"),
		),
		Right: key.NewBinding(
			key.WithKeys("right", "l"),
			key.WithHelp("→/l", "right"),
		),
		Enter: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("↵", "select"),
		),
		Back: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "back"),
		),
		NextPage: key.NewBinding(
			key.WithKeys(".", "pgdown"),
			key.WithHelp(".", "next page"),
		),
		PrevPage: key.NewBinding(
			key.WithKeys(",", "pgup"),
			key.WithHelp(",", "prev page"),
		),
		FirstPage: key.NewBinding(
			key.WithKeys("g", "home"),
			key.WithHelp("g/home", "first row"),
		),
		LastPage: key.NewBinding(
			key.WithKeys("G", "end"),
			key.WithHelp("G/end", "last row"),
		),
		PageSize: key.NewBinding(
			key.WithKeys("N"),
			key.WithHelp("N", "page size"),
		),
		SavePerspective: key.NewBinding(
			key.WithKeys("P"),
			key.WithHelp("P", "save perspective"),
		),
		ViewCell: key.NewBinding(
			key.WithKeys("v"),
			key.WithHelp("v", "view cell"),
		),
		Goto: key.NewBinding(
			key.WithKeys("ctrl+p"),
			key.WithHelp("ctrl+p", "goto"),
		),
		Refresh: key.NewBinding(
			key.WithKeys("ctrl+r"),
			key.WithHelp("ctrl+r", "refresh schema"),
		),
		RefreshView: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "refresh view"),
		),
		TableInfo: key.NewBinding(
			key.WithKeys("i"),
			key.WithHelp("i", "table info"),
		),
		ServerInfo: key.NewBinding(
			key.WithKeys("I"),
			key.WithHelp("I", "server info"),
		),
		DrillFwd: key.NewBinding(
			key.WithKeys(">"),
			key.WithHelp(">", "drill forward"),
		),
		DrillReverse: key.NewBinding(
			key.WithKeys("<"),
			key.WithHelp("<", "referenced by"),
		),
		ColumnPicker: key.NewBinding(
			key.WithKeys("C"),
			key.WithHelp("C", "columns"),
		),
		SortManager: key.NewBinding(
			key.WithKeys("S"),
			key.WithHelp("S", "sort manager"),
		),
		EditSQL: key.NewBinding(
			key.WithKeys("E"),
			key.WithHelp("E", "edit SQL"),
		),
	}
}

// FullHelp satisfies bubbles/help's KeyMap interface. The overlay reads Groups
// instead, which carries the section titles.
func (m Map) FullHelp() [][]key.Binding {
	groups := m.Groups()
	out := make([][]key.Binding, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.Bindings)
	}
	return out
}

// ShortHelp satisfies bubbles/help's KeyMap interface.
func (m Map) ShortHelp() []key.Binding {
	return []key.Binding{m.Help, m.Quit}
}
