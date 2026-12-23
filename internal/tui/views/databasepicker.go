package views

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"

	"github.com/polesen/datacow/internal/tui/style"
)

const databaseScopeMaxVisible = 12

// DatabaseScopeSelectedMsg is emitted when the user picks a database scope.
// An empty Scope means all databases and schemas.
type DatabaseScopeSelectedMsg struct {
	Scope string
}

type databaseScopeEntry struct {
	scope string
	label string
	count int
}

// DatabasePickerModel is the floating dialog opened with d in the table list.
type DatabasePickerModel struct {
	theme        *style.Theme
	entries      []databaseScopeEntry
	currentScope string
	input        textinput.Model
	filtered     []databaseScopeEntry
	cursor       int
	scrollOffset int
	width        int
	height       int
}

// NewDatabasePickerModel lists All plus each group with its table count.
func NewDatabasePickerModel(t *style.Theme, groups []TableGroup, currentScope string, total int) DatabasePickerModel {
	ti := newInput()
	ti.Placeholder = "filter…"
	ti.Prompt = "> "
	ti.CharLimit = 100

	entries := make([]databaseScopeEntry, 0, len(groups)+1)
	entries = append(entries, databaseScopeEntry{scope: "", label: "All databases/schemas", count: total})
	for _, g := range groups {
		entries = append(entries, databaseScopeEntry{scope: g.Name, label: g.Name, count: g.Count})
	}

	m := DatabasePickerModel{
		theme:        t,
		entries:      entries,
		currentScope: currentScope,
		input:        ti,
	}
	m.filtered = entries
	m.cursor = m.currentScopeIndex()
	return m
}

func (m DatabasePickerModel) currentScopeIndex() int {
	for i, e := range m.entries {
		if e.scope == m.currentScope {
			return i
		}
	}
	return 0
}

// Focus clears the input and places the cursor on the current scope entry.
func (m DatabasePickerModel) Focus() (DatabasePickerModel, tea.Cmd) {
	m.input.SetValue("")
	m.filtered = m.entries
	m.cursor = m.currentScopeIndex()
	m.scrollOffset = 0
	m = m.ensureCursorVisible()
	cmd := m.input.Focus()
	return m, cmd
}

// Update implements tea.Model for DatabasePickerModel.
func (m DatabasePickerModel) Update(msg tea.Msg) (DatabasePickerModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		panelW := m.panelW()
		m.input.SetWidth(panelW - 2 - 2)
		return m, nil

	case tea.KeyPressMsg:
		switch {
		case msg.Code == tea.KeyUp || msg.String() == "k":
			if m.cursor > 0 {
				m.cursor--
				m = m.ensureCursorVisible()
			}
			return m, nil

		case msg.Code == tea.KeyDown || msg.String() == "j":
			if m.cursor < len(m.filtered)-1 {
				m.cursor++
				m = m.ensureCursorVisible()
			}
			return m, nil

		case msg.Code == tea.KeyEnter:
			if m.cursor < len(m.filtered) {
				scope := m.filtered[m.cursor].scope
				return m, func() tea.Msg { return DatabaseScopeSelectedMsg{Scope: scope} }
			}
			return m, nil

		default:
			var tiCmd tea.Cmd
			m.input, tiCmd = m.input.Update(msg)
			m.filtered = m.applyFilter(m.input.Value())
			m.cursor = 0
			m.scrollOffset = 0
			return m, tiCmd
		}
	}
	return m, nil
}

func (m DatabasePickerModel) applyFilter(q string) []databaseScopeEntry {
	if q == "" {
		return m.entries
	}
	lower := strings.ToLower(q)
	var result []databaseScopeEntry
	for _, e := range m.entries {
		if strings.Contains(strings.ToLower(e.label), lower) {
			result = append(result, e)
		}
	}
	return result
}

const databaseScopeFooter = "esc close  ↵ select  ↑↓ move"

