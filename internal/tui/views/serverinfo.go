package views

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/db"
	tkeys "github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

const serverInfoChromeLines = 5

type ServerInfoModel struct {
	theme     *style.Theme
	keys      tkeys.Map
	info      *db.ServerInfo
	err       error
	loading   bool
	width     int
	height    int
	spinChar  string
	offset    int
	body      []string
	bodyCount int
}

// ServerInfoLoadedMsg carries the result of a ServerInfo load. The App routes
// it to the model regardless of the current screen.
type ServerInfoLoadedMsg struct {
	info db.ServerInfo
	err  error
}

func NewServerInfoModel(t *style.Theme, k tkeys.Map) ServerInfoModel {
	return ServerInfoModel{theme: t, keys: k, loading: true}
}

func (m *ServerInfoModel) SetSize(w, h int) {
	m.width = w
	m.height = h
	m.recomputeBody()
}

func (m *ServerInfoModel) recomputeBody() {
	m.body = m.buildBodyLines()
	m.bodyCount = len(m.body)
	if max := m.maxOffset(); m.offset > max {
		m.offset = max
	}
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
		switch {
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
		offset := m.offset
		if max := m.maxOffset(); offset > max {
			offset = max
		}
		end := offset + m.visibleBodyLines()
		if end > m.bodyCount {
			end = m.bodyCount
		}
		for _, line := range m.body[offset:end] {
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n")
	sb.WriteString(m.theme.Muted.Render(m.closeHint()))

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

func (m ServerInfoModel) buildBodyLines() []string {
	if m.info == nil {
		return nil
	}
	info := m.info
	const labelW = 18
	var lines []string

	writeRow := func(label, value string) {
		maxValue := m.width - labelW - 3
		if maxValue < 0 {
			maxValue = 0
		}
		lines = append(lines,
			" "+m.theme.StatusKey.Render(fmt.Sprintf("%-*s", labelW, label))+" "+truncate(value, maxValue))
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
		lines = append(lines, "")
		lines = append(lines, " "+m.theme.ColHeader.Render("Extensions"))
		for _, ext := range info.Extensions {
			line := "  " + ext.Name
			if ext.Version != "" {
				line += " " + ext.Version
			}
			if ext.Description != "" {
				line += " — " + ext.Description
			}
			lines = append(lines, truncate(line, m.maxLineWidth()))
		}
	}

	if len(info.Settings) > 0 {
		lines = append(lines, "")
		lines = append(lines, " "+m.theme.ColHeader.Render("Settings"))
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
			lines = append(lines, truncate(line, m.maxLineWidth()))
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
