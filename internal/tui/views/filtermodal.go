package views

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/style"
)

// filterSegment is the field inside the editing row that has focus.
type filterSegment int

const (
	segColumn filterSegment = iota
	segOperator
	segValue
)

// FilterData is the query surface the filter dialog reads while the user builds
// a filter set: a match count and sample values for a column. *dataset.Executor
// implements it. A nil value means the dialog runs without database feedback.
type FilterData interface {
	Count(ctx context.Context, ds dataset.Dataset, filters []dataset.Filter) (int64, error)
	DistinctValues(ctx context.Context, ds dataset.Dataset, column string, limit int) ([]string, error)
}

var _ FilterData = (*dataset.Executor)(nil)

// Dialog layout constants. The column and operator cells are fixed so every
// row reads as a table; the value cell absorbs the remaining width.
const (
	filterColumnCellW   = 18
	filterOperatorCellW = 6
	filterCellGap       = 2
	filterMarkW         = 1
)

const (
	filterPreviewDelay = 250 * time.Millisecond
	filterPreviewSlow  = 500 * time.Millisecond
	filterQueryTimeout = 3 * time.Second
	filterColumnLimit  = 8
	filterValueLimit   = 6
	filterValueFetch   = 20
)

type filterPreviewTickMsg struct{ seq int }

type filterCountMsg struct {
	seq     int
	count   int64
	err     error
	elapsed time.Duration
}

type filterValuesMsg struct {
	seq    int
	column string
	values []string
	err    error
}

// FilterModalModel is the query filter dialog. Each filter is a row in a
// working copy of the filter set; one cursor selects the row to edit.
type FilterModalModel struct {
	theme   *style.Theme
	ds      dataset.Dataset
	columns []db.Column
	data    FilterData

	rows    []dataset.Filter // working copy, source of truth
	cursor  int              // 0..len(rows)-1 selects a row; len(rows) is the add row
	editing bool             // false = row mode, true = segment mode
	segment filterSegment

	columnInput textinput.Model
	valueInput  textinput.Model
	colIdx      int // highlighted column suggestion, -1 = none
	opIdx       int // index into allowedOps(typeCat)
	valueIdx    int // highlighted value suggestion, -1 = none
	boolValue   bool
	typeCat     typeCategory

	values        []string // distinct values for valuesColumn
	valuesColumn  string
	valuesLoading bool
	valuesSeq     int

	matchCount    *int64
	countErr      error
	countLoading  bool
	previewSeq    int
	previewManual bool
	previewCancel context.CancelFunc

	errMsg string
	width  int
	height int

	applied   bool
	cancelled bool
}

// NewFilterModal creates a FilterModalModel pre-populated with the given filters.
func NewFilterModal(t *style.Theme,
	ds dataset.Dataset,
	columns []db.Column,
	filters []dataset.Filter,
	data FilterData,
) FilterModalModel {
	col := newInput()
	col.Prompt = ""
	col.Placeholder = ""
	col.SetWidth(filterColumnCellW - 1)

	val := newInput()
	val.Prompt = ""
	val.Placeholder = ""
	val.SetWidth(19)

	m := FilterModalModel{
		theme:       t,
		ds:          ds,
		columns:     columns,
		data:        data,
		rows:        make([]dataset.Filter, len(filters)),
		cursor:      0,
		segment:     segColumn,
		columnInput: col,
		valueInput:  val,
		colIdx:      -1,
		valueIdx:    -1,
		typeCat:     typeCatText,
	}
	copy(m.rows, filters)
	m.previewSeq = 1
	m.countLoading = data != nil
	return m
}

// NewFilterModalQuickFilter creates a modal with a new row seeded from the
// selected cell, ready to apply or adjust.
func NewFilterModalQuickFilter(t *style.Theme,
	ds dataset.Dataset,
	columns []db.Column,
	filters []dataset.Filter,
	colName, value string,
	data FilterData,
) FilterModalModel {
	m := NewFilterModal(t, ds, columns, filters, data)

	row := dataset.Filter{Column: colName, Operator: "=", Value: value}
	m.rows = append(m.rows, row)
	m.cursor = len(m.rows) - 1
	m.typeCat = m.columnCat(colName)
	m.opIdx = 0
	m.valueInput.SetValue(value)
	m.valueInput.CursorEnd()
	m.columnInput.SetValue(colName)
	m.columnInput.CursorEnd()
	if m.typeCat == typeCatBoolean {
		m.boolValue = value == "true"
	}
	m.editing = true
	m.segment = segValue
	m.valueInput.Focus()

	if m.data != nil && m.canFetchValues() {
		m.valuesColumn = colName
		m.valuesLoading = true
		m.valuesSeq = 1
	}
	return m
}

