package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/tui/views"
)

func newPasswordScreen(t *testing.T) *App {
	t.Helper()
	a := New(Config{Version: "test", Datasources: []config.DatasourceConfig{{Name: "a"}, {Name: "b"}}}, nil, nil)
	a.screen = screenPassword
	a.pwPrompt = views.NewPasswordPrompt(a.theme, "prod", 80, 20)
	a.pwPrompt, _ = a.pwPrompt.Focus()
	a.pwTarget = passwordTarget{name: "prod"}
	return a
}

func TestPasswordScreen_AcceptsTyping(t *testing.T) {
	a := newPasswordScreen(t)
	for _, r := range "abc" {
		_, _ = a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := a.pwPrompt.Value(); got != "abc" {
		t.Fatalf("value = %q, want abc", got)
	}
}

func TestPasswordScreen_QuitBinding(t *testing.T) {
	a := newPasswordScreen(t)
	_, cmd := a.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c returned no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c did not quit")
	}
}
