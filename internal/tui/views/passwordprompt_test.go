package views

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/tui/style"
)

func TestPasswordPrompt_MasksValue(t *testing.T) {
	m := NewPasswordPrompt(style.New(true), "prod", 80, 20)
	m, _ = m.Focus()

	for _, r := range "s3cret" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}

	if got := m.Value(); got != "s3cret" {
		t.Fatalf("value = %q", got)
	}

	view := m.View()
	if strings.Contains(view, "s3cret") {
		t.Fatalf("view renders the password: %q", view)
	}
	if !strings.Contains(view, "Password") || !strings.Contains(view, "Connect to prod") {
		t.Fatalf("view is missing its prompt text: %q", view)
	}
}
