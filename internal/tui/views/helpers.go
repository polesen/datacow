package views

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/tui/style"
)

// newInput builds a text input that leaves the cursor to the terminal.
func newInput() textinput.Model {
	ti := textinput.New()
	ti.SetVirtualCursor(false)
	return ti
}

func newTextarea() textarea.Model {
	ta := textarea.New()
	ta.SetVirtualCursor(false)
	return ta
}

// OffsetCursor returns a copy of c shifted by dx, dy, or nil when c is nil.
func OffsetCursor(c *tea.Cursor, dx, dy int) *tea.Cursor {
	if c == nil {
		return nil
	}
	out := *c
	out.X += dx
	out.Y += dy
	return &out
}

// centerGap is the leading space lipgloss.Place leaves when it centres content
// of contentSize inside a frame of frameSize.
func centerGap(frameSize, contentSize int) int {
	if gap := frameSize - contentSize; gap > 0 {
		return gap / 2
	}
	return 0
}

// centerGapInBlock is the leading space lipgloss.JoinVertical(Center) leaves
// when it centres a line of contentSize inside a block of blockSize.
func centerGapInBlock(blockSize, contentSize int) int {
	if gap := blockSize - contentSize; gap > 0 {
		return (gap + 1) / 2
	}
	return 0
}

// centeredPanelWidth is the width of a dialog's input line, which is a border
// on each side around the wider of the inner width and the input itself. A
// focused placeholder can be wider than the panel, and the line then sets the
// block width lipgloss centres.
func centeredPanelWidth(panelW int, inputView string) int {
	return 2 + max(panelW-2, lipgloss.Width(inputView))
}

// overlayFrame places fg over bg at (x, y), keeping the background cells to the
// left and right of each overlaid line. Both strings are styled, so the cuts go
// through ansi.Cut rather than byte offsets.
func overlayFrame(bg, fg string, x, y int) string {
	bgLines := strings.Split(bg, "\n")
	for i, line := range strings.Split(fg, "\n") {
		row := y + i
		if row < 0 || row >= len(bgLines) {
			continue
		}
		fgW := lipgloss.Width(line)
		bgW := lipgloss.Width(bgLines[row])
		left := ansi.Cut(bgLines[row], 0, x)
		right := ansi.Cut(bgLines[row], x+fgW, bgW)
		bgLines[row] = left + line + right
	}
	return strings.Join(bgLines, "\n")
}

// formatFilterLabel formats a filter as a human-readable string, e.g.
// "status = 'active'" or "price > 100".
// String values are wrapped in single quotes; numbers and booleans are not.
func formatFilterLabel(f dataset.Filter) string {
	v := fmt.Sprintf("%v", f.Value)
	if v != "true" && v != "false" {
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			v = "'" + v + "'"
		}
	}
	return f.Column + " " + f.Operator + " " + v
}

func newSpinner(t *style.Theme) spinner.Model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = t.Progress
	return sp
}

func formatCount(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	start := len(s) % 3
	if start > 0 {
		b.WriteString(s[:start])
	}
	for i := start; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
