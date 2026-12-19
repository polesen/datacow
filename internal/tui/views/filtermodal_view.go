package views

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"
)

// --- View ---

// InputCursor places the terminal cursor on the focused segment, relative to
// the dialog box.
func (m FilterModalModel) InputCursor() *tea.Cursor {
	if m.width == 0 || m.height == 0 {
		return nil
	}
	_, _, _, cursor := m.layout()
	return cursor
}

func (m FilterModalModel) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	box, _, _, _ := m.layout()
	return box
}

// layout builds the dialog box once so View and InputCursor share the same
// geometry. The returned cursor is relative to the box's top-left corner.
func (m FilterModalModel) layout() (string, int, int, *tea.Cursor) {
	innerW := filterModalInnerWidth(m.width)
	boxW := innerW + 2

	var lines []string
	var cursor *tea.Cursor

	surface := m.theme.DialogSurface
	muted := m.theme.Muted.Inherit(surface)

	addSurface := func(text string) {
		lines = append(lines, m.borderLine(surface.Render(padCell(text, innerW))))
	}
	addMuted := func(text string) {
		lines = append(lines, m.borderLine(muted.Render(padCell(text, innerW))))
	}

	for i := range m.rows {
		line, contentCursor := m.renderRow(i, innerW)
		if contentCursor != nil {
			cursor = tea.NewCursor(contentCursor.X+1, len(lines)+1)
		}
		lines = append(lines, m.borderLine(line))

		if m.editing && i == m.cursor {
			for _, line := range m.suggestionLines(innerW) {
				lines = append(lines, m.borderLine(line))
			}
		}
	}

	lines = append(lines, m.borderLine(m.renderAddRow(innerW)))

	addSurface("")
	if m.errMsg != "" {
		lines = append(lines, m.borderLine(m.theme.Error.Inherit(surface).Render(padCell(" "+m.errMsg, innerW))))
	}
	if status := m.statusText(); status != "" {
		addMuted(" " + status)
	} else {
		addSurface("")
	}
	for _, line := range wrapFooter(m.footerText(), innerW) {
		addMuted(line)
	}

	b := lipgloss.RoundedBorder()
	bs := m.theme.BorderStrokeActive
	boxH := len(lines) + 2

	titleText := "Filter · " + m.ds.Name
	if lipgloss.Width(titleText) > innerW-4 {
		titleText = runewidth.Truncate(titleText, innerW-4, "…")
	}
	title := m.theme.PanelTitleActive.Render(" " + titleText + " ")
	titleW := lipgloss.Width(title)
	topDashes := innerW - titleW - 1
	if topDashes < 0 {
		topDashes = 0
	}
	top := bs.Render(b.TopLeft+b.Top) + title + bs.Render(strings.Repeat(b.Top, topDashes)+b.TopRight)
	bottom := bs.Render(b.BottomLeft + strings.Repeat(b.Bottom, innerW) + b.BottomRight)

	body := append([]string{top}, lines...)
	body = append(body, bottom)
	return strings.Join(body, "\n"), boxW, boxH, cursor
}

func (m FilterModalModel) borderLine(content string) string {
	bs := m.theme.BorderStrokeActive
	return bs.Render("│") + content + bs.Render("│")
}

func (m FilterModalModel) renderRow(i, innerW int) (string, *tea.Cursor) {
	f := m.rows[i]
	selected := i == m.cursor
	editingRow := m.editing && selected

	base := m.theme.DialogSurface
	if editingRow {
		base = m.theme.RowHighlight
	} else if selected {
		base = m.theme.RowSelected
	}

	gutter := "  "
	if editingRow {
		gutter = "▸ "
	}

	valueW := filterValueCellW(innerW)
	var cursor *tea.Cursor

	columnText := f.Column
	if editingRow && m.segment == segColumn {
		columnText = m.columnInput.View()
		if c := m.columnInput.Cursor(); c != nil {
			cursor = tea.NewCursor(2+c.X, 0)
		}
	} else if columnText == "" {
		columnText = "column"
	}

	op := f.Operator
	if op == "" {
		op = "="
	}

	valueText := filterValueString(f.Value)
	if editingRow && m.segment == segValue {
		if m.typeCat == typeCatBoolean {
			valueText = boolString(m.boolValue)
		} else {
			valueText = m.valueInput.View()
			if c := m.valueInput.Cursor(); c != nil {
				cursor = tea.NewCursor(
					2+filterColumnCellW+filterCellGap+filterOperatorCellW+filterCellGap+c.X,
					0,
				)
			}
		}
	} else if valueText == "" {
		valueText = "value"
	}

	mark := " "
	if selected {
		mark = "×"
	}

	var b strings.Builder
	b.WriteString(base.Render(padCell(gutter, 2)))
	b.WriteString(base.Render(padCell(columnText, filterColumnCellW)))
	b.WriteString(base.Render(strings.Repeat(" ", filterCellGap)))
	if editingRow && m.segment == segOperator {
		b.WriteString(m.theme.CursorCell.Render(padCell(" "+op+" ", filterOperatorCellW)))
	} else {
		b.WriteString(base.Render(padCell(op, filterOperatorCellW)))
	}
	b.WriteString(base.Render(strings.Repeat(" ", filterCellGap)))
	b.WriteString(base.Render(padCell(valueText, valueW)))
	b.WriteString(base.Render(padCell(mark, filterMarkW)))
	return b.String(), cursor
}