// SetSize stores the frame the dialog centres itself in and sizes the inputs to
// their cells so the terminal cursor lines up with the rendered text.
func (m FilterModalModel) SetSize(w, h int) FilterModalModel {
	m.width = w
	m.height = h
	innerW := filterModalInnerWidth(w)
	m.columnInput.SetWidth(filterColumnCellW - 1)
	if valueW := filterValueCellW(innerW); valueW > 1 {
		m.valueInput.SetWidth(valueW - 1)
	}
	return m
}

// Init schedules the first match count, and the first value fetch for a quick
// filter that opens on the value segment.
func (m FilterModalModel) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.data != nil && m.previewSeq > 0 {
		seq := m.previewSeq
		cmds = append(cmds, tea.Tick(filterPreviewDelay, func(time.Time) tea.Msg {
			return filterPreviewTickMsg{seq: seq}
		}))
	}
	if cmd := m.pendingValuesCmd(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// IsApplied returns true if the user confirmed the filter changes.
func (m FilterModalModel) IsApplied() bool { return m.applied }

// IsCancelled returns true if the user dismissed the modal without applying.
func (m FilterModalModel) IsCancelled() bool { return m.cancelled }

// Filters returns a copy of the rows that carry a column.
func (m FilterModalModel) Filters() []dataset.Filter {
	return m.nonEmptyRows()
}

// Update processes messages for the filter modal.
func (m FilterModalModel) Update(msg tea.Msg) (FilterModalModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case tea.WindowSizeMsg:
		return m.SetSize(msg.Width, msg.Height), nil

	case filterPreviewTickMsg:
		if msg.seq != m.previewSeq || m.previewManual {
			return m, nil
		}
		return m.startCount(msg.seq)

	case filterCountMsg:
		if msg.seq != m.previewSeq {
			return m, nil
		}
		m = m.cancelPreview()
		m.countLoading = false
		if msg.elapsed >= filterPreviewSlow {
			m.previewManual = true
		}
		if msg.err != nil {
			m.countErr = msg.err
			m.matchCount = nil
			return m, nil
		}
		m.countErr = nil
		count := msg.count
		m.matchCount = &count
		return m, nil

	case filterValuesMsg:
		if msg.seq != m.valuesSeq || msg.column != m.valuesColumn {
			return m, nil
		}
		m.valuesLoading = false
		m.valueIdx = -1
		if msg.err != nil {
			m.values = nil
			m.valuesColumn = ""
			return m, nil
		}
		m.values = msg.values
		return m, nil
	}

	// Forward cursor blink and other input messages to the focused field.
	var cmd tea.Cmd
	if m.editing {
		switch m.segment {
		case segColumn:
			m.columnInput, cmd = m.columnInput.Update(msg)
		case segValue:
			if m.rowTypeCat() != typeCatBoolean {
				m.valueInput, cmd = m.valueInput.Update(msg)
			}
		}
	}
	return m, cmd
}

func (m FilterModalModel) handleKey(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	switch msg.String() {
	case "ctrl+s", "ctrl+j", "ctrl+enter":
		return m.apply()
	case "ctrl+r":
		return m.requery()
	}

	if msg.Code == tea.KeyEsc {
		if m.editing {
			m.editing = false
			m.columnInput.Blur()
			m.valueInput.Blur()
			m.errMsg = ""
			return m, nil
		}
		m = m.cancelPreview()
		m.cancelled = true
		return m, nil
	}

	if m.editing {
		return m.handleSegmentKey(msg)
	}
	return m.handleRowKey(msg)
}

// --- Row mode ---

