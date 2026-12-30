package views

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/polesen/datacow/internal/core/schema"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

type ErrMsg struct{ Err error }

type TablesLoadedMsg []dataset.Dataset

// ExportRequestedMsg asks the App to export Dataset from the table list.
// The App owns the schema-only check and the query-variables prompt, so the
// table list only reports the selection.
type ExportRequestedMsg struct {
	Dataset dataset.Dataset
}

// TableGroup is one database or schema qualifier in the table list.
type TableGroup struct {
	Name  string
	Count int
}

// ExpansionLoadedMsg carries the columns + FKs for a dataset's expanded view.
// OrigPos, when set, is the dataset's original load index; the handler
// resolves it to the current index so a size-order toggle during the load
// cannot land the result on a different dataset. Nil means use Idx.
type ExpansionLoadedMsg struct {
	Idx     int
	OrigPos *int
	Cols    []db.Column
	FKs     []db.ForeignKey
	Err     error
}

// IndexesLoadedMsg carries the indexes for a dataset's expanded view.
// OrigPos means the same as in ExpansionLoadedMsg.
type IndexesLoadedMsg struct {
	Idx     int
	OrigPos *int
	Indexes []db.Index
	Err     error
}

type indexLoadState int

const (
	indexIdle indexLoadState = iota
	indexLoading
	indexLoaded
	indexError
)

type expansionLoadState int

const (
	expIdle expansionLoadState = iota
	expLoading
	expLoaded
	expError
)

// treeNode holds the per-dataset expand state and lazily-loaded introspection data.
type treeNode struct {
	expanded   bool
	expState   expansionLoadState
	expErr     error
	cols       []db.Column
	fks        []db.ForeignKey
	indexState indexLoadState
	indexErr   error
	indexes    []db.Index
}

// filterMatch tracks how a dataset matched the current filter query.
type filterMatch struct {
	byName bool // matched dataset name
	bySub  bool // matched a column, FK target, or index name from the schema cache
}

// filterFlashExpiredMsg is sent when the 400ms filter-bar flash timer expires.
type filterFlashExpiredMsg struct{}

// sizesLoadedMsg carries the catalog table sizes for sort-by-size ordering.
type sizesLoadedMsg struct {
	sizes map[string]int64
	err   error
}

type tableListSortMode int

const (
	sortByName tableListSortMode = iota
	sortBySize
)

type TableListModel struct {
	theme           *style.Theme
	datasets        []dataset.Dataset
	tree            []treeNode
	cursor          int
	scrollOffset    int // in visible-line space (not dataset-index space)
	spinner         spinner.Model
	loading         bool
	err             error
	keys            keys.Map
	width           int
	height          int
	resolver        *dataset.Resolver
	executor        *dataset.Executor
	client          db.Client
	schemaCache     *schema.Cache
	filterInputOpen bool
	filterQuery     string
	filterInput     textinput.Model
	filterFlashing  bool
	savedCursorName string // cursor name saved when filter first opened, restored on Esc
	scope           string // "" = all groups; non-empty shows only that qualifier
	groups          []TableGroup
	expandedGroups  map[string]bool
	groupCursor     string // non-empty when the cursor is on a group-root row
	columns         *ColumnRegistry
	export          exportSession
	statusMsg       string
	sortMode        tableListSortMode
	sizes           map[string]int64 // nil = not loaded; absent key = unknown size
	sizesLoading    bool
	origPos         []int // aligned with datasets: original load index of each entry
}

// NewTableListModel creates a TableListModel in the initial loading state.
// resolver, executor, client, and cache may be nil for testing.
func NewTableListModel(t *style.Theme, k keys.Map, resolver *dataset.Resolver, executor *dataset.Executor, client db.Client, cache *schema.Cache) TableListModel {
	ti := newInput()
	ti.Placeholder = "filter tables…"
	ti.Prompt = "/"
	ti.CharLimit = 100
	return TableListModel{
		theme:          t,
		spinner:        newSpinner(t),
		loading:        true,
		keys:           k,
		resolver:       resolver,
		executor:       executor,
		client:         client,
		schemaCache:    cache,
		filterInput:    ti,
		expandedGroups: map[string]bool{},
	}
}

// WithExport returns a copy wired for exporting from the table list. The
// exporter and column registry may be nil, matching the row browser.
func (m TableListModel) WithExport(exporter *export.Exporter, columns *ColumnRegistry) TableListModel {
	m.export = newExportSession(exporter)
	m.columns = columns
	return m
}

// OpenExportMenu opens the export format menu for ds in the table list,
// without opening the row browser. A perspective's preset filters, sort,
// and columns apply through dataset.ApplyPreset; a plain table or view
// also honours any column projection recorded in the registry.
func (m TableListModel) OpenExportMenu(ds dataset.Dataset) TableListModel {
	var cols []string
	if m.columns != nil {
		cols = m.columns.VisibleColumns(ds.Name)
	}
	opts := dataset.QueryOptions{Columns: cols}
	dataset.ApplyPreset(&opts, ds, nil, nil, cols)
	m.export = m.export.Open(ds, opts)
	m.statusMsg = ""
	return m
}

func (m TableListModel) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.loadTablesCmd())
}

func (m TableListModel) loadTablesCmd() tea.Cmd {
	if m.resolver == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		datasets, err := m.resolver.Resolve(ctx)
		if err != nil {
			return ErrMsg{err}
		}
		return TablesLoadedMsg(datasets)
	}
}

// origPosFor returns a pointer to the original load index of the dataset
// currently at idx, or nil when the position is not known yet.
func (m TableListModel) origPosFor(idx int) *int {
	if idx < 0 || idx >= len(m.origPos) {
		return nil
	}
	orig := m.origPos[idx]
	return &orig
}

// resolveLoadedIndex maps a load result to the dataset index it belongs to
// now. A result carrying OrigPos follows its dataset across a reorder; a
// result without one falls back to its dispatch-time Idx.
func (m TableListModel) resolveLoadedIndex(idx int, origPos *int) (int, bool) {
	if origPos == nil {
		return idx, idx >= 0 && idx < len(m.tree)
	}
	for i, orig := range m.origPos {
		if orig == *origPos && i < len(m.tree) {
			return i, true
		}
	}
	return 0, false
}

func (m TableListModel) loadExpansionCmd(idx int, ds dataset.Dataset) tea.Cmd {
	if m.client == nil {
		return nil
	}
	origPos := m.origPosFor(idx)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cols, err := m.client.Describe(ctx, ds.Table)
		if err != nil {
			return ExpansionLoadedMsg{Idx: idx, OrigPos: origPos, Err: err}
		}
		fks, err := m.client.ForeignKeys(ctx, ds.Table)
		if err != nil {
			return ExpansionLoadedMsg{Idx: idx, OrigPos: origPos, Cols: cols, Err: err}
		}
		return ExpansionLoadedMsg{Idx: idx, OrigPos: origPos, Cols: cols, FKs: fks}
	}
}

func (m TableListModel) loadIndexesCmd(idx int, ds dataset.Dataset) tea.Cmd {
	if m.client == nil {
		return nil
	}
	origPos := m.origPosFor(idx)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		idxs, err := m.client.Indexes(ctx, ds.Table)
		if err != nil {
			return IndexesLoadedMsg{Idx: idx, OrigPos: origPos, Err: err}
		}
		return IndexesLoadedMsg{Idx: idx, OrigPos: origPos, Indexes: idxs}
	}
}

func (m TableListModel) loadSizesCmd() tea.Cmd {
	if m.client == nil {
		return nil
	}
	provider, ok := m.client.(db.TableSizesProvider)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sizes, err := provider.TableSizes(ctx)
		return sizesLoadedMsg{sizes: sizes, err: err}
	}
}

// toggleSortBySize switches between the original (name) order and size
// order, largest first. Toggling to size fires one catalog load when sizes
// are not cached yet; the banner shows the pending intent while loading,
// and a failed load reverts to name order with a status message.
func (m TableListModel) toggleSortBySize() (TableListModel, tea.Cmd) {
	if m.sortMode == sortBySize {
		m.sortMode = sortByName
		m.sizesLoading = false
		return m.applyNameOrder(), nil
	}
	if m.sizes != nil {
		m.sortMode = sortBySize
		return m.applySizeOrder(), nil
	}
	if m.client == nil {
		m.statusMsg = "sizes not available for this database"
		return m, nil
	}
	if _, ok := m.client.(db.TableSizesProvider); !ok {
		m.statusMsg = "sizes not available for this database"
		return m, nil
	}
	m.sortMode = sortBySize
	m.sizesLoading = true
	return m, m.loadSizesCmd()
}