func (m FilterModalModel) renderAddRow(innerW int) string {
	text := padCell(" + add filter", innerW)
	if !m.editing && m.cursor >= len(m.rows) {
		return m.theme.RowSelected.Render(text)
	}
	return m.theme.DialogSurface.Render(text)
}

func (m FilterModalModel) suggestionLines(innerW int) []string {
	muted := m.theme.Muted.Inherit(m.theme.DialogSurface)
	highlight := m.theme.CursorCell

	line := func(text string, selected bool) string {
		padded := padCell(text, innerW)
		if selected {
			return highlight.Render(padded)
		}
		return muted.Render(padded)
	}

	switch m.segment {
	case segColumn:
		suggestions := m.columnSuggestions()
		if len(suggestions) == 0 {
			return nil
		}
		return m.windowedSuggestionLines(suggestions, m.colIdx, filterColumnLimit, innerW, "  ")

	case segOperator:
		ops := allowedOps(m.typeCat)
		out := make([]string, 0, len(ops))
		for i, op := range ops {
			marker := "  "
			if i == m.opIdx {
				marker = "✓ "
			}
			out = append(out, line("  "+marker+op, false))
		}
		return out

	default:
		if m.typeCat == typeCatBoolean {
			return nil
		}
		if m.valuesLoading && len(m.values) == 0 {
			return []string{line("  loading values…", false)}
		}
		if len(m.values) == 0 {
			return []string{line("  no sample values  ·  "+typeTip(m.typeCat), false)}
		}
		suggestions := m.valueSuggestions()
		if len(suggestions) == 0 {
			return nil
		}
		valueW := filterValueCellW(innerW)
		truncated := make([]string, len(suggestions))
		for i, v := range suggestions {
			truncated[i] = runewidth.Truncate(v, valueW, "…")
		}
		return m.windowedSuggestionLines(truncated, m.valueIdx, filterValueLimit, innerW, "  ")
	}
}

func (m FilterModalModel) windowedSuggestionLines(items []string, selected, maxShow, innerW int, prefix string) []string {
	muted := m.theme.Muted.Inherit(m.theme.DialogSurface)
	highlight := m.theme.CursorCell

	start := 0
	if selected >= 0 && len(items) > maxShow {
		start = selected - maxShow + 1
		if start < 0 {
			start = 0
		}
		if start > len(items)-maxShow {
			start = len(items) - maxShow
		}
	}
	end := start + maxShow
	if end > len(items) {
		end = len(items)
	}

	lines := make([]string, 0, end-start+1)
	for i := start; i < end; i++ {
		text := padCell(prefix+items[i], innerW)
		if i == selected {
			lines = append(lines, highlight.Render(text))
			continue
		}
		lines = append(lines, muted.Render(text))
	}
	if start > 0 || end < len(items) {
		lines = append(lines, muted.Render(padCell(fmt.Sprintf("  %d–%d of %d", start+1, end, len(items)), innerW)))
	}
	return lines
}

func (m FilterModalModel) statusText() string {
	if m.data == nil || !m.previewReady() {
		return ""
	}
	switch {
	case m.countErr != nil:
		if m.previewManual {
			return "count unavailable · ctrl+r retry"
		}
		return "count unavailable"
	case m.countLoading || m.matchCount == nil:
		if m.previewManual && !m.countLoading {
			return "count paused · ctrl+r count"
		}
		return "counting…"
	case *m.matchCount == 1:
		return "1 row matches"
	default:
		return fmt.Sprintf("%s rows match", formatCount(*m.matchCount))
	}
}

func (m FilterModalModel) footerText() string {
	if !m.editing {
		return "↑↓ row · enter edit · a add · d remove · ctrl+r count · ctrl+s apply · esc cancel"
	}
	hint := "type to filter · ↑↓ choose"
	switch m.segment {
	case segOperator:
		hint = "↑↓ change"
	case segValue:
		if m.typeCat == typeCatBoolean {
			hint = "space toggle · enter done"
		}
	}
	return "tab field · enter next · ctrl+r count · esc done · " + hint
}

// --- Small layout helpers ---

func filterModalInnerWidth(frameW int) int {
	innerW := min(frameW-6, 88)
	if innerW < 44 {
		innerW = 44
	}
	return innerW
}

func filterValueCellW(innerW int) int {
	w := innerW - 2 - filterColumnCellW - filterCellGap - filterOperatorCellW - filterCellGap - filterMarkW
	if w < 4 {
		return 4
	}
	return w
}

// wrapFooter splits a ` · `-separated footer into lines that fit innerW so a
// narrow pane never hides the apply and cancel keys.
func wrapFooter(text string, innerW int) []string {
	var lines []string
	current := ""
	for _, part := range strings.Split(text, " · ") {
		candidate := part
		if current != "" {
			candidate = current + " · " + part
		}
		if lipgloss.Width(candidate) <= innerW {
			current = candidate
			continue
		}
		if current != "" {
			lines = append(lines, current)
		}
		current = part
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

// padCell pads or truncates s to exactly w display cells.
func padCell(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		s = runewidth.Truncate(s, w, "…")
	}
	if gap := w - lipgloss.Width(s); gap > 0 {
		s += strings.Repeat(" ", gap)
	}
	return s
}

func filterValueString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case []byte:
		return string(val)
	default:
		return fmt.Sprint(val)
	}
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