func (m FilterModalModel) handleRowKey(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	switch msg.Code {
	case tea.KeyUp:
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case tea.KeyDown:
		if m.cursor < len(m.rows) {
			m.cursor++
		}
		return m, nil
	case tea.KeyEnter:
		return m.activateRow()
	}

	switch msg.String() {
	case "a":
		return m.addRow()
	case "d", "x":
		return m.removeRow()
	}
	return m, nil
}

// activateRow opens the selected row for editing, or appends a row when the
// add row is selected.
func (m FilterModalModel) activateRow() (FilterModalModel, tea.Cmd) {
	if m.cursor >= len(m.rows) {
		m.rows = append(m.rows, dataset.Filter{})
		m.cursor = len(m.rows) - 1
	}
	m.editing = true
	m.segment = segColumn
	m = m.seedInputs()
	m.errMsg = ""
	m.columnInput.Focus()
	m.valueInput.Blur()

	var cmd tea.Cmd
	m, cmd = m.schedulePreview()
	return m, cmd
}

func (m FilterModalModel) addRow() (FilterModalModel, tea.Cmd) {
	m.rows = append(m.rows, dataset.Filter{})
	m.cursor = len(m.rows) - 1
	m.editing = true
	m.segment = segColumn
	m = m.seedInputs()
	m.errMsg = ""
	m.columnInput.Focus()
	m.valueInput.Blur()

	var cmd tea.Cmd
	m, cmd = m.schedulePreview()
	return m, cmd
}

func (m FilterModalModel) removeRow() (FilterModalModel, tea.Cmd) {
	if m.cursor >= len(m.rows) {
		return m, nil
	}
	m.rows = append(m.rows[:m.cursor], m.rows[m.cursor+1:]...)
	if m.cursor > len(m.rows) {
		m.cursor = len(m.rows)
	}
	return m.schedulePreview()
}

// seedInputs fills the segment inputs from the selected row.
func (m FilterModalModel) seedInputs() FilterModalModel {
	if m.cursor >= len(m.rows) {
		return m
	}
	f := m.rows[m.cursor]
	m.columnInput.SetValue(f.Column)
	m.columnInput.CursorEnd()
	m.typeCat = m.columnCat(f.Column)
	ops := allowedOps(m.typeCat)
	m.opIdx = opIndex(ops, f.Operator)
	m.valueInput.SetValue(filterValueString(f.Value))
	m.valueInput.CursorEnd()
	m.boolValue = filterValueString(f.Value) == "true"
	m.colIdx = -1
	m.valueIdx = -1
	m.errMsg = ""
	m = m.clearValues()
	return m
}

// --- Segment mode ---

func (m FilterModalModel) handleSegmentKey(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	switch {
	case msg.Code == tea.KeyTab:
		return m.moveTo(m.nextSegment())
	case msg.String() == "shift+tab":
		return m.moveTo(m.prevSegment())
	}

	switch m.segment {
	case segColumn:
		return m.handleColumnKey(msg)
	case segOperator:
		return m.handleOperatorKey(msg)
	default:
		return m.handleValueKey(msg)
	}
}

func (m FilterModalModel) nextSegment() filterSegment {
	switch m.segment {
	case segColumn:
		return segOperator
	case segOperator:
		return segValue
	default:
		return segColumn
	}
}

func (m FilterModalModel) prevSegment() filterSegment {
	switch m.segment {
	case segColumn:
		return segValue
	case segOperator:
		return segColumn
	default:
		return segOperator
	}
}

func (m FilterModalModel) moveTo(seg filterSegment) (FilterModalModel, tea.Cmd) {
	m.segment = seg
	m.columnInput.Blur()
	m.valueInput.Blur()
	m.errMsg = ""

	var cmd tea.Cmd
	switch seg {
	case segColumn:
		m.columnInput.Focus()
	case segValue:
		m.valueInput.Focus()
		m, cmd = m.ensureValues()
	}
	return m, cmd
}

func (m FilterModalModel) handleColumnKey(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	switch msg.Code {
	case tea.KeyUp:
		return m.moveColumnSuggestion(-1), nil
	case tea.KeyDown:
		return m.moveColumnSuggestion(1), nil
	case tea.KeyEnter:
		return m.acceptColumn()
	}
	return m.handleColumnText(msg)
}