// sizeKey is the TableSizes map key for ds: its table when set, else its name.
func sizeKey(ds dataset.Dataset) string {
	if ds.Table != "" {
		return ds.Table
	}
	return ds.Name
}

// sizeFor returns the catalog size for ds. The second result is false when
// the size is unknown: sizes not loaded, a perspective or SQL dataset, or
// no entry for the dataset's table (views have no catalog size).
func (m TableListModel) sizeFor(ds dataset.Dataset) (int64, bool) {
	if m.sizes == nil {
		return 0, false
	}
	if ds.Kind != dataset.KindTable && ds.Kind != dataset.KindView {
		return 0, false
	}
	size, ok := m.sizes[sizeKey(ds)]
	return size, ok
}

// datasetPair carries one dataset with its tree node and original index
// through a reorder, so the three slices stay aligned.
type datasetPair struct {
	ds   dataset.Dataset
	node treeNode
	orig int
}

func (m TableListModel) datasetPairs() []datasetPair {
	pairs := make([]datasetPair, len(m.datasets))
	for i, ds := range m.datasets {
		orig := i
		if i < len(m.origPos) {
			orig = m.origPos[i]
		}
		var node treeNode
		if i < len(m.tree) {
			node = m.tree[i]
		}
		pairs[i] = datasetPair{ds: ds, node: node, orig: orig}
	}
	return pairs
}

// withPairs installs pairs as the new datasets/tree/origPos order. The cursor
// follows its dataset by original index (falling back to name) so toggling
// the order does not move the selection to a different dataset.
func (m TableListModel) withPairs(pairs []datasetPair) TableListModel {
	selOrig, hasSelOrig := -1, false
	selName := ""
	if m.cursor >= 0 && m.cursor < len(m.datasets) {
		selName = m.datasets[m.cursor].Name
		if m.cursor < len(m.origPos) {
			selOrig = m.origPos[m.cursor]
			hasSelOrig = true
		}
	}
	m.datasets = make([]dataset.Dataset, len(pairs))
	m.tree = make([]treeNode, len(pairs))
	m.origPos = make([]int, len(pairs))
	for i, p := range pairs {
		m.datasets[i] = p.ds
		m.tree[i] = p.node
		m.origPos[i] = p.orig
	}
	if selName != "" {
		found := -1
		if hasSelOrig {
			for i, p := range pairs {
				if p.orig == selOrig {
					found = i
					break
				}
			}
		}
		if found < 0 {
			for i, p := range pairs {
				if p.ds.Name == selName {
					found = i
					break
				}
			}
		}
		if found >= 0 {
			m.cursor = found
		}
	}
	return m.ensureCursorVisible()
}

// applyNameOrder restores the exact order the datasets were loaded in.
func (m TableListModel) applyNameOrder() TableListModel {
	pairs := m.datasetPairs()
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].orig < pairs[j].orig })
	return m.withPairs(pairs)
}

// applySizeOrder sorts non-perspective entries by known size descending
// (unknown sizes last, then name ascending, then original index), and
// re-inserts each perspective immediately after its parent table. A
// perspective whose parent is gone keeps its relative order at the end.
func (m TableListModel) applySizeOrder() TableListModel {
	pairs := m.datasetPairs()
	var rest, perspectives []datasetPair
	for _, p := range pairs {
		if p.ds.Kind == dataset.KindPerspective {
			perspectives = append(perspectives, p)
		} else {
			rest = append(rest, p)
		}
	}
	sort.SliceStable(perspectives, func(i, j int) bool { return perspectives[i].orig < perspectives[j].orig })
	sort.SliceStable(rest, func(i, j int) bool {
		a, b := rest[i], rest[j]
		aSize, aKnown := m.sizeFor(a.ds)
		bSize, bKnown := m.sizeFor(b.ds)
		if aKnown != bKnown {
			return aKnown
		}
		if aKnown && aSize != bSize {
			return aSize > bSize
		}
		if a.ds.Name != b.ds.Name {
			return a.ds.Name < b.ds.Name
		}
		return a.orig < b.orig
	})
	used := make([]bool, len(perspectives))
	out := make([]datasetPair, 0, len(pairs))
	for _, p := range rest {
		out = append(out, p)
		for k, per := range perspectives {
			if used[k] || per.ds.ParentTable == "" {
				continue
			}
			if per.ds.ParentTable == p.ds.Table || per.ds.ParentTable == p.ds.Name {
				out = append(out, per)
				used[k] = true
			}
		}
	}
	for k, per := range perspectives {
		if !used[k] {
			out = append(out, per)
		}
	}
	return m.withPairs(out)
}

func (m TableListModel) Update(msg tea.Msg) (TableListModel, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.filterInput.SetWidth(max(1, m.width-2)) // -2 for the "/" prompt
		m = m.ensureCursorVisible()
		return m, nil

	case spinner.TickMsg:
		if m.loading || m.anyLoading() || m.export.Exporting() {
			m.spinner, cmd = m.spinner.Update(msg)
		}
		return m, cmd

	case exportEvent:
		var status string
		m.export, status, cmd = m.export.HandleEvent(msg)
		if status != "" {
			m.statusMsg = status
		}
		return m, cmd

	case TablesLoadedMsg:
		m.datasets = []dataset.Dataset(msg)
		m.tree = make([]treeNode, len(m.datasets))
		m.origPos = make([]int, len(m.datasets))
		for i := range m.origPos {
			m.origPos[i] = i
		}
		m.loading = false
		m.groups = computeGroups(m.datasets)
		preserved := make(map[string]bool, len(m.groups))
		for _, g := range m.groups {
			if m.expandedGroups[g.Name] {
				preserved[g.Name] = true
			}
		}
		m.expandedGroups = preserved
		if m.scope != "" && m.groupIndex(m.scope) < 0 {
			m.scope = ""
		}
		if m.groupCursor != "" && m.groupIndex(m.groupCursor) < 0 {
			m.groupCursor = ""
		}
		if m.sortMode == sortBySize && m.sizes != nil {
			m = m.applySizeOrder()
			m.groups = computeGroups(m.datasets)
		}
		if m.filterQuery == "" && (m.HasGroups() || m.scope != "") {
			if rows := m.navigableRows(); len(rows) > 0 && m.currentRowIndex(rows) < 0 {
				m = m.applyRow(rows[0])
				m = m.ensureCursorVisible()
			}
		}
		return m, nil

	case sizesLoadedMsg:
		m.sizesLoading = false
		if msg.err != nil {
			if m.sortMode == sortBySize {
				m.sortMode = sortByName
				m.statusMsg = "sizes unavailable: " + msg.err.Error()
			}
			return m, nil
		}
		m.sizes = msg.sizes
		if m.sizes == nil {
			m.sizes = map[string]int64{}
		}
		if m.sortMode == sortBySize {
			m = m.applySizeOrder()
		}
		return m, nil

	case ExpansionLoadedMsg:
		idx, ok := m.resolveLoadedIndex(msg.Idx, msg.OrigPos)
		if !ok {
			return m, nil
		}
		n := &m.tree[idx]
		n.cols = msg.Cols
		n.fks = msg.FKs
		if msg.Err != nil {
			n.expState = expError
			n.expErr = msg.Err
		} else {
			n.expState = expLoaded
		}
		return m, nil

	case IndexesLoadedMsg:
		idx, ok := m.resolveLoadedIndex(msg.Idx, msg.OrigPos)
		if !ok {
			return m, nil
		}
		n := &m.tree[idx]
		n.indexes = msg.Indexes
		if msg.Err != nil {
			n.indexState = indexError
			n.indexErr = msg.Err
		} else {
			n.indexState = indexLoaded
		}
		return m, nil

	case ErrMsg:
		m.loading = false
		m.err = msg.Err
		return m, nil

	case filterFlashExpiredMsg:
		m.filterFlashing = false
		return m, nil

	case tea.KeyPressMsg:
		if m.loading || m.err != nil {
			return m, nil
		}

		// When filter input is open, intercept filter-specific keys and route the rest to textinput.
		if m.filterInputOpen {
			switch {
			case key.Matches(msg, m.keys.Back):
				m = m.clearFilter()
				return m, nil
			case msg.Code == tea.KeyEnter:
				m.filterInputOpen = false
				m.filterInput.Blur()
				if m.filterQuery != "" {
					m.filterFlashing = true
					return m, tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return filterFlashExpiredMsg{} })
				}
				return m, nil
			case msg.Code == tea.KeyUp:
				m = m.moveUp()
				return m, nil
			case msg.Code == tea.KeyDown:
				m = m.moveDown()
				return m, nil
			case msg.Code == tea.KeyHome:
				m = m.moveFirst()
				return m, nil
			case msg.Code == tea.KeyEnd:
				m = m.moveLast()
				return m, nil
			default:
				var inputCmd tea.Cmd
				m.filterInput, inputCmd = m.filterInput.Update(msg)
				newQuery := m.filterInput.Value()
				if newQuery != m.filterQuery {
					m.filterQuery = newQuery
					var filterCmd tea.Cmd
					m, filterCmd = m.applyFilter()
					return m, tea.Batch(inputCmd, filterCmd)
				}
				return m, inputCmd
			}
		}

		// Normal mode (input not open). An open export menu or a running
		// export owns the keys; the filter branch above keeps x typed in
		// the filter from reaching here.
		if m.export.MenuActive() {
			var status string
			m.export, cmd, status = m.export.HandleMenuKey(msg, m.spinner.Tick)
			if status != "" {
				m.statusMsg = status
			} else if m.export.Exporting() {
				m.statusMsg = ""
			}
			return m, cmd
		}
		if m.export.Exporting() {
			if msg.Code == tea.KeyEsc {
				m.export = m.export.Cancel()
				m.statusMsg = "Export cancelled"
			}
			return m, nil
		}

		// Ordinary keys clear a stale export status, as the App clears its
		// own on every key press. A done event is not a key, so the status
		// it sets survives until the next one.
		m.statusMsg = ""
		if len(m.datasets) == 0 {
			return m, nil
		}
		switch {
		case key.Matches(msg, m.keys.TableListFilter):
			if m.filterQuery == "" && m.groupCursor == "" && m.cursor >= 0 && m.cursor < len(m.datasets) {
				m.savedCursorName = m.datasets[m.cursor].Name
			}
			m.filterInput.SetValue(m.filterQuery)
			m.filterInput.CursorEnd()
			m.filterInputOpen = true
			cmd = m.filterInput.Focus()
			return m, cmd

		case key.Matches(msg, m.keys.Back):
			if m.filterQuery != "" {
				m = m.clearFilter()
				return m, nil
			}
			if m.scope != "" {
				m = m.SetScope("")
				return m, nil
			}
			// No filter or scope active — fall through; app.go handles remaining Esc cases.

		case key.Matches(msg, m.keys.Export):
			if ds := m.SelectedDataset(); ds != nil {
				selected := *ds
				return m, func() tea.Msg { return ExportRequestedMsg{Dataset: selected} }
			}

		case key.Matches(msg, m.keys.TableListSort):
			return m.toggleSortBySize()

		case key.Matches(msg, m.keys.Up):
			m = m.moveUp()

		case key.Matches(msg, m.keys.Down):
			m = m.moveDown()

		case key.Matches(msg, m.keys.FirstPage):
			m = m.moveFirst()

		case key.Matches(msg, m.keys.LastPage):
			m = m.moveLast()

		case key.Matches(msg, m.keys.Enter):
			if m.groupCursor != "" {
				if m.expandedGroups == nil {
					m.expandedGroups = map[string]bool{}
				}
				m.expandedGroups[m.groupCursor] = !m.expandedGroups[m.groupCursor]
				m = m.ensureCursorVisible()
			}

		case key.Matches(msg, m.keys.Right):
			if m.FocusedExpandable() && !m.FocusedExpanded() {
				return m.expandFocused()
			}

		case key.Matches(msg, m.keys.Left):
			m = m.collapseFocusedLeft()
		}
		return m, nil
	}

	return m, nil
}

