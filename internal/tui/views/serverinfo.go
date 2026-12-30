package views

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/db"
	tkeys "github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

const serverInfoChromeLines = 5

type serverInfoLineKind int

const (
	serverInfoLineRow serverInfoLineKind = iota
	serverInfoLineHeader
	serverInfoLineBlank
)

type serverInfoLine struct {
	plain    string
	rendered string
	kind     serverInfoLineKind
	section  string
}

type ServerInfoModel struct {
	theme           *style.Theme
	keys            tkeys.Map
	info            *db.ServerInfo
	err             error
	loading         bool
	width           int
	height          int
	spinChar        string
	offset          int
	lines           []serverInfoLine
	body            []serverInfoLine
	bodyCount       int
	filterInput     textinput.Model
	filterInputOpen bool
	filterQuery     string
}

// ServerInfoLoadedMsg carries the result of a ServerInfo load. The App routes
// it to the model regardless of the current screen.
type ServerInfoLoadedMsg struct {
	info db.ServerInfo
	err  error
}

func NewServerInfoModel(t *style.Theme, k tkeys.Map) ServerInfoModel {
	ti := newInput()
	ti.Prompt = "/"
	ti.Placeholder = "search…"
	ti.CharLimit = 100
	return ServerInfoModel{theme: t, keys: k, loading: true, filterInput: ti}
}

func (m *ServerInfoModel) SetSize(w, h int) {
	m.width = w
	m.height = h
	m.filterInput.SetWidth(max(1, m.width-2))
	m.recomputeBody()
}

func (m *ServerInfoModel) recomputeBody() {
	m.lines = m.buildBodyLines()
	m.body = m.filteredLines()
	m.bodyCount = len(m.body)
	if max := m.maxOffset(); m.offset > max {
		m.offset = max
	}
}

func (m ServerInfoModel) filteredLines() []serverInfoLine {
	if m.filterQuery == "" {
		return m.lines
	}
	q := strings.ToLower(m.filterQuery)
	matchedSections := map[string]bool{}
	for _, line := range m.lines {
		if line.kind == serverInfoLineRow && strings.Contains(strings.ToLower(line.plain), q) {
			matchedSections[line.section] = true
		}
	}
	var out []serverInfoLine
	for _, line := range m.lines {
		switch line.kind {
		case serverInfoLineRow:
			if strings.Contains(strings.ToLower(line.plain), q) {
				out = append(out, line)
			}
		case serverInfoLineHeader:
			if matchedSections[line.section] {
				out = append(out, line)
			}
		}
	}
	return out
}

func (m ServerInfoModel) matchCounts() (matched, total int) {
	for _, line := range m.lines {
		if line.kind != serverInfoLineRow {
			continue
		}
		total++
		if m.filterQuery != "" && strings.Contains(strings.ToLower(line.plain), strings.ToLower(m.filterQuery)) {
			matched++
		}
	}
	return matched, total
}

func (m ServerInfoModel) noMatches() bool {
	if m.filterQuery == "" {
		return false
	}
	matched, _ := m.matchCounts()
	return matched == 0
}

func (m *ServerInfoModel) SetSpinChar(s string) {
	m.spinChar = s
}

