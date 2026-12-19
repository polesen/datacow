package views_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func TestHelpOverlayView_WidthZeroRendersEmpty(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	// SetSize never called — width stays 0.
	if got := style.Plain(v.View()); got != "" {
		t.Errorf("width=0 should render empty string, got %q", got)
	}
}

func TestHelpOverlayView_SectionHeadings(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(120, 40)
	out := style.Plain(v.View())
	for _, heading := range []string{"Keybindings", "Navigation", "Data", "Layout", "System", "Table List"} {
		if !strings.Contains(out, heading) {
			t.Errorf("help overlay missing section heading %q", heading)
		}
	}
}

func TestHelpOverlayView_TableListFilterVisible(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(120, 40)
	out := style.Plain(v.View())
	if !strings.Contains(out, "filter tables") {
		t.Error("help overlay should contain 'filter tables' entry for TableListFilter")
	}
}

func TestHelpOverlayView_KeyBindingsVisible(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(120, 40)
	out := style.Plain(v.View())
	// A sample of bindings from each section that must be present.
	for _, key := range []string{"↑", "↓", "?", "L", "z", "q"} {
		if !strings.Contains(out, key) {
			t.Errorf("help overlay missing key %q", key)
		}
	}
}

// The overlay no longer prints its own close line; the app footer carries it in
// every scope. What the overlay must do is show every binding, at every size.
func TestHelpOverlayView_CompleteAt80x24(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(80, 24)
	out := style.Plain(v.View())
	for _, g := range keys.Default().Groups() {
		if !strings.Contains(out, g.Title) {
			t.Errorf("80x24 overlay missing group %q", g.Title)
		}
	}
	if !strings.Contains(out, "save perspective") {
		t.Error("80x24 overlay missing the last group's entries")
	}
}

func TestHelpOverlayView_NarrowWidth(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(40, 30)
	// Should render without panicking and still show section headings.
	out := style.Plain(v.View())
	if !strings.Contains(out, "Navigation") {
		t.Error("narrow-width help overlay should still render section headings")
	}
}

func TestHelpOverlayView_FirstLastPageAndPageSizeVisible(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(120, 40)
	out := style.Plain(v.View())
	for _, want := range []string{"g/home", "first row", "G/end", "last row", "page size"} {
		if !strings.Contains(out, want) {
			t.Errorf("help overlay missing %q", out)
		}
	}
}

func frameLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func findHelpRow(lines []string, key, desc string) (int, int, bool) {
	for i, line := range lines {
		for offset := 0; offset < len(line); {
			rel := strings.Index(line[offset:], key)
			if rel < 0 {
				break
			}
			abs := offset + rel
			if abs > 0 && line[abs-1] != ' ' {
				_, size := utf8.DecodeRuneInString(line[abs:])
				offset = abs + size
				continue
			}
			rest := line[abs+len(key):]
			trimmed := strings.TrimLeft(rest, " ")
			if !strings.HasPrefix(trimmed, desc) {
				_, size := utf8.DecodeRuneInString(line[abs:])
				offset = abs + size
				continue
			}
			after := trimmed[len(desc):]
			if after != "" && !strings.HasPrefix(after, " ") {
				_, size := utf8.DecodeRuneInString(line[abs:])
				offset = abs + size
				continue
			}
			descAbs := abs + len(key) + (len(rest) - len(trimmed))
			return i, lipgloss.Width(line[:descAbs]), true
		}
	}
	return 0, 0, false
}

func cellAt(line string, col int) rune {
	at := 0
	for _, r := range line {
		w := lipgloss.Width(string(r))
		if col < at+w {
			return r
		}
		at += w
	}
	return ' '
}

func TestHelpOverlayView_ScannableAt80x24(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(80, 24)
	out := style.Plain(v.View())
	lines := frameLines(out)

	if len(lines) > 24 {
		t.Errorf("80x24 overlay renders %d lines, want <= 24", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("80x24 line %d is %d cells wide, want <= 80: %q", i, w, line)
		}
	}

	km := keys.Default()
	for _, g := range km.Groups() {
		if want := "▍ " + g.Title; !strings.Contains(out, want) {
			t.Errorf("80x24 overlay missing section heading %q", want)
		}
	}
	if strings.Contains(out, "…") {
		t.Error("80x24 overlay truncates a description with an ellipsis")
	}

	for _, g := range km.Groups() {
		firstDescCol := -1
		var firstKey string
		for _, b := range g.Bindings {
			h := b.Help()
			_, descCol, ok := findHelpRow(lines, h.Key, h.Desc)
			if !ok {
				t.Errorf("80x24 overlay missing binding %q -> %q in group %q", h.Key, h.Desc, g.Title)
				continue
			}
			if firstDescCol < 0 {
				firstDescCol, firstKey = descCol, h.Key
			} else if descCol != firstDescCol {
				t.Errorf("group %q: description for %q starts at column %d, want %d like %q",
					g.Title, h.Key, descCol, firstDescCol, firstKey)
			}
		}
	}

	type headingPos struct {
		line, col int
	}
	byCol := map[int][]headingPos{}
	for _, g := range km.Groups() {
		want := "▍ " + g.Title
		for i, line := range lines {
			idx := strings.Index(line, want)
			if idx < 0 {
				continue
			}
			col := lipgloss.Width(line[:idx])
			byCol[col] = append(byCol[col], headingPos{line: i, col: col})
		}
	}
	for col, positions := range byCol {
		for j := 1; j < len(positions); j++ {
			above := positions[j].line - 1
			if above < 0 {
				continue
			}
			if r := cellAt(lines[above], col); r != ' ' {
				t.Errorf("heading at line %d column %d has no blank separator above (previous line has %q there)",
					positions[j].line, col, r)
			}
		}
	}
}

func TestHelpOverlayView_ScannableAt40x30(t *testing.T) {
	v := views.NewHelpOverlayView(testTheme(), keys.Default())
	v.SetSize(40, 30)
	out := style.Plain(v.View())
	if !strings.Contains(out, "Navigation") {
		t.Error("40x30 overlay should still show Navigation")
	}
	lines := frameLines(out)
	if len(lines) > 30 {
		t.Errorf("40x30 overlay renders %d lines, want <= 30", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 40 {
			t.Errorf("40x30 line %d is %d cells wide, want <= 40: %q", i, w, line)
		}
	}
}