// ---- Filter methods ----

// FilterActive reports whether a filter query is currently set (input open or held).
func (m TableListModel) FilterActive() bool { return m.filterQuery != "" }

// FilterInputActive reports whether the filter text input is currently focused.
func (m TableListModel) FilterInputActive() bool { return m.filterInputOpen }

// BlocksGlobalKeys reports whether the filter input or an active export
// should block global key shortcuts.
func (m TableListModel) BlocksGlobalKeys() bool {
	return m.filterInputOpen || m.export.Active()
}

// StatusLine is the transient table-list message shown in the app footer
// while this pane has focus: export progress while exporting, otherwise
// the last export outcome.
func (m TableListModel) StatusLine() string {
	if m.export.Exporting() {
		return m.export.ProgressText(m.spinner.View())
	}
	return m.statusMsg
}

// CancelExport cancels an in-progress export if one is running.
func (m TableListModel) CancelExport() {
	m.export.Cancel()
}

// ExportMenuActive reports whether the table-list export menu is open.
func (m TableListModel) ExportMenuActive() bool { return m.export.MenuActive() }

func (m TableListModel) InputCursor() *tea.Cursor {
	if m.width == 0 || !m.filterInputOpen {
		return nil
	}
	return OffsetCursor(m.filterInput.Cursor(), 1, m.height-1)
}

// FilterStatus returns a status bar string describing the active filter, or "".
func (m TableListModel) FilterStatus() string {
	if m.filterQuery == "" {
		return ""
	}
	matches := m.computeFilter()
	return fmt.Sprintf("filter: %q  %d/%d", m.filterQuery, len(matches), m.filterTotal())
}

// ClearFilter resets any held filter and closes the input. Safe to call from app.go.
func (m TableListModel) ClearFilter() TableListModel { return m.clearFilter() }

// OnFocusGained should be called whenever the tables pane gains keyboard focus.
// If a filter is held, it triggers a 400ms attention flash on the filter bar.
func (m TableListModel) OnFocusGained() (TableListModel, tea.Cmd) {
	if m.filterQuery != "" {
		m.filterFlashing = true
		return m, tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return filterFlashExpiredMsg{} })
	}
	return m, nil
}

// OnCacheReady re-applies the filter now that the schema cache has data.
// Should be called from app.go when schemaCacheReadyMsg arrives.
func (m TableListModel) OnCacheReady() (TableListModel, tea.Cmd) {
	if m.filterQuery == "" {
		return m, nil
	}
	return m.applyFilter()
}

// computeFilter returns the set of dataset indices that match the current filter query,
// along with how they matched. Returns nil when filterQuery is empty.
func (m TableListModel) computeFilter() map[int]filterMatch {
	if m.filterQuery == "" {
		return nil
	}
	q := strings.ToLower(m.filterQuery)

	var tableByName map[string]*schema.Table
	cacheReady := m.schemaCache != nil && m.schemaCache.Ready()
	if cacheReady {
		tables := m.schemaCache.Tables()
		tableByName = make(map[string]*schema.Table, len(tables))
		for i := range tables {
			tableByName[tables[i].Name] = &tables[i]
		}
	}

	// Build a name→index map for tables, so we can mark tables whose perspectives match.
	tableIdxByName := make(map[string]int, len(m.datasets))
	for i, ds := range m.datasets {
		if ds.Kind == dataset.KindTable || ds.Kind == dataset.KindView {
			tableIdxByName[ds.Name] = i
		}
	}

	result := make(map[int]filterMatch, len(m.datasets))
	for i, ds := range m.datasets {
		if m.scope != "" && m.qualifierOf(ds) != m.scope {
			continue
		}
		var fm filterMatch
		if strings.Contains(strings.ToLower(ds.Name), q) {
			fm.byName = true
		}
		// For perspectives: if the name matches, also mark the parent table as a name match.
		if ds.Kind == dataset.KindPerspective {
			if fm.byName {
				if parentIdx, ok := tableIdxByName[ds.ParentTable]; ok {
					pm := result[parentIdx]
					pm.byName = true
					result[parentIdx] = pm
				}
				// Perspective itself matches.
				result[i] = fm
			}
			continue
		}
		// YAML SQL datasets have no underlying table schema to inspect.
		if cacheReady && ds.Kind != dataset.KindDataset && ds.Table != "" {
			if t, ok := tableByName[ds.Table]; ok {
				for _, col := range t.Columns {
					if strings.Contains(strings.ToLower(col.Name), q) {
						fm.bySub = true
						break
					}
				}
				if !fm.bySub {
					for _, fk := range t.ForeignKeys {
						if strings.Contains(strings.ToLower(fk.ReferencedTable), q) {
							fm.bySub = true
							break
						}
					}
				}
				if !fm.bySub {
					for _, ix := range t.Indexes {
						if strings.Contains(strings.ToLower(ix.Name), q) {
							fm.bySub = true
							break
						}
					}
				}
			}
		}
		if fm.byName || fm.bySub {
			result[i] = fm
		}
	}
	return result
}

// applyFilter re-computes the filter and snaps the cursor if the current row is
// no longer visible. Sub-matched datasets are shown but not auto-expanded — the
// user expands them manually to see which sub-item caused the match.
func (m TableListModel) applyFilter() (TableListModel, tea.Cmd) {
	if m.filterQuery == "" {
		return m, nil
	}
	matches := m.computeFilter()
	m = m.snapCursorToFilter(matches)
	return m, nil
}