func (m ServerInfoModel) Load(client db.Client) tea.Cmd {
	return func() tea.Msg {
		provider, ok := client.(db.ServerInfoProvider)
		if !ok {
			return ServerInfoLoadedMsg{err: db.ErrServerInfoUnsupported}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		info, err := provider.ServerInfo(ctx)
		return ServerInfoLoadedMsg{info: info, err: err}
	}
}

func (m ServerInfoModel) Update(msg tea.Msg) (ServerInfoModel, tea.Cmd) {
	switch msg := msg.(type) {
	case ServerInfoLoadedMsg:
		m.loading = false
		m.offset = 0
		if msg.err != nil {
			m.err = msg.err
		} else {
			info := msg.info
			m.info = &info
		}
		m.recomputeBody()
	case tea.KeyPressMsg:
		if m.filterInputOpen {
			switch {
			case key.Matches(msg, m.keys.Back):
				m.filterQuery = ""
				m.filterInput.SetValue("")
				m.filterInput.Blur()
				m.filterInputOpen = false
				m.offset = 0
				m.recomputeBody()
				return m, nil
			case msg.Code == tea.KeyEnter:
				m.filterQuery = m.filterInput.Value()
				m.filterInputOpen = false
				m.filterInput.Blur()
				return m, nil
			case msg.Code == tea.KeyUp:
				if m.offset > 0 {
					m.offset--
				}
				return m, nil
			case msg.Code == tea.KeyDown:
				if m.offset < m.maxOffset() {
					m.offset++
				}
				return m, nil
			default:
				var cmd tea.Cmd
				m.filterInput, cmd = m.filterInput.Update(msg)
				if newQuery := m.filterInput.Value(); newQuery != m.filterQuery {
					m.filterQuery = newQuery
					m.offset = 0
					m.recomputeBody()
				}
				return m, cmd
			}
		}
		switch {
		case key.Matches(msg, m.keys.LocalSearch):
			if m.info != nil {
				m.filterInput.SetValue(m.filterQuery)
				m.filterInput.CursorEnd()
				m.filterInputOpen = true
				cmd := m.filterInput.Focus()
				return m, cmd
			}
		case key.Matches(msg, m.keys.Back):
			if m.filterQuery != "" {
				m.filterQuery = ""
				m.filterInput.SetValue("")
				m.filterInput.Blur()
				m.offset = 0
				m.recomputeBody()
				return m, nil
			}
		case key.Matches(msg, m.keys.Up):
			if m.offset > 0 {
				m.offset--
			}
		case key.Matches(msg, m.keys.Down):
			if m.offset < m.maxOffset() {
				m.offset++
			}
		case key.Matches(msg, m.keys.FirstPage):
			m.offset = 0
		case key.Matches(msg, m.keys.LastPage):
			m.offset = m.maxOffset()
		case key.Matches(msg, m.keys.PrevPage):
			m.offset -= m.visibleBodyLines()
			if m.offset < 0 {
				m.offset = 0
			}
		case key.Matches(msg, m.keys.NextPage):
			m.offset += m.visibleBodyLines()
			if max := m.maxOffset(); m.offset > max {
				m.offset = max
			}
		}
	}
	return m, nil
}

func (m ServerInfoModel) View() string {
	if m.width == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\n ")
	sb.WriteString(m.theme.ColHeader.Render("Server Info"))
	sb.WriteString("\n\n")

	switch {
	case m.loading:
		sb.WriteString(" ")
		sb.WriteString(m.spinChar)
		sb.WriteString(" loading…\n")

	case m.err != nil:
		sb.WriteString(" ")
		sb.WriteString(m.theme.Error.Render(m.err.Error()))
		sb.WriteString("\n")

	case m.info != nil:
		if m.noMatches() {
			sb.WriteString(m.theme.Muted.Render(fmt.Sprintf("  no matches for %q", m.filterQuery)))
			sb.WriteString("\n")
		} else {
			for _, line := range m.visibleLines() {
				sb.WriteString(line.rendered)
				sb.WriteString("\n")
			}
		}
	}

	sb.WriteString("\n")
	switch {
	case m.filterInputOpen:
		sb.WriteString(m.theme.FilterBar.Width(m.width).Render(" " + m.filterInput.View()))
	case m.filterQuery != "":
		matched, total := m.matchCounts()
		sb.WriteString(m.theme.FilterBarHeld.Width(m.width).Render(
			fmt.Sprintf("/ %q  %d/%d  ·  / edit  ·  esc clear", m.filterQuery, matched, total)))
	default:
		sb.WriteString(m.theme.Muted.Render(m.closeHint()))
	}

	return lipgloss.NewStyle().
		Width(m.width).
		Height(m.height).
		Render(sb.String())
}

func (m ServerInfoModel) closeHint() string {
	server := m.keys.ServerInfo.Help().Key
	if server == "" {
		server = "I"
	}
	if m.info != nil && m.maxOffset() > 0 {
		return fmt.Sprintf("  %s, %s or esc   close", server, m.scrollGlyphs())
	}
	return fmt.Sprintf("  %s or esc   close", server)
}

func (m ServerInfoModel) scrollGlyphs() string {
	up := m.keys.Up.Help().Key
	down := m.keys.Down.Help().Key
	if up == "" || down == "" {
		return "↑/↓"
	}
	upRune, _ := utf8.DecodeRuneInString(up)
	downRune, _ := utf8.DecodeRuneInString(down)
	return string(upRune) + "/" + string(downRune)
}

func (m ServerInfoModel) visibleBodyLines() int {
	visible := m.height - serverInfoChromeLines
	if visible < 1 {
		return 1
	}
	return visible
}

func (m ServerInfoModel) maxOffset() int {
	max := m.bodyCount - m.visibleBodyLines()
	if max < 0 {
		return 0
	}
	return max
}

func (m ServerInfoModel) visibleLines() []serverInfoLine {
	offset := m.offset
	if max := m.maxOffset(); offset > max {
		offset = max
	}
	end := offset + m.visibleBodyLines()
	if end > m.bodyCount {
		end = m.bodyCount
	}
	if offset > end {
		offset = end
	}
	return m.body[offset:end]
}

// FilterActive reports whether a filter query is currently set.
func (m ServerInfoModel) FilterActive() bool { return m.filterQuery != "" }

// FilterInputActive reports whether the filter text input is currently focused.
func (m ServerInfoModel) FilterInputActive() bool { return m.filterInputOpen }

// InputCursor sits on the bottom filter bar. The X offset covers the
// FilterBar padding and the leading space before the input. The Y index is
// 4 plus the number of rendered body lines (line 0 blank, line 1 title,
// line 2 blank, then the body, a blank line, and the bar).
func (m ServerInfoModel) InputCursor() *tea.Cursor {
	if m.width == 0 || !m.filterInputOpen {
		return nil
	}
	n := len(m.visibleLines())
	if m.noMatches() {
		n = 1
	}
	return OffsetCursor(m.filterInput.Cursor(), 2, 4+n)
}

func (m ServerInfoModel) buildBodyLines() []serverInfoLine {
	if m.info == nil {
		return nil
	}
	info := m.info
	const labelW = 18
	var lines []serverInfoLine

	writeRow := func(label, value string) {
		maxValue := m.width - labelW - 3
		if maxValue < 0 {
			maxValue = 0
		}
		plain := fmt.Sprintf(" %-*s %s", labelW, label, value)
		rendered := " " + m.theme.StatusKey.Render(fmt.Sprintf("%-*s", labelW, label)) + " " + truncate(value, maxValue)
		lines = append(lines, serverInfoLine{
			plain: plain, rendered: rendered, kind: serverInfoLineRow, section: "",
		})
	}

	if product := strings.TrimSpace(info.Variant + " " + info.Version); product != "" {
		writeRow("Server", product)
	}
	if info.Database != "" {
		writeRow("Database", info.Database)
	}
	if info.CurrentUser != "" {
		writeRow("User", info.CurrentUser)
	}
	if info.Encoding != "" {
		writeRow("Encoding", info.Encoding)
	}
	if info.Collation != "" {
		writeRow("Collation", info.Collation)
	}
	if info.TimeZone != "" {
		writeRow("Time zone", info.TimeZone)
	}
	if info.SystemTimeZone != "" {
		writeRow("System time zone", info.SystemTimeZone)
	}

	if len(info.Extensions) > 0 {
		lines = append(lines, serverInfoLine{kind: serverInfoLineBlank})
		lines = append(lines, serverInfoLine{
			plain: " Extensions", rendered: " " + m.theme.ColHeader.Render("Extensions"),
			kind: serverInfoLineHeader, section: "Extensions",
		})
		for _, ext := range info.Extensions {
			line := "  " + ext.Name
			if ext.Version != "" {
				line += " " + ext.Version
			}
			if ext.Description != "" {
				line += " — " + ext.Description
			}
			lines = append(lines, serverInfoLine{
				plain: line, rendered: truncate(line, m.maxLineWidth()),
				kind: serverInfoLineRow, section: "Extensions",
			})
		}
	}

	if len(info.Settings) > 0 {
		lines = append(lines, serverInfoLine{kind: serverInfoLineBlank})
		lines = append(lines, serverInfoLine{
			plain: " Settings", rendered: " " + m.theme.ColHeader.Render("Settings"),
			kind: serverInfoLineHeader, section: "Settings",
		})
		for _, setting := range info.Settings {
			line := "  " + setting.Name
			if setting.Value != "" {
				line += " = " + setting.Value
			}
			if setting.Unit != "" {
				line += " " + setting.Unit
			}
			if setting.Scope != "" {
				line += " [" + string(setting.Scope) + "]"
			}
			lines = append(lines, serverInfoLine{
				plain: line, rendered: truncate(line, m.maxLineWidth()),
				kind: serverInfoLineRow, section: "Settings",
			})
		}
	}
	return lines
}

func (m ServerInfoModel) maxLineWidth() int {
	if m.width <= 2 {
		return 0
	}
	return m.width - 2
}