func (m FilterModalModel) acceptColumn() (FilterModalModel, tea.Cmd) {
	suggestions := m.columnSuggestions()
	name := ""
	if m.colIdx >= 0 && m.colIdx < len(suggestions) {
		name = suggestions[m.colIdx]
	} else if m.findColumnIdx(m.columnInput.Value()) >= 0 {
		name = m.columnInput.Value()
	}
	if name == "" {
		m.errMsg = fmt.Sprintf("unknown column %q", m.columnInput.Value())
		return m, nil
	}

	if name != m.columnInput.Value() {
		m.columnInput.SetValue(name)
		m.columnInput.CursorEnd()
	}
	oldOp := m.currentOpName()
	m.typeCat = m.columnCat(name)
	m.opIdx = opIndex(allowedOps(m.typeCat), oldOp)
	m.colIdx = -1

	var syncCmd, moveCmd tea.Cmd
	m, syncCmd = m.syncRow()
	m, moveCmd = m.moveTo(segOperator)
	return m, tea.Batch(syncCmd, moveCmd)
}

func (m FilterModalModel) handleColumnText(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	oldOp := m.currentOpName()

	var inputCmd tea.Cmd
	m.columnInput, inputCmd = m.columnInput.Update(msg)
	m.colIdx = -1
	m.errMsg = ""
	m.typeCat = m.columnCat(m.columnInput.Value())
	m.opIdx = opIndex(allowedOps(m.typeCat), oldOp)

	var syncCmd tea.Cmd
	m, syncCmd = m.syncRow()
	return m, tea.Batch(inputCmd, syncCmd)
}

func (m FilterModalModel) handleOperatorKey(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	ops := allowedOps(m.typeCat)
	switch {
	case msg.Code == tea.KeyUp || msg.Code == tea.KeyLeft || msg.String() == "space":
		m.opIdx = (m.opIdx - 1 + len(ops)) % len(ops)
		return m.syncRow()
	case msg.Code == tea.KeyDown || msg.Code == tea.KeyRight:
		m.opIdx = (m.opIdx + 1) % len(ops)
		return m.syncRow()
	case msg.Code == tea.KeyEnter:
		return m.moveTo(segValue)
	}
	return m, nil
}

func (m FilterModalModel) handleValueKey(msg tea.KeyPressMsg) (FilterModalModel, tea.Cmd) {
	if m.rowTypeCat() == typeCatBoolean {
		switch {
		case msg.Code == tea.KeyEnter:
			return m.commitRow()
		case msg.String() == "space":
			m.boolValue = !m.boolValue
			return m.syncRow()
		}
		return m, nil
	}

	switch msg.Code {
	case tea.KeyEnter:
		var syncCmd tea.Cmd
		suggestions := m.valueSuggestions()
		if m.valueIdx >= 0 && m.valueIdx < len(suggestions) {
			m.valueInput.SetValue(suggestions[m.valueIdx])
			m.valueInput.CursorEnd()
			m, syncCmd = m.syncRow()
		}
		m, _ = m.commitRow()
		return m, syncCmd
	case tea.KeyUp:
		return m.moveValueSuggestion(-1), nil
	case tea.KeyDown:
		return m.moveValueSuggestion(1), nil
	}

	if rs := []rune(msg.Text); len(rs) == 1 {
		if !isValidValueRune(m.typeCat, m.valueInput.Value(), rs[0]) {
			return m, nil
		}
	}

	var inputCmd tea.Cmd
	m.valueInput, inputCmd = m.valueInput.Update(msg)
	m.valueIdx = -1
	m.errMsg = ""

	var syncCmd tea.Cmd
	m, syncCmd = m.syncRow()
	return m, tea.Batch(inputCmd, syncCmd)
}

// commitRow leaves segment mode and keeps the draft.
func (m FilterModalModel) commitRow() (FilterModalModel, tea.Cmd) {
	m.editing = false
	m.columnInput.Blur()
	m.valueInput.Blur()
	m.errMsg = ""
	return m, nil
}