// snapCursorToFilter moves the cursor to the first visible dataset if the current one
// is no longer in the filtered set.
func (m TableListModel) snapCursorToFilter(matches map[int]filterMatch) TableListModel {
	if matches == nil {
		return m
	}
	if m.groupCursor == "" {
		if _, ok := matches[m.cursor]; ok {
			return m
		}
	}
	m.groupCursor = ""
	rows := m.navigableRows()
	if len(rows) == 0 {
		m.cursor = len(m.datasets) // past end — empty result
		return m
	}
	m = m.applyRow(rows[0])
	m = m.ensureCursorVisible()
	return m
}

// clearFilter resets all filter state and restores the saved cursor position.
func (m TableListModel) clearFilter() TableListModel {
	m.filterQuery = ""
	m.filterInputOpen = false
	m.filterInput.SetValue("")
	m.filterInput.Blur()
	if m.savedCursorName != "" {
		for i, ds := range m.datasets {
			if ds.Name == m.savedCursorName {
				m.cursor = i
				m.groupCursor = ""
				break
			}
		}
		m.savedCursorName = ""
	}
	if m.groupCursor == "" && m.scope == "" && m.HasGroups() &&
		m.cursor >= 0 && m.cursor < len(m.datasets) {
		if q := m.qualifierOf(m.datasets[m.cursor]); q != "" {
			m = m.expandGroup(q)
		}
	}
	m = m.ensureCursorVisible()
	return m
}

// rowRef is one cursor-navigable row. A non-empty group is a group-root row;
// idx is the dataset index for dataset rows.
type rowRef struct {
	group string
	idx   int
}

func computeGroups(datasets []dataset.Dataset) []TableGroup {
	var groups []TableGroup
	index := make(map[string]int)
	for _, ds := range datasets {
		if ds.Kind != dataset.KindTable && ds.Kind != dataset.KindView {
			continue
		}
		prefix, _, qualified := db.SplitQualifiedTable(ds.Name)
		if !qualified {
			continue
		}
		if i, ok := index[prefix]; ok {
			groups[i].Count++
		} else {
			index[prefix] = len(groups)
			groups = append(groups, TableGroup{Name: prefix, Count: 1})
		}
	}
	return groups
}

func qualifierInList(datasets []dataset.Dataset, ds dataset.Dataset) string {
	switch ds.Kind {
	case dataset.KindTable, dataset.KindView:
		if prefix, _, qualified := db.SplitQualifiedTable(ds.Name); qualified {
			return prefix
		}
	case dataset.KindPerspective:
		for _, d := range datasets {
			if (d.Kind == dataset.KindTable || d.Kind == dataset.KindView) &&
				(d.Table == ds.ParentTable || d.Name == ds.ParentTable) {
				return qualifierInList(datasets, d)
			}
		}
	}
	return ""
}

func (m TableListModel) qualifierOf(ds dataset.Dataset) string {
	return qualifierInList(m.datasets, ds)
}

func (m TableListModel) groupIndex(name string) int {
	for i, g := range m.groups {
		if g.Name == name {
			return i
		}
	}
	return -1
}

func (m TableListModel) groupCount(name string) int {
	if i := m.groupIndex(name); i >= 0 {
		return m.groups[i].Count
	}
	return 0
}

// groupSizes sums the known catalog sizes per group in one pass over the
// datasets. A group with no known member size is absent from the map.
func (m TableListModel) groupSizes() map[string]int64 {
	sizes := make(map[string]int64)
	for _, ds := range m.datasets {
		if q := m.qualifierOf(ds); q != "" {
			if size, ok := m.sizeFor(ds); ok {
				sizes[q] += size
			}
		}
	}
	return sizes
}

// groupSize returns the summed known size for the named group. The second
// result is false when no member has a known size.
func (m TableListModel) groupSize(name string) (int64, bool) {
	size, ok := m.groupSizes()[name]
	return size, ok
}

// orderedGroups returns the groups in display order: load order normally,
// or summed size descending in size order (unknown-size groups last, ties
// by name). The stored groups stay in load order; Groups() returns that
// order unchanged for lookup callers.
func (m TableListModel) orderedGroups() []TableGroup {
	groups := append([]TableGroup(nil), m.groups...)
	if m.sortMode != sortBySize || m.sizes == nil {
		return groups
	}
	sizes := m.groupSizes()
	sort.SliceStable(groups, func(i, j int) bool {
		aSize, aKnown := sizes[groups[i].Name]
		bSize, bKnown := sizes[groups[j].Name]
		if aKnown != bKnown {
			return aKnown
		}
		if aKnown && aSize != bSize {
			return aSize > bSize
		}
		return groups[i].Name < groups[j].Name
	})
	return groups
}

func (m TableListModel) expandGroup(name string) TableListModel {
	if m.expandedGroups == nil {
		m.expandedGroups = map[string]bool{}
	}
	m.expandedGroups[name] = true
	return m
}

func (m TableListModel) HasGroups() bool { return len(m.groups) >= 2 }

func (m TableListModel) Groups() []TableGroup {
	return append([]TableGroup(nil), m.groups...)
}

func (m TableListModel) Scope() string { return m.scope }

func (m TableListModel) FocusedGroup() bool { return m.groupCursor != "" }

func (m TableListModel) scopedCount() int {
	n := 0
	for _, ds := range m.datasets {
		if m.qualifierOf(ds) == m.scope {
			n++
		}
	}
	return n
}

func (m TableListModel) scopeTableCount() int {
	n := 0
	for _, ds := range m.datasets {
		if (ds.Kind == dataset.KindTable || ds.Kind == dataset.KindView) && m.qualifierOf(ds) == m.scope {
			n++
		}
	}
	return n
}

func (m TableListModel) filterTotal() int {
	if m.scope != "" {
		return m.scopedCount()
	}
	return len(m.datasets)
}

// SetScope scopes the list to one qualifier, or back to all when scope is "".
func (m TableListModel) SetScope(scope string) TableListModel {
	m.scope = scope
	m.groupCursor = ""
	if scope == "" && m.HasGroups() && m.cursor >= 0 && m.cursor < len(m.datasets) {
		if q := m.qualifierOf(m.datasets[m.cursor]); q != "" {
			m = m.expandGroup(q)
		}
	}
	rows := m.navigableRows()
	visible := false
	for _, r := range rows {
		if r.group == "" && r.idx == m.cursor {
			visible = true
			break
		}
	}
	if !visible {
		for _, r := range rows {
			if r.group == "" {
				m.cursor = r.idx
				break
			}
		}
	}
	m = m.ensureCursorVisible()
	return m
}

// navigableRows is the single source for cursor movement. Perspectives are
// only included when their parent table is expanded, except in filter mode
// where matching perspectives are navigable as today.
func (m TableListModel) navigableRows() []rowRef {
	if len(m.datasets) == 0 {
		return nil
	}
	if m.filterQuery != "" {
		matches := m.computeFilter()
		if m.scope != "" || !m.HasGroups() {
			var rows []rowRef
			for i := range m.datasets {
				if _, ok := matches[i]; ok {
					rows = append(rows, rowRef{idx: i})
				}
			}
			return rows
		}
		var rows []rowRef
		rows = append(rows, m.filteredRowsFor(matches, "")...)
		for _, g := range m.orderedGroups() {
			rows = append(rows, m.filteredRowsFor(matches, g.Name)...)
		}
		return rows
	}
	if m.scope != "" {
		var rows []rowRef
		for i, ds := range m.datasets {
			if m.qualifierOf(ds) != m.scope {
				continue
			}
			if ds.Kind == dataset.KindPerspective {
				parentIdx := m.findParentIdx(ds)
				if parentIdx >= 0 && parentIdx < len(m.tree) && m.tree[parentIdx].expanded {
					rows = append(rows, rowRef{idx: i})
				}
				continue
			}
			rows = append(rows, rowRef{idx: i})
		}
		return rows
	}
	if !m.HasGroups() {
		var rows []rowRef
		for i, ds := range m.datasets {
			if ds.Kind == dataset.KindPerspective {
				parentIdx := m.findParentIdx(ds)
				if parentIdx >= 0 && parentIdx < len(m.tree) && m.tree[parentIdx].expanded {
					rows = append(rows, rowRef{idx: i})
				}
				continue
			}
			rows = append(rows, rowRef{idx: i})
		}
		return rows
	}
	var rows []rowRef
	for i, ds := range m.datasets {
		if ds.Kind == dataset.KindPerspective || m.qualifierOf(ds) != "" {
			continue
		}
		rows = append(rows, rowRef{idx: i})
		if i < len(m.tree) && m.tree[i].expanded {
			for _, pIdx := range m.perspectiveIndicesFor(i) {
				rows = append(rows, rowRef{idx: pIdx})
			}
		}
	}
	for _, g := range m.orderedGroups() {
		rows = append(rows, rowRef{group: g.Name, idx: -1})
		if !m.expandedGroups[g.Name] {
			continue
		}
		for i, ds := range m.datasets {
			if ds.Kind == dataset.KindPerspective || m.qualifierOf(ds) != g.Name {
				continue
			}
			rows = append(rows, rowRef{idx: i})
			if i < len(m.tree) && m.tree[i].expanded {
				for _, pIdx := range m.perspectiveIndicesFor(i) {
					rows = append(rows, rowRef{idx: pIdx})
				}
			}
		}
	}
	return rows
}

