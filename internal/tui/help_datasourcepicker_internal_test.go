package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/config"
)

func TestApp_HelpOpensFromDatasourcePicker(t *testing.T) {
	a := New(Config{Datasources: []config.DatasourceConfig{{Name: "a"}, {Name: "b"}}}, nil, nil)
	a.width, a.height = 120, 40

	if a.screen != screenDatasourcePicker {
		t.Fatalf("screen = %v, want screenDatasourcePicker", a.screen)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	if a.screen != screenHelp {
		t.Fatalf("screen = %v, want screenHelp", a.screen)
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenDatasourcePicker {
		t.Fatalf("screen = %v, want screenDatasourcePicker after closing help", a.screen)
	}
}
