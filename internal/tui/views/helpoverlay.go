package views

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	tkeys "github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

// HelpOverlayView renders the full-screen keybinding reference.
type HelpOverlayView struct {
	theme  *style.Theme
	keys   tkeys.Map
	width  int
	height int
}

// NewHelpOverlayView constructs a HelpOverlayView with the given key map.
func NewHelpOverlayView(t *style.Theme, k tkeys.Map) HelpOverlayView {
	return HelpOverlayView{theme: t, keys: k}
}

// SetSize updates the view dimensions.
func (v *HelpOverlayView) SetSize(w, h int) {
	v.width = w
	v.height = h
}

type helpItem struct {
	title string
	key   key.Binding
}

// View renders every binding as a columnar list. The column count is chosen so
// the whole reference fits the terminal height: a fixed two-up grid needs 31
// rows, which clips on a 24-row screen.
func (v *HelpOverlayView) View() string {
	if v.width == 0 || v.height == 0 {
		return ""
	}

	var items []helpItem
	for _, g := range v.keys.Groups() {
		items = append(items, helpItem{title: g.Title})
		for _, b := range g.Bindings {
			items = append(items, helpItem{key: b})
		}
	}

	cols := v.width / 40
	if cols < 2 {
		cols = 2
	}
	for cols < 6 && (len(items)+cols-1)/cols+1 > v.height {
		cols++
	}

	colW := v.width / cols
	per := (len(items) + cols - 1) / cols

	var sb strings.Builder
	sb.WriteString(v.theme.HeaderTitle.Render(" Keybindings"))
	sb.WriteString("\n")
	for row := 0; row < per; row++ {
		line := make([]string, 0, cols)
		for c := 0; c < cols; c++ {
			cell := ""
			if i := c*per + row; i < len(items) {
				cell = v.renderItem(items[i], colW)
			}
			if pad := colW - lipgloss.Width(cell); pad > 0 {
				cell += strings.Repeat(" ", pad)
			}
			line = append(line, cell)
		}
		sb.WriteString(strings.TrimRight(strings.Join(line, ""), " "))
		sb.WriteString("\n")
	}

	return lipgloss.NewStyle().Width(v.width).Height(v.height).Render(sb.String())
}

// renderItem draws one group heading or one "key desc" pair inside colW cells.
// The description is shortened, never the key, so a narrow column still shows
// which key does the thing.
func (v *HelpOverlayView) renderItem(it helpItem, colW int) string {
	if it.title != "" {
		return v.theme.ColHeader.Render(it.title)
	}
	h := it.key.Help()
	desc := h.Desc
	room := colW - lipgloss.Width(h.Key) - 1
	if room < 1 {
		return v.theme.StatusKey.Render(h.Key)
	}
	desc = fitDesc(desc, room)
	return v.theme.StatusKey.Render(h.Key) + v.theme.StatusDesc.Render(" "+desc)
}

// fitDesc shortens s to w cells, marking the cut.
func fitDesc(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes)+"…") > w {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}
