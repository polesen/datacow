package views_test

import (
	"strings"
	"testing"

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