// InputCursor sits on the panel's second line, centred with it.
func (m DatabasePickerModel) InputCursor() *tea.Cursor {
	if m.width == 0 || m.height == 0 {
		return nil
	}
	panelW := m.panelW()
	lineW := centeredPanelWidth(panelW, m.input.View())
	blockW := max(panelW, lipgloss.Width(databaseScopeFooter), lineW)
	x := centerGap(m.width, blockW) + centerGapInBlock(blockW, lineW) + 1
	y := centerGap(m.height, m.panelHeight()+1) + 1
	return OffsetCursor(m.input.Cursor(), x, y)
}

func (m DatabasePickerModel) panelHeight() int {
	return 4 + m.bodyLineCount()
}

func (m DatabasePickerModel) bodyLineCount() int {
	if len(m.filtered) == 0 {
		return 1
	}
	return min(m.scrollOffset+databaseScopeMaxVisible, len(m.filtered)) - m.scrollOffset
}

// View renders the floating picker centered in the terminal.
func (m DatabasePickerModel) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}

	panelW := m.panelW()
	innerW := panelW - 2

	b := lipgloss.RoundedBorder()
	bs := m.theme.BorderStrokeActive

	titleText := m.theme.PanelTitleActive.Render(" Database ")
	titleW := lipgloss.Width(titleText)
	leftDashes := 1
	rightDashes := innerW - titleW - leftDashes
	if rightDashes < 0 {
		rightDashes = 0
	}
	topLine := bs.Render(b.TopLeft+strings.Repeat(b.Top, leftDashes)) +
		titleText +
		bs.Render(strings.Repeat(b.Top, rightDashes)+b.TopRight)

	inputView := m.input.View()
	inputDispW := lipgloss.Width(inputView)
	inputPad := innerW - inputDispW
	if inputPad < 0 {
		inputPad = 0
	}
	inputLine := bs.Render(b.Left) + inputView + strings.Repeat(" ", inputPad) + bs.Render(b.Right)

	divider := bs.Render(b.MiddleLeft + strings.Repeat(b.Top, innerW) + b.MiddleRight)

	var bodyLines []string
	if len(m.filtered) == 0 {
		bodyLines = append(bodyLines, wrapRow(b, bs, m.theme.Muted.Render("  (no matches)"), innerW))
	} else {
		end := m.scrollOffset + databaseScopeMaxVisible
		if end > len(m.filtered) {
			end = len(m.filtered)
		}
		for i := m.scrollOffset; i < end; i++ {
			row := m.renderRow(m.filtered[i], i == m.cursor, innerW)
			bodyLines = append(bodyLines, wrapRow(b, bs, row, innerW))
		}
	}

	bottomLine := bs.Render(b.BottomLeft + strings.Repeat(b.Bottom, innerW) + b.BottomRight)

	parts := make([]string, 0, 3+len(bodyLines)+1)
	parts = append(parts, topLine, inputLine, divider)
	parts = append(parts, bodyLines...)
	parts = append(parts, bottomLine)
	panel := strings.Join(parts, "\n")

	footer := m.theme.Muted.Render(databaseScopeFooter)

	panelAndFooter := lipgloss.JoinVertical(lipgloss.Center, panel, footer)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, panelAndFooter)
}

func (m DatabasePickerModel) panelW() int {
	return min(max(m.width-4, 20), 72)
}

func (m DatabasePickerModel) renderRow(e databaseScopeEntry, selected bool, innerW int) string {
	const prefix = 2
	count := fmt.Sprintf("%d", e.count)
	gap := 2
	labelW := innerW - prefix - gap - len(count)
	if labelW < 1 {
		labelW = 1
	}
	label := runewidth.FillRight(runewidth.Truncate(e.label, labelW, "…"), labelW)
	if selected {
		line := strings.Repeat(" ", prefix) + label + strings.Repeat(" ", gap) + count
		return m.theme.RowSelected.Width(innerW).Render(line)
	}
	return strings.Repeat(" ", prefix) + label + strings.Repeat(" ", gap) + m.theme.Muted.Render(count)
}

func (m DatabasePickerModel) ensureCursorVisible() DatabasePickerModel {
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	} else if m.cursor >= m.scrollOffset+databaseScopeMaxVisible {
		m.scrollOffset = m.cursor - databaseScopeMaxVisible + 1
	}
	return m
}