func (m TableListModel) filteredRowsFor(matches map[int]filterMatch, qualifier string) []rowRef {
	var rows []rowRef
	for i, ds := range m.datasets {
		if ds.Kind == dataset.KindPerspective || m.qualifierOf(ds) != qualifier {
			continue
		}
		if _, ok := matches[i]; !ok {
			continue
		}
		rows = append(rows, rowRef{idx: i})
		for _, pIdx := range m.perspectiveIndicesFor(i) {
			if _, ok := matches[pIdx]; ok {
				rows = append(rows, rowRef{idx: pIdx})
			}
		}
	}
	return rows
}

func (m TableListModel) applyRow(r rowRef) TableListModel {
	if r.group != "" {
		m.groupCursor = r.group
		return m
	}
	m.groupCursor = ""
	m.cursor = r.idx
	return m
}

func (m TableListModel) currentRowIndex(rows []rowRef) int {
	for i, r := range rows {
		if m.groupCursor != "" {
			if r.group == m.groupCursor {
				return i
			}
		} else if r.group == "" && r.idx == m.cursor {
			return i
		}
	}
	return -1
}

func (m TableListModel) moveDown() TableListModel {
	rows := m.navigableRows()
	if len(rows) == 0 {
		return m
	}
	cur := m.currentRowIndex(rows)
	if cur < 0 {
		if m.groupCursor == "" && m.cursor >= len(m.datasets) {
			return m
		}
		m = m.applyRow(rows[0])
		return m.ensureCursorVisible()
	}
	if cur+1 < len(rows) {
		m = m.applyRow(rows[cur+1])
	}
	return m.ensureCursorVisible()
}

func (m TableListModel) moveUp() TableListModel {
	rows := m.navigableRows()
	if len(rows) == 0 {
		return m
	}
	cur := m.currentRowIndex(rows)
	if cur < 0 {
		m = m.applyRow(rows[len(rows)-1])
		return m.ensureCursorVisible()
	}
	if cur > 0 {
		m = m.applyRow(rows[cur-1])
	}
	return m.ensureCursorVisible()
}

func (m TableListModel) moveFirst() TableListModel {
	rows := m.navigableRows()
	if len(rows) == 0 {
		return m
	}
	m = m.applyRow(rows[0])
	return m.ensureCursorVisible()
}

func (m TableListModel) moveLast() TableListModel {
	rows := m.navigableRows()
	if len(rows) == 0 {
		return m
	}
	m = m.applyRow(rows[len(rows)-1])
	return m.ensureCursorVisible()
}

// findParentIdx returns the dataset index of the parent table for a KindPerspective dataset.
// Returns -1 if not found.
func (m TableListModel) findParentIdx(ds dataset.Dataset) int {
	for i, d := range m.datasets {
		if (d.Kind == dataset.KindTable || d.Kind == dataset.KindView) &&
			(d.Table == ds.ParentTable || d.Name == ds.ParentTable) {
			return i
		}
	}
	return -1
}

// perspectiveIndicesFor returns the dataset indices of all KindPerspective datasets
// whose ParentTable matches the table at parentIdx.
func (m TableListModel) perspectiveIndicesFor(parentIdx int) []int {
	if parentIdx < 0 || parentIdx >= len(m.datasets) {
		return nil
	}
	parent := m.datasets[parentIdx]
	var result []int
	for i, ds := range m.datasets {
		if ds.Kind == dataset.KindPerspective &&
			(ds.ParentTable == parent.Table || ds.ParentTable == parent.Name) {
			result = append(result, i)
		}
	}
	return result
}

// ---- Tree / expansion ----

// FocusedExpandable reports whether the currently-focused row can be expanded
// (i.e. is a KindTable or KindView — not SQL datasets or perspectives, which are leaves).
func (m TableListModel) FocusedExpandable() bool {
	if m.groupCursor != "" {
		return true
	}
	if m.cursor < 0 || m.cursor >= len(m.datasets) {
		return false
	}
	k := m.datasets[m.cursor].Kind
	return k != dataset.KindDataset && k != dataset.KindPerspective
}

func (m TableListModel) collapseFocusedLeft() TableListModel {
	if m.groupCursor != "" {
		if !m.expandedGroups[m.groupCursor] {
			return m
		}
		m.expandedGroups[m.groupCursor] = false
		return m.ensureCursorVisible()
	}
	if m.cursor < 0 || m.cursor >= len(m.datasets) {
		return m
	}
	ds := m.datasets[m.cursor]
	if ds.Kind == dataset.KindPerspective {
		parentIdx := m.findParentIdx(ds)
		if parentIdx < 0 {
			return m
		}
		if parentIdx < len(m.tree) {
			m.tree[parentIdx].expanded = false
		}
		m = m.applyRow(rowRef{idx: parentIdx})
		return m.ensureCursorVisible()
	}
	if m.cursor < len(m.tree) && m.tree[m.cursor].expanded {
		m.tree[m.cursor].expanded = false
		return m.ensureCursorVisible()
	}
	if m.filterQuery == "" && m.scope == "" && m.HasGroups() {
		if q := m.qualifierOf(ds); q != "" && m.expandedGroups[q] {
			m.expandedGroups[q] = false
			m = m.applyRow(rowRef{group: q, idx: -1})
			return m.ensureCursorVisible()
		}
	}
	return m
}

// FocusedExpanded reports whether the currently-focused row is expanded.
func (m TableListModel) FocusedExpanded() bool {
	if m.groupCursor != "" {
		return m.expandedGroups[m.groupCursor]
	}
	if m.cursor < 0 || m.cursor >= len(m.datasets) {
		return false
	}
	if m.datasets[m.cursor].Kind == dataset.KindPerspective {
		return false
	}
	if m.cursor >= len(m.tree) {
		return false
	}
	return m.tree[m.cursor].expanded
}

func (m TableListModel) expandFocused() (TableListModel, tea.Cmd) {
	if m.groupCursor != "" {
		m = m.expandGroup(m.groupCursor)
		m = m.ensureCursorVisible()
		return m, nil
	}
	if m.cursor < 0 || m.cursor >= len(m.datasets) || m.cursor >= len(m.tree) {
		return m, nil
	}
	idx := m.cursor
	n := &m.tree[idx]
	n.expanded = true
	ds := m.datasets[idx]
	var cmds []tea.Cmd
	if n.expState == expIdle {
		n.expState = expLoading
		if c := m.loadExpansionCmd(idx, ds); c != nil {
			cmds = append(cmds, c)
		}
	}
	// Views don't carry indexes in any meaningful way — skip the lookup.
	if ds.Kind == dataset.KindView {
		if n.indexState == indexIdle {
			n.indexState = indexLoaded
		}
	} else if n.indexState == indexIdle {
		n.indexState = indexLoading
		if c := m.loadIndexesCmd(idx, ds); c != nil {
			cmds = append(cmds, c)
		}
	}
	m = m.ensureCursorVisible()
	if len(cmds) == 0 {
		return m, nil
	}
	return m, tea.Batch(cmds...)
}

func (m TableListModel) anyLoading() bool {
	if m.sizesLoading {
		return true
	}
	for _, n := range m.tree {
		if n.expState == expLoading || n.indexState == indexLoading {
			return true
		}
	}
	return false
}

// ---- Dataset accessors ----

func (m TableListModel) SelectedDataset() *dataset.Dataset {
	if m.groupCursor != "" || len(m.datasets) == 0 || m.cursor < 0 || m.cursor >= len(m.datasets) {
		return nil
	}
	ds := m.datasets[m.cursor]
	return &ds
}

func (m TableListModel) IsLoading() bool   { return m.loading }
func (m TableListModel) DatasetCount() int { return len(m.datasets) }

// TableCount counts table and view datasets, the same basis as group counts.
func (m TableListModel) TableCount() int {
	n := 0
	for _, ds := range m.datasets {
		if ds.Kind == dataset.KindTable || ds.Kind == dataset.KindView {
			n++
		}
	}
	return n
}
func (m TableListModel) Cursor() int { return m.cursor }
func (m TableListModel) Err() error  { return m.err }

