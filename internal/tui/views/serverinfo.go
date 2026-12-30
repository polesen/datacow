package views

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/db"
	tkeys "github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

// ServerInfoModel displays what the database server reports about itself.
// It mirrors TableInfoModel, but the full settings list is long, so the
// body scrolls with the Up and Down keys.
type ServerInfoModel struct {
	theme    *style.Theme
	keys     tkeys.Map
	info     *db.ServerInfo // nil = not yet loaded
	err      error
	loading  bool
	width    int
	height   int
	spinChar string
	offset   int
}

type serverInfoLoadedMsg struct {
	info db.ServerInfo
	err  error
}

// NewServerInfoModel returns a ServerInfoModel in the loading state.
func NewServerInfoModel(t *style.Theme, k tkeys.Map) ServerInfoModel {
	return ServerInfoModel{theme: t, keys: k, loading: true}
}

// SetSize updates the display dimensions.
func (m *ServerInfoModel) SetSize(w, h int) {
	m.width = w
	m.height = h
}

// SetSpinChar updates the spinner character shown while loading.
func (m *ServerInfoModel) SetSpinChar(s string) {
	m.spinChar = s
}

// Load fires a tea.Cmd that fetches server info via client. If client does
// not implement ServerInfoProvider the error is delivered immediately.
func (m ServerInfoModel) Load(client db.Client) tea.Cmd {
	return func() tea.Msg {
		provider, ok := client.(db.ServerInfoProvider)
		if !ok {
			return serverInfoLoadedMsg{err: fmt.Errorf("server info not available for this database type")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		info, err := provider.ServerInfo(ctx)
		return serverInfoLoadedMsg{info: info, err: err}
	}
}

// Update handles the loaded message and Up/Down scrolling.
func (m ServerInfoModel) Update(msg tea.Msg) (ServerInfoModel, tea.Cmd) {
	switch msg := msg.(type) {
	case serverInfoLoadedMsg:
		m.loading = false
		m.offset = 0
		if msg.err != nil {
			m.err = msg.err
		} else {
			info := msg.info
			m.info = &info
		}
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
		}
	}
	return m, nil
}

// View renders the server info screen.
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
		body := m.bodyLines()
		offset := m.offset
		if max := m.maxOffsetFor(len(body)); offset > max {
			offset = max
		}
		end := offset + m.visibleBodyLines()
		if end > len(body) {
			end = len(body)
		}
		for _, line := range body[offset:end] {
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n")
	if m.info != nil && m.maxOffset() > 0 {
		sb.WriteString(m.theme.Muted.Render("  I, ↑/↓ or esc   close"))
	} else {
		sb.WriteString(m.theme.Muted.Render("  I or esc   close"))
	}

	return lipgloss.NewStyle().
		Width(m.width).
		Height(m.height).
		Render(sb.String())
}

// visibleBodyLines is the number of body lines that fit under the title
// block (blank, heading, blank) and above the hint line.
func (m ServerInfoModel) visibleBodyLines() int {
	visible := m.height - 4
	if visible < 1 {
		return 1
	}
	return visible
}

func (m ServerInfoModel) maxOffset() int {
	return m.maxOffsetFor(len(m.bodyLines()))
}

func (m ServerInfoModel) maxOffsetFor(bodyLen int) int {
	max := bodyLen - m.visibleBodyLines()
	if max < 0 {
		return 0
	}
	return max
}

// bodyLines renders the loaded info as one display line per entry.
// Long values are truncated to the width so the line arithmetic stays one
// row per entry.
func (m ServerInfoModel) bodyLines() []string {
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
