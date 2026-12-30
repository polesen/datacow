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

// TestApp_ServerInfoFilterTypingAndEsc proves keys typed into the server-info
// filter do not close the screen or trigger app shortcuts, Esc clears the
// filter first, and a second Esc closes the screen.
func TestApp_ServerInfoFilterTypingAndEsc(t *testing.T) {
	client := &serverInfoAppStub{
		stubClient: &stubClient{},
		info: db.ServerInfo{
			Variant:   "PostgreSQL",
			Version:   "16.4",
			Database:  "app",
			Collation: "en_US.utf8",
			Settings: []db.ServerSetting{
				{Name: "max_connections", Value: "100", Scope: db.SettingScopeServer},
				{Name: "page_size", Value: "4096", Scope: db.SettingScopeDatabase},
			},
		},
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
	_, _ = a.Update(cmd())

	_, _ = a.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if !a.serverInfoModel.FilterInputActive() {
		t.Fatal("expected filter input to open on /")
	}
	// I is the ServerInfo toggle, but while the filter owns the input it types.
	_, _ = a.Update(tea.KeyPressMsg{Code: 'I', Text: "I"})
	if a.screen != screenServerInfo {
		t.Fatalf("screen = %v after typing I in filter, want screenServerInfo", a.screen)
	}
	v := style.Plain(a.View().Content)
	if !strings.Contains(v, "/I") {
		t.Errorf("filter should show typed I:\n%s", v)
	}

	// Delete the I just typed, then type a real query.
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	for _, r := range "max_conn" {
		_, _ = a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.screen != screenServerInfo {
		t.Fatalf("screen = %v after Enter held filter, want screenServerInfo", a.screen)
	}
	v = style.Plain(a.View().Content)
	if !strings.Contains(v, "max_connections") || strings.Contains(v, "Collation") {
		t.Errorf("held filter should narrow lines:\n%s", v)
	}

	// First Esc clears the held filter; the screen stays open.
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenServerInfo {
		t.Fatalf("screen = %v after Esc clearing filter, want screenServerInfo", a.screen)
	}
	if a.serverInfoModel.FilterActive() {
		t.Fatal("expected filter to clear on first Esc")
	}
	v = style.Plain(a.View().Content)
	if !strings.Contains(v, "Collation") {
		t.Errorf("Esc should restore all lines:\n%s", v)
	}

	// Second Esc closes the screen.
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.screen != screenSplit {
		t.Fatalf("screen = %v after second Esc, want screenSplit", a.screen)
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