// Reload updates the resolver and re-fetches the dataset list.
// The App calls this after a perspective is saved so the new entry appears in the tree.
func (m TableListModel) Reload(resolver *dataset.Resolver) (TableListModel, tea.Cmd) {
	m.resolver = resolver
	m.loading = true
	return m, m.loadTablesCmd()
}

// SelectByName moves the cursor to the first dataset whose Name matches.
// Returns true if found. Used by the app after a goto selection.
func (m TableListModel) SelectByName(name string) (TableListModel, bool) {
	for i, ds := range m.datasets {
		if ds.Name == name {
			m.groupCursor = ""
			m.cursor = i
			q := m.qualifierOf(ds)
			if q != "" && m.HasGroups() {
				m = m.expandGroup(q)
			}
			if m.scope != "" && q != m.scope {
				m.scope = ""
			}
			m = m.ensureCursorVisible()
			return m, true
		}
	}
	return m, false
}

// ---- Line building ----

// visibleLine describes one rendered line in the list.
type visibleLine struct {
	datasetIdx  int
	isHeader    bool // true for the dataset header row
	sub         string
	placeholder bool // "no match" placeholder line
	group       string
	isGroup     bool
	expanded    bool // group-root lines only: resolved at build time
}

// buildLines flattens datasets + tree into a sequence of rendered lines.
// Perspectives (KindPerspective) appear as cursor-navigable header rows immediately
// after their parent's expand indicator, above the column/index sub-lines.
func (m TableListModel) buildLines() []visibleLine {
	if m.filterQuery != "" {
		return m.buildFilteredLines()
	}
	if m.scope != "" {
		return m.buildScopedLines()
	}
	if m.HasGroups() {
		return m.buildGroupedLines()
	}
	out := make([]visibleLine, 0, len(m.datasets))
	for i, ds := range m.datasets {
		// Perspectives are inserted by their parent's expansion logic; skip here.
		if ds.Kind == dataset.KindPerspective {
			continue
		}
		out = append(out, visibleLine{datasetIdx: i, isHeader: true})
		if i >= len(m.tree) || !m.tree[i].expanded {
			continue
		}
		// Add perspective sub-entries before column/FK sub-lines.
		for _, pIdx := range m.perspectiveIndicesFor(i) {
			out = append(out, visibleLine{datasetIdx: pIdx, isHeader: true})
		}
		for _, ln := range m.subLines(i, ds, "") {
			out = append(out, visibleLine{datasetIdx: i, sub: ln})
		}
	}
	return out
}

func (m TableListModel) buildScopedLines() []visibleLine {
	out := make([]visibleLine, 0, len(m.datasets))
	for i, ds := range m.datasets {
		if m.qualifierOf(ds) != m.scope || ds.Kind == dataset.KindPerspective {
			continue
		}
		out = append(out, visibleLine{datasetIdx: i, isHeader: true})
		if i >= len(m.tree) || !m.tree[i].expanded {
			continue
		}
		for _, pIdx := range m.perspectiveIndicesFor(i) {
			out = append(out, visibleLine{datasetIdx: pIdx, isHeader: true})
		}
		for _, ln := range m.subLines(i, ds, "") {
			out = append(out, visibleLine{datasetIdx: i, sub: ln})
		}
	}
	return out
}

func (m TableListModel) buildGroupedLines() []visibleLine {
	out := make([]visibleLine, 0, len(m.datasets)+len(m.groups))
	for i, ds := range m.datasets {
		if ds.Kind == dataset.KindPerspective || m.qualifierOf(ds) != "" {
			continue
		}
		out = append(out, visibleLine{datasetIdx: i, isHeader: true})
		if i >= len(m.tree) || !m.tree[i].expanded {
			continue
		}
		for _, pIdx := range m.perspectiveIndicesFor(i) {
			out = append(out, visibleLine{datasetIdx: pIdx, isHeader: true})
		}
		for _, ln := range m.subLines(i, ds, "") {
			out = append(out, visibleLine{datasetIdx: i, sub: ln})
		}
	}
	for _, g := range m.orderedGroups() {
		expanded := m.expandedGroups[g.Name]
		out = append(out, visibleLine{datasetIdx: -1, isGroup: true, group: g.Name, expanded: expanded})
		if !expanded {
			continue
		}
		for i, ds := range m.datasets {
			if ds.Kind == dataset.KindPerspective || m.qualifierOf(ds) != g.Name {
				continue
			}
			out = append(out, visibleLine{datasetIdx: i, isHeader: true, group: g.Name})
			if i >= len(m.tree) || !m.tree[i].expanded {
				continue
			}
			for _, pIdx := range m.perspectiveIndicesFor(i) {
				out = append(out, visibleLine{datasetIdx: pIdx, isHeader: true, group: g.Name})
			}
			for _, ln := range m.subLines(i, ds, "  ") {
				out = append(out, visibleLine{datasetIdx: i, sub: ln, group: g.Name})
			}
		}
	}
	return out
}

func (m TableListModel) buildFilteredLines() []visibleLine {
	matches := m.computeFilter()
	if len(matches) == 0 {
		return []visibleLine{{datasetIdx: -1, isHeader: true, placeholder: true}}
	}
	if m.scope == "" && m.HasGroups() {
		var out []visibleLine
		out = append(out, m.filteredLinesFor(matches, "")...)
		for _, g := range m.orderedGroups() {
			lines := m.filteredLinesFor(matches, g.Name)
			if len(lines) == 0 {
				continue
			}
			out = append(out, visibleLine{datasetIdx: -1, isGroup: true, group: g.Name, expanded: true})
			out = append(out, lines...)
		}
		return out
	}
	out := make([]visibleLine, 0)
	for i, ds := range m.datasets {
		// Perspectives are handled after their parent tables.
		if ds.Kind == dataset.KindPerspective {
			continue
		}
		if _, ok := matches[i]; !ok {
			continue
		}
		out = append(out, visibleLine{datasetIdx: i, isHeader: true})
		// Always show matching perspective sub-entries in filter mode (even if parent collapsed).
		for _, pIdx := range m.perspectiveIndicesFor(i) {
			if _, ok := matches[pIdx]; ok {
				out = append(out, visibleLine{datasetIdx: pIdx, isHeader: true})
			}
		}
		if i < len(m.tree) && m.tree[i].expanded {
			for _, ln := range m.subLines(i, ds, "") {
				out = append(out, visibleLine{datasetIdx: i, sub: ln})
			}
		}
	}
	return out
}

func (m TableListModel) filteredLinesFor(matches map[int]filterMatch, qualifier string) []visibleLine {
	indent := ""
	if qualifier != "" {
		indent = "  "
	}
	var out []visibleLine
	for i, ds := range m.datasets {
		if ds.Kind == dataset.KindPerspective || m.qualifierOf(ds) != qualifier {
			continue
		}
		if _, ok := matches[i]; !ok {
			continue
		}
		out = append(out, visibleLine{datasetIdx: i, isHeader: true, group: qualifier})
		for _, pIdx := range m.perspectiveIndicesFor(i) {
			if _, ok := matches[pIdx]; ok {
				out = append(out, visibleLine{datasetIdx: pIdx, isHeader: true, group: qualifier})
			}
		}
		if i < len(m.tree) && m.tree[i].expanded {
			for _, ln := range m.subLines(i, ds, indent) {
				out = append(out, visibleLine{datasetIdx: i, sub: ln, group: qualifier})
			}
		}
	}
	return out
}

