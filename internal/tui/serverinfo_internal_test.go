package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

type serverInfoAppStub struct {
	*stubClient
	info db.ServerInfo
}

func (s *serverInfoAppStub) ServerInfo(_ context.Context) (db.ServerInfo, error) {
	return s.info, nil
}

type tableStatsAppStub struct {
	*stubClient
}

func (s *tableStatsAppStub) TableStats(_ context.Context, _ string) (db.TableStats, error) {
	rows := int64(42)
	return db.TableStats{RowEstimate: &rows}, nil
}

// TestApp_ServerInfoLoadLandsWhileHelpOpen proves a server-info load that
// finishes while the help overlay is open still reaches the model, so closing
// help shows the loaded info instead of a stuck loading state.
func TestApp_ServerInfoLoadLandsWhileHelpOpen(t *testing.T) {
	client := &serverInfoAppStub{
		stubClient: &stubClient{},
		info:       db.ServerInfo{Variant: "SQLite", Version: "3.45.0", Database: "app.db"},
	}
	a := New(Config{Version: "test"}, client, nil)
	a.width, a.height = 120, 40
	a.screen = screenSplit
	a.focus = focusTables

	_, cmd := a.Update(tea.KeyPressMsg{Code: 'I', Text: "I"})
	if a.screen != screenServerInfo {
		t.Fatalf("screen = %v, want screenServerInfo", a.screen)
	}
	if cmd == nil {
		t.Fatal("opening server info returned no load command")
	}

	// Open help before the load command runs, as a slow load would allow.
	_, _ = a.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	if a.screen != screenHelp {
		t.Fatalf("screen = %v, want screenHelp", a.screen)
	}

	_, _ = a.Update(cmd())
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenServerInfo {
		t.Fatalf("screen = %v, want screenServerInfo after closing help", a.screen)
	}

	v := style.Plain(a.View().Content)
	if strings.Contains(v, "loading…") {
		t.Errorf("server info stuck loading after help closed:\n%s", v)
	}
	if !strings.Contains(v, "SQLite 3.45.0") {
		t.Errorf("server info view missing loaded headline:\n%s", v)
	}
}

// TestApp_TableInfoLoadLandsWhileHelpOpen proves the same routing for the
// table-info overlay load.
func TestApp_TableInfoLoadLandsWhileHelpOpen(t *testing.T) {
	client := &tableStatsAppStub{stubClient: &stubClient{}}
	a := New(Config{Version: "test"}, client, nil)
	a.width, a.height = 120, 40
	a.screen = screenSplit
	a.focus = focusTables
	a.tableList, _ = a.tableList.Update(views.TablesLoadedMsg{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
	})

	_, cmd := a.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if a.screen != screenTableInfo {
		t.Fatalf("screen = %v, want screenTableInfo", a.screen)
	}
	if cmd == nil {
		t.Fatal("opening table info returned no load command")
	}

	_, _ = a.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	if a.screen != screenHelp {
		t.Fatalf("screen = %v, want screenHelp", a.screen)
	}

	_, _ = a.Update(cmd())
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenTableInfo {
		t.Fatalf("screen = %v, want screenTableInfo after closing help", a.screen)
	}

	v := style.Plain(a.View().Content)
	if strings.Contains(v, "loading…") {
		t.Errorf("table info stuck loading after help closed:\n%s", v)
	}
	if !strings.Contains(v, "Rows (estimate)") || !strings.Contains(v, "42") {
		t.Errorf("table info view missing loaded stats:\n%s", v)
	}
}
