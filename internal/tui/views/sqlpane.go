package views

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

// SQLPaneModel renders recent query history in a compact bottom strip.
type SQLPaneModel struct {
	theme    *style.Theme
	queryLog *db.QueryLog
	cursor   int
	focused  bool
	width    int
	height   int
	keys     keys.Map
}

// NewSQLPaneModel returns a SQLPaneModel backed by the given log.
func NewSQLPaneModel(t *style.Theme, k keys.Map, ql *db.QueryLog) SQLPaneModel {
	return SQLPaneModel{theme: t, keys: k, queryLog: ql}
}

// SetFocused returns a copy with the focused flag set. Used at render time.
func (m SQLPaneModel) SetFocused(f bool) SQLPaneModel {
	m.focused = f
	return m
}

// Update handles window resizes and, when focused, up/down cursor navigation.
func (m SQLPaneModel) Update(msg tea.Msg) (SQLPaneModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyPressMsg:
		_, history := m.queryLog.Snapshot()
		switch {
		case key.Matches(msg, m.keys.Up):
			if m.cursor > 0 {
				m.cursor--
			}
		case key.Matches(msg, m.keys.Down):
			if m.cursor < len(history)-1 {
				m.cursor++
			}
		}
	}
	return m, nil
}

// View renders the SQL pane content (without its outer border — the App applies that).
func (m SQLPaneModel) View() string {
	if m.queryLog == nil || m.width == 0 {
		return ""
	}

	running, history := m.queryLog.Snapshot()

	maxCursor := len(history) - 1
	if m.cursor > maxCursor && maxCursor >= 0 {
		m.cursor = maxCursor
	}

	// Reserve space for: 3-space prefix + 9-char timestamp + 8-char duration + 12-char label + 3 separators.
	sqlW := m.width - 31
	if sqlW < 10 {
		sqlW = 10
	}

	var lines []string

	for _, e := range running {
		if len(lines) >= m.height {
			break
		}
		line := fmt.Sprintf(" ⠸ %-8s %-12s %s",
			formatDuration(e.Duration),
			truncate(e.Label, 12),
			truncate(e.SQL, sqlW),
		)
		lines = append(lines, m.theme.StatusKey.Render(line))
	}

	// Oldest-first: iterate from the end of history (oldest) to index 0 (newest),
	// so each appended line is more recent — newest ends up at the bottom (live-feed style).
	for i := len(history) - 1; i >= 0; i-- {
		if len(lines) >= m.height {
			break
		}
		e := history[i]
		displayPos := len(history) - 1 - i
		ts := e.StartedAt.Format("15:04:05")
		line := fmt.Sprintf("   %s %-8s %-12s %s",
			ts,
			formatDuration(e.Duration),
			truncate(e.Label, 12),
			truncate(e.SQL, sqlW),
		)
		if m.focused && displayPos == m.cursor {
			lines = append(lines, m.theme.RowSelected.Width(m.width).Render(line))
		} else if e.Error != nil {
			lines = append(lines, m.theme.Error.Render(line))
		} else {
			lines = append(lines, m.theme.StatusDesc.Render(line))
		}
	}

	if len(lines) == 0 {
		lines = append(lines, m.theme.Muted.Render("  (no queries yet)"))
	}

	content := strings.Join(lines, "\n")
	return m.theme.Content.Width(m.width).Height(m.height).Render(content)
}