// syncRow writes the segment inputs into the selected row and schedules a new
// preview count when the row changed.
func (m FilterModalModel) syncRow() (FilterModalModel, tea.Cmd) {
	if m.cursor >= len(m.rows) {
		return m, nil
	}

	f := m.rows[m.cursor]
	oldColumn, oldOp, oldValue := f.Column, f.Operator, filterValueString(f.Value)

	f.Column = m.columnInput.Value()
	f.Operator = m.currentOpName()
	if m.typeCat == typeCatBoolean {
		f.Value = boolString(m.boolValue)
	} else {
		f.Value = m.valueInput.Value()
	}
	m.rows[m.cursor] = f

	if f.Column == oldColumn && f.Operator == oldOp && filterValueString(f.Value) == oldValue {
		return m, nil
	}
	return m.schedulePreview()
}

// apply validates the working set, drops rows with no column, and closes.
func (m FilterModalModel) apply() (FilterModalModel, tea.Cmd) {
	if m.editing {
		m, _ = m.syncRow()
		m.editing = false
		m.columnInput.Blur()
		m.valueInput.Blur()
	}

	for i, f := range m.rows {
		if f.Column == "" {
			continue
		}
		if m.findColumnIdx(f.Column) < 0 {
			m.cursor = i
			m.errMsg = fmt.Sprintf("unknown column %q", f.Column)
			return m, nil
		}
	}

	m.rows = m.nonEmptyRows()
	if m.cursor > len(m.rows) {
		m.cursor = len(m.rows)
	}
	m = m.cancelPreview()
	m.errMsg = ""
	m.applied = true
	return m, nil
}

func (m FilterModalModel) nonEmptyRows() []dataset.Filter {
	var rows []dataset.Filter
	for _, f := range m.rows {
		if f.Column == "" {
			continue
		}
		rows = append(rows, f)
	}
	return rows
}

// --- Feedback: preview count and value fetch ---

func (m FilterModalModel) schedulePreview() (FilterModalModel, tea.Cmd) {
	m.previewSeq++
	m = m.cancelPreview()
	m.countErr = nil
	m.countLoading = false
	m.matchCount = nil
	if m.data == nil {
		return m, nil
	}
	if !m.previewReady() || m.previewManual {
		return m, nil
	}
	m.countLoading = true
	seq := m.previewSeq
	return m, tea.Tick(filterPreviewDelay, func(time.Time) tea.Msg {
		return filterPreviewTickMsg{seq: seq}
	})
}

// requery starts an immediate count for the current working set, even when
// automatic previews are paused.
func (m FilterModalModel) requery() (FilterModalModel, tea.Cmd) {
	if m.data == nil || !m.previewReady() {
		return m, nil
	}
	m.previewSeq++
	m = m.cancelPreview()
	m.countErr = nil
	m.countLoading = true
	m.matchCount = nil
	return m.startCount(m.previewSeq)
}

// cancelPreview stops any in-flight count and clears its handle.
func (m FilterModalModel) cancelPreview() FilterModalModel {
	if m.previewCancel != nil {
		m.previewCancel()
		m.previewCancel = nil
	}
	return m
}

// previewReady reports whether every row that carries a column names a real
// column. A partial column name while typing is not a count failure, so the
// dialog stays quiet instead of flashing "count unavailable".
func (m FilterModalModel) previewReady() bool {
	for _, f := range m.rows {
		if f.Column != "" && m.findColumnIdx(f.Column) < 0 {
			return false
		}
	}
	return true
}

func (m FilterModalModel) startCount(seq int) (FilterModalModel, tea.Cmd) {
	if m.data == nil {
		return m, nil
	}
	m = m.cancelPreview()
	ctx, cancel := context.WithTimeout(context.Background(), filterQueryTimeout)
	m.previewCancel = cancel
	filters := m.nonEmptyRows()
	ds := m.ds
	data := m.data
	return m, func() tea.Msg {
		start := time.Now()
		count, err := data.Count(ctx, ds, filters)
		elapsed := time.Since(start)
		return filterCountMsg{seq: seq, count: count, err: err, elapsed: elapsed}
	}
}

// ensureValues fetches sample values for the selected row's column when the
// value segment gains focus and the column changed since the last fetch.
func (m FilterModalModel) ensureValues() (FilterModalModel, tea.Cmd) {
	if !m.canFetchValues() {
		return m, nil
	}
	column := m.rows[m.cursor].Column
	if m.valuesColumn == column {
		return m, nil
	}
	m.values = nil
	m.valuesColumn = column
	m.valuesLoading = true
	m.valueIdx = -1
	m.valuesSeq++
	return m, m.valuesCmd(m.valuesSeq, column)
}