// subLines returns the tree-drawing sub-rows for an expanded dataset.
func (m TableListModel) subLines(idx int, ds dataset.Dataset, indent string) []string {
	n := m.tree[idx]
	var lines []string

	// Columns
	lines = append(lines, "  ├─ Columns")
	switch n.expState {
	case expLoading:
		lines = append(lines, "  │   "+m.spinner.View()+" loading…")
	case expError:
		lines = append(lines, "  │   (error)")
	case expLoaded:
		if len(n.cols) == 0 {
			lines = append(lines, "  │   (none)")
		} else {
			for _, c := range n.cols {
				lines = append(lines, "  │   "+formatColumn(c))
			}
		}
	}

	// Indexes (only for tables — views skip this section's body).
	lines = append(lines, "  ├─ Indexes")
	if ds.Kind == dataset.KindView {
		lines = append(lines, "  │   (n/a for views)")
	} else {
		switch n.indexState {
		case indexLoading:
			lines = append(lines, "  │   "+m.spinner.View()+" loading…")
		case indexError:
			lines = append(lines, "  │   (error)")
		case indexLoaded:
			if len(n.indexes) == 0 {
				lines = append(lines, "  │   (none)")
			} else {
				for _, ix := range n.indexes {
					lines = append(lines, "  │   "+formatIndex(ix))
				}
			}
		}
	}

	// Foreign keys — now a middle section for table/view rows (Referenced By follows).
	// YAML SQL datasets (KindDataset) cannot be expanded so subLines is never called
	// for them, but guard defensively to ensure correct box-drawing prefixes.
	isLast := ds.Kind == dataset.KindDataset
	fkHeader := "  ├─ Foreign Keys"
	fkSubPrefix := "  │   "
	if isLast {
		fkHeader = "  └─ Foreign Keys"
		fkSubPrefix = "      "
	}
	lines = append(lines, fkHeader)
	switch n.expState {
	case expLoaded:
		if len(n.fks) == 0 {
			lines = append(lines, fkSubPrefix+"(none)")
		} else {
			for _, fk := range n.fks {
				lines = append(lines, fkSubPrefix+formatFK(fk))
			}
		}
	case expError:
		lines = append(lines, fkSubPrefix+"(error)")
	}

	// Referenced By — absent for YAML SQL datasets which have no underlying table.
	if !isLast {
		lines = append(lines, "  └─ Referenced By")
		if m.schemaCache == nil || !m.schemaCache.Ready() {
			lines = append(lines, "      "+m.spinner.View()+" loading…")
		} else {
			var refBy []schema.InboundFK
			for _, t := range m.schemaCache.Tables() {
				if t.Name == ds.Table {
					refBy = t.ReferencedBy
					break
				}
			}
			if len(refBy) == 0 {
				lines = append(lines, "      (none)")
			} else {
				for _, ibfk := range refBy {
					lines = append(lines, "      ← "+ibfk.FromTable+"."+ibfk.FromColumn)
				}
			}
		}
	}

	if indent != "" {
		for i := range lines {
			lines[i] = indent + lines[i]
		}
	}
	return lines
}

func (m TableListModel) effectiveListHeight() int {
	h := m.height - m.bannerLines()
	if m.filterInputOpen || m.filterQuery != "" {
		h--
	}
	if m.export.Active() {
		h--
	}
	if h < 1 {
		return 1
	}
	return h
}

// scopeBannerParts splits the scoped banner into its lead (db, count, and
// the summed size in size order when known) and its hint tail. The wrap in
// bannerLines and the rendering in banner both derive from this one split.
func (m TableListModel) scopeBannerParts() (lead, tail string) {
	lead = fmt.Sprintf("db %s · %d", m.scope, m.scopeTableCount())
	if m.sortMode == sortBySize && m.sizes != nil {
		if size, ok := m.groupSize(m.scope); ok {
			lead += " · " + formatBytes(size)
		}
	}
	return lead, "d change · esc all"
}

func (m TableListModel) scopeBannerText() string {
	lead, tail := m.scopeBannerParts()
	return lead + " · " + tail
}

func (m TableListModel) bannerLines() int {
	lines := 0
	if m.scope != "" {
		if runewidth.StringWidth(m.scopeBannerText()) <= m.width {
			lines = 1
		} else {
			lines = 2
		}
	}
	if m.sortMode == sortBySize {
		lines++
	}
	return lines
}

// banner renders the scope lines plus, in size order, one sort line. It is
// empty when neither a scope nor size order is active.
func (m TableListModel) banner() string {
	var lines []string
	if m.scope != "" {
		text := m.scopeBannerText()
		if runewidth.StringWidth(text) <= m.width {
			lines = append(lines, text)
		} else {
			lead, tail := m.scopeBannerParts()
			lines = append(lines, lead, tail)
		}
	}
	if m.sortMode == sortBySize {
		if m.sizesLoading {
			lines = append(lines, "sort: size ↓  ·  loading sizes…")
		} else {
			lines = append(lines, "sort: size ↓  ·  s name")
		}
	}
	if len(lines) == 0 {
		return ""
	}
	rendered := make([]string, len(lines))
	for i, line := range lines {
		rendered[i] = m.theme.Muted.Width(m.width).Render(line)
	}
	return strings.Join(rendered, "\n")
}

func (m TableListModel) ensureCursorVisible() TableListModel {
	if m.height <= 0 {
		m.scrollOffset = 0
		return m
	}
	lines := m.buildLines()
	listH := m.effectiveListHeight()
	cursorLine := -1
	for i, ln := range lines {
		if ln.isGroup {
			if m.groupCursor != "" && ln.group == m.groupCursor {
				cursorLine = i
				break
			}
			continue
		}
		if m.groupCursor == "" && ln.isHeader && ln.datasetIdx == m.cursor {
			cursorLine = i
			break
		}
	}
	if cursorLine < 0 {
		return m
	}
	if cursorLine < m.scrollOffset {
		m.scrollOffset = cursorLine
	} else if cursorLine >= m.scrollOffset+listH {
		m.scrollOffset = cursorLine - listH + 1
	}
	m.scrollOffset = max(m.scrollOffset, 0)
	maxOffset := max(len(lines)-listH, 0)
	m.scrollOffset = min(m.scrollOffset, maxOffset)
	return m
}

// ---- Rendering ----

func (m TableListModel) View() string {
	if m.width == 0 {
		return ""
	}

	// Build filter footer (1 line when filter is open or held).
	var footer string
	listHeight := m.effectiveListHeight()
	prefix := ""
	if bannerText := m.banner(); bannerText != "" {
		prefix = bannerText + "\n"
	}
	if m.filterInputOpen || m.filterQuery != "" {
		if m.filterInputOpen {
			hint := ""
			if m.schemaCache == nil || !m.schemaCache.Ready() {
				hint = m.theme.Muted.Render("  (schema loading — name match only)")
			}
			footer = m.theme.FilterBar.Width(m.width).Render(m.filterInput.View() + hint)
		} else {
			matches := m.computeFilter()
			barText := fmt.Sprintf("/ %q  %d/%d  ·  / edit  ·  esc clear", m.filterQuery, len(matches), m.filterTotal())
			barStyle := m.theme.FilterBarHeld
			if m.filterFlashing {
				barStyle = m.theme.FilterBarFlash
			}
			footer = barStyle.Width(m.width).Render(barText)
		}
	}

	exportBar := ""
	if m.export.Active() {
		exportBar = m.export.BottomBar(m.theme, m.width, m.spinner.View())
	}
	joinOut := func(content string) string {
		out := prefix + content
		if footer != "" {
			out += "\n" + footer
		}
		if exportBar != "" {
			out += "\n" + exportBar
		}
		return out
	}

	if m.loading {
		content := m.theme.Content.Width(m.width).Height(listHeight).Render(
			m.spinner.View() + " Connecting...",
		)
		return joinOut(content)
	}

	if m.err != nil {
		content := m.theme.Content.Width(m.width).Height(listHeight).Render(
			m.theme.Error.Render("Error: " + m.err.Error()),
		)
		return joinOut(content)
	}

	if len(m.datasets) == 0 {
		content := m.theme.Content.Width(m.width).Height(listHeight).Render("No tables found.")
		return joinOut(content)
	}

	lines := m.buildLines()
	maxVisible := listHeight
	if maxVisible <= 0 {
		maxVisible = len(lines)
	}

	end := min(m.scrollOffset+maxVisible, len(lines))

	rendered := make([]string, 0, end-m.scrollOffset)
	for i := m.scrollOffset; i < end; i++ {
		ln := lines[i]
		switch {
		case ln.placeholder:
			msg := fmt.Sprintf("No tables match %q", m.filterQuery)
			rendered = append(rendered, m.theme.RowNormal.Width(m.width).Render(msg))
		case ln.isGroup:
			rendered = append(rendered, m.renderGroupRow(ln))
		case ln.isHeader:
			rendered = append(rendered, m.renderHeaderRow(ln))
		default:
			rendered = append(rendered, m.renderSubRow(ln.sub))
		}
	}

	content := m.theme.Content.Width(m.width).Height(listHeight).Render(
		strings.Join(rendered, "\n"),
	)
	return joinOut(content)
}

func (m TableListModel) nameWithoutRedundantQualifier(ds dataset.Dataset, group string) string {
	if m.scope == "" && group == "" {
		return ds.Name
	}
	prefix, table, qualified := db.SplitQualifiedTable(ds.Name)
	if !qualified {
		return ds.Name
	}
	if m.scope != "" {
		if prefix != m.scope {
			return ds.Name
		}
		return table
	}
	if prefix != group {
		return ds.Name
	}
	return table
}

