package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

// The bar must never draw past the terminal, at any scope or width, no matter
// how long the status text on the left is.
func TestFooterFitsEveryScope(t *testing.T) {
	k := keys.Default()
	long := strings.Repeat("wide status text ", 10)
	for _, scope := range keys.AllScopes() {
		for _, w := range []int{30, 40, 60, 80, 120, 200} {
			for _, left := range []string{"", "alerts page 1/1", long} {
				a := &App{theme: style.New(true), keys: k, width: w}
				bar := a.renderFooter(scope, left)
				if got := lipgloss.Width(bar); got > w {
					t.Errorf("scope %d width %d left %d: bar is %d cells:\n%s",
						scope, w, len(left), got, style.Plain(bar))
				}
				if got := lipgloss.Height(bar); got != 1 {
					t.Errorf("scope %d width %d left %d: bar is %d lines, want 1:\n%s",
						scope, w, len(left), got, style.Plain(bar))
				}
			}
		}
	}
}

// Quit and the way to the full reference survive at every width, because both
// are how a user gets unstuck.
func TestFooterAlwaysShowsQuitAndHelp(t *testing.T) {
	k := keys.Default()
	for _, scope := range keys.AllScopes() {
		if scope == keys.ScopeError || scope == keys.ScopeHelp {
			continue // nothing further to look up
		}
		a := &App{theme: style.New(true), keys: k, width: 60}
		plain := style.Plain(a.renderFooter(scope, strings.Repeat("x", 80)))
		if !strings.Contains(plain, "quit") {
			t.Errorf("scope %d hides quit at 60 columns: %q", scope, plain)
		}
		if !strings.Contains(plain, "? all") {
			t.Errorf("scope %d hides the reference marker at 60 columns: %q", scope, plain)
		}
	}
}

// The modal scope must not advertise the row browser's keys, which the modal
// intercepts.
func TestFooterModalHidesShadowedKeys(t *testing.T) {
	a := &App{theme: style.New(true), keys: keys.Default(), width: 120}
	plain := style.Plain(a.renderFooter(keys.ScopeModal, "alerts page 1/1"))
	for _, hidden := range []string{"query filter", "export", "columns"} {
		if strings.Contains(plain, hidden) {
			t.Errorf("modal footer advertises %q, which the modal intercepts: %q", hidden, plain)
		}
	}
	if !strings.Contains(plain, "esc") {
		t.Errorf("modal footer must offer esc: %q", plain)
	}
}