func (m FilterModalModel) canFetchValues() bool {
	if m.data == nil || m.cursor >= len(m.rows) {
		return false
	}
	column := m.rows[m.cursor].Column
	if column == "" || m.findColumnIdx(column) < 0 {
		return false
	}
	cat := m.columnCat(column)
	return cat != typeCatJSON && cat != typeCatBoolean
}

func (m FilterModalModel) pendingValuesCmd() tea.Cmd {
	if m.data == nil || !m.valuesLoading || m.valuesColumn == "" {
		return nil
	}
	return m.valuesCmd(m.valuesSeq, m.valuesColumn)
}

func (m FilterModalModel) valuesCmd(seq int, column string) tea.Cmd {
	ds := m.ds
	data := m.data
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), filterQueryTimeout)
		defer cancel()
		values, err := data.DistinctValues(ctx, ds, column, filterValueFetch)
		return filterValuesMsg{seq: seq, column: column, values: values, err: err}
	}
}

func (m FilterModalModel) clearValues() FilterModalModel {
	m.values = nil
	m.valuesColumn = ""
	m.valuesLoading = false
	m.valueIdx = -1
	m.valuesSeq++
	return m
}

// --- Column and value suggestions ---

func (m FilterModalModel) columnSuggestions() []string {
	q := strings.ToLower(m.columnInput.Value())
	var out []string
	for _, col := range m.columns {
		if q == "" || strings.Contains(strings.ToLower(col.Name), q) {
			out = append(out, col.Name)
		}
	}
	return out
}

func (m FilterModalModel) valueSuggestions() []string {
	q := strings.ToLower(m.valueInput.Value())
	var out []string
	for _, v := range m.values {
		if q == "" || strings.Contains(strings.ToLower(v), q) {
			out = append(out, v)
		}
	}
	return out
}

func (m FilterModalModel) moveColumnSuggestion(delta int) FilterModalModel {
	suggestions := m.columnSuggestions()
	if len(suggestions) == 0 {
		return m
	}
	if m.colIdx < 0 {
		if delta > 0 {
			m.colIdx = 0
		} else {
			m.colIdx = len(suggestions) - 1
		}
		return m
	}
	m.colIdx += delta
	if m.colIdx < 0 {
		m.colIdx = 0
	}
	if m.colIdx > len(suggestions)-1 {
		m.colIdx = len(suggestions) - 1
	}
	return m
}

func (m FilterModalModel) moveValueSuggestion(delta int) FilterModalModel {
	suggestions := m.valueSuggestions()
	if len(suggestions) == 0 {
		return m
	}
	if m.valueIdx < 0 {
		if delta > 0 {
			m.valueIdx = 0
		} else {
			m.valueIdx = len(suggestions) - 1
		}
		return m
	}
	m.valueIdx += delta
	if m.valueIdx < 0 {
		m.valueIdx = 0
	}
	if m.valueIdx > len(suggestions)-1 {
		m.valueIdx = len(suggestions) - 1
	}
	return m
}

// --- Column metadata ---

func (m FilterModalModel) findColumnIdx(name string) int {
	for i, col := range m.columns {
		if col.Name == name {
			return i
		}
	}
	return -1
}

func (m FilterModalModel) columnCat(name string) typeCategory {
	if i := m.findColumnIdx(name); i >= 0 {
		return resolveTypeCategory(m.columns[i].Type)
	}
	return typeCatText
}

func (m FilterModalModel) rowTypeCat() typeCategory {
	if m.cursor >= len(m.rows) {
		return typeCatText
	}
	return m.columnCat(m.rows[m.cursor].Column)
}

func (m FilterModalModel) currentOpName() string {
	ops := allowedOps(m.typeCat)
	if m.opIdx >= 0 && m.opIdx < len(ops) {
		return ops[m.opIdx]
	}
	return "="
}

func opIndex(ops []string, name string) int {
	for i, op := range ops {
		if op == name {
			return i
		}
	}
	return 0
}