func (m TableListModel) renderHeaderRow(ln visibleLine) string {
	i := ln.datasetIdx
	ds := m.datasets[i]
	const maxNameWidth = 40
	const margin = 2

	indent := ""
	if ln.group != "" {
		indent = "  "
	}

	// Perspectives use a distinct prefix and badge — no expand indicator.
	if ds.Kind == dataset.KindPerspective {
		return m.renderPerspectiveRow(i, ds, ln.group)
	}

	badge := datasetKindBadge(ds.Kind)
	var badgeW int
	if badge != "" {
		badgeW = runewidth.StringWidth(badge) + 1 // leading space
	}

	// In size order a known catalog size rides at the end of the row; the
	// name fill below shrinks by its width so the row stays in the pane.
	suffix := ""
	suffixW := 0
	if m.sortMode == sortBySize {
		if size, ok := m.sizeFor(ds); ok {
			suffix = " " + formatBytes(size)
			suffixW = runewidth.StringWidth(suffix)
		}
	}

	name := runewidth.Truncate(m.nameWithoutRedundantQualifier(ds, ln.group), maxNameWidth, "…")
	nameWidth := min(max(m.width-margin*2, 10), maxNameWidth)

	selected := m.groupCursor == "" && i == m.cursor
	caret := "  "
	if m.tree != nil && i < len(m.tree) {
		switch {
		case m.tree[i].expanded:
			caret = "▼ "
		case ds.Kind == dataset.KindDataset:
			caret = "  "
		default:
			caret = "▶ "
		}
	}

	// Non-selected rows with an active filter get substring highlighting.
	if !selected && m.filterQuery != "" {
		var namePart string
		if badge != "" {
			availNameW := max(nameWidth-badgeW-suffixW, 1)
			namePart = highlightSubstrRunes(name, m.filterQuery, m.theme.SearchHighlight, availNameW)
			label := " " + m.theme.QueryLabel.Render(badge)
			line := indent + caret + namePart + label + suffix
			w := lipgloss.Width(line)
			if w < m.width {
				line += strings.Repeat(" ", m.width-w)
			}
			return line
		}
		namePart = highlightSubstrRunes(name, m.filterQuery, m.theme.SearchHighlight, max(nameWidth-suffixW, 1))
		line := indent + caret + namePart + suffix
		w := lipgloss.Width(line)
		if w < m.width {
			line += strings.Repeat(" ", m.width-w)
		}
		return line
	}

	var line string
	if badge != "" {
		availNameW := max(nameWidth-badgeW-suffixW, 1)
		label := " " + m.theme.QueryLabel.Render(badge)
		if selected {
			label = " " + badge
		}
		displayName := name
		if suffixW > 0 {
			displayName = runewidth.Truncate(name, availNameW, "…")
		}
		line = indent + caret + runewidth.FillRight(displayName, availNameW) + label + suffix
	} else {
		availNameW := max(nameWidth-suffixW, 1)
		displayName := name
		if suffixW > 0 {
			displayName = runewidth.Truncate(name, availNameW, "…")
		}
		line = indent + caret + runewidth.FillRight(displayName, availNameW) + suffix
	}

	if selected {
		return m.theme.RowSelected.Width(m.width).Render(line)
	}
	return m.theme.RowNormal.Width(m.width).Render(line)
}

func (m TableListModel) renderGroupRow(ln visibleLine) string {
	const maxNameWidth = 40
	symbol := "▶ "
	if ln.expanded {
		symbol = "▼ "
	}
	name := runewidth.Truncate(ln.group, maxNameWidth, "…")
	suffix := fmt.Sprintf("  (%d)", m.groupCount(ln.group))
	if m.sortMode == sortBySize && m.sizes != nil {
		if size, ok := m.groupSize(ln.group); ok {
			suffix += "  " + formatBytes(size)
		}
	}
	selected := m.groupCursor != "" && ln.group == m.groupCursor

	if !selected && m.filterQuery != "" {
		namePart := highlightSubstrRunes(name, m.filterQuery, m.theme.SearchHighlight, runewidth.StringWidth(name))
		line := symbol + namePart + suffix
		w := lipgloss.Width(line)
		if w < m.width {
			line += strings.Repeat(" ", m.width-w)
		}
		return line
	}

	line := symbol + name + suffix
	if selected {
		return m.theme.RowSelected.Width(m.width).Render(line)
	}
	return m.theme.RowNormal.Width(m.width).Render(line)
}

// renderPerspectiveRow renders a KindPerspective dataset row with ⊙ prefix and [P] badge.
func (m TableListModel) renderPerspectiveRow(i int, ds dataset.Dataset, group string) string {
	const maxNameWidth = 40
	groupIndent := ""
	if group != "" {
		groupIndent = "  "
	}
	indent := groupIndent + "  ⊙ "
	badge := datasetKindBadge(ds.Kind)
	badgeW := runewidth.StringWidth(badge) + 1
	indentW := runewidth.StringWidth(indent)

	available := max(m.width-indentW-badgeW-1, 4)
	name := runewidth.Truncate(m.nameWithoutRedundantQualifier(ds, group), maxNameWidth, "…")
	selected := m.groupCursor == "" && i == m.cursor

	if !selected && m.filterQuery != "" {
		namePart := highlightSubstrRunes(name, m.filterQuery, m.theme.SearchHighlight, available)
		badgePart := " " + m.theme.PerspectiveBadge.Render(badge)
		line := indent + namePart + badgePart
		w := lipgloss.Width(line)
		if w < m.width {
			line += strings.Repeat(" ", m.width-w)
		}
		return line
	}

	namePart := runewidth.FillRight(runewidth.Truncate(name, available, "…"), available)
	var badgePart string
	if selected {
		badgePart = " " + badge
	} else {
		badgePart = " " + m.theme.PerspectiveBadge.Render(badge)
	}
	line := indent + namePart + badgePart
	if selected {
		return m.theme.RowSelected.Width(m.width).Render(line)
	}
	return m.theme.RowNormal.Width(m.width).Render(line)
}

// renderSubRow renders one expanded sub-row, with substring highlighting when a filter is active.
func (m TableListModel) renderSubRow(sub string) string {
	if m.filterQuery != "" {
		highlighted := highlightSubstrRunes(sub, m.filterQuery, m.theme.SearchHighlight, m.width)
		w := lipgloss.Width(highlighted)
		if w < m.width {
			highlighted += strings.Repeat(" ", m.width-w)
		}
		return highlighted
	}
	sub = runewidth.Truncate(sub, m.width, "")
	return m.theme.RowNormal.Width(m.width).Render(sub)
}

// highlightSubstrRunes returns a string of exactly maxW visible characters with the first
// occurrence of query (case-insensitive) highlighted using sty. Characters are rendered
// individually to guarantee correct display-width accounting.
func highlightSubstrRunes(text, query string, sty lipgloss.Style, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) > maxW {
		runes = runes[:maxW-1]
		runes = append(runes, '…')
	}

	matchStart, matchEnd := -1, -1
	if query != "" {
		lowerText := strings.ToLower(string(runes))
		lowerQ := strings.ToLower(query)
		byteIdx := strings.Index(lowerText, lowerQ)
		if byteIdx >= 0 {
			matchStart = len([]rune(lowerText[:byteIdx]))
			matchEnd = matchStart + len([]rune(query))
			if matchEnd > len(runes) {
				matchEnd = len(runes)
			}
		}
	}

	var sb strings.Builder
	for i, r := range runes {
		if matchStart >= 0 && i >= matchStart && i < matchEnd {
			sb.WriteString(sty.Render(string(r)))
		} else {
			sb.WriteRune(r)
		}
	}
	if pad := maxW - len(runes); pad > 0 {
		sb.WriteString(strings.Repeat(" ", pad))
	}
	return sb.String()
}

func datasetKindBadge(k dataset.Kind) string {
	switch k {
	case dataset.KindView:
		return "[view]"
	case dataset.KindDataset:
		return "[dataset]"
	case dataset.KindPerspective:
		return "[P]"
	default:
		return ""
	}
}

func formatColumn(c db.Column) string {
	suffix := ""
	if !c.Nullable {
		suffix = "  NN"
	}
	return fmt.Sprintf("%-20s %s%s", runewidth.Truncate(c.Name, 20, "…"), c.Type, suffix)
}

func formatIndex(ix db.Index) string {
	cols := "(" + strings.Join(ix.Columns, ", ") + ")"
	s := fmt.Sprintf("%-20s %s", runewidth.Truncate(ix.Name, 20, "…"), cols)
	if ix.Unique {
		s += " UNIQUE"
	}
	if ix.Type != "" {
		s += " " + ix.Type
	}
	if ix.Visible != nil && !*ix.Visible {
		s += " INVISIBLE"
	}
	if ix.Expression != "" {
		s += " (" + ix.Expression + ")"
	}
	if ix.Partial != nil && *ix.Partial {
		s += " PARTIAL"
		if ix.Predicate != "" {
			s += " (" + ix.Predicate + ")"
		}
	}
	return s
}

func formatFK(fk db.ForeignKey) string {
	return fmt.Sprintf("%s → %s.%s", fk.Column, fk.ReferencedTable, fk.ReferencedColumn)
}
