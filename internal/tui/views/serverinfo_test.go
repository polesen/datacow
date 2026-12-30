package views_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

type serverInfoStub struct {
	*stubClient
	info db.ServerInfo
}

func (s *serverInfoStub) ServerInfo(_ context.Context) (db.ServerInfo, error) {
	return s.info, nil
}

func loadedServerInfoModel(t *testing.T, info db.ServerInfo, w, h int) views.ServerInfoModel {
	t.Helper()
	m := views.NewServerInfoModel(testTheme(), keys.Default())
	m.SetSize(w, h)
	cmd := m.Load(&serverInfoStub{stubClient: &stubClient{}, info: info})
	m, _ = m.Update(cmd())
	return m
}

func TestServerInfoModel_View_Loading(t *testing.T) {
	m := views.NewServerInfoModel(testTheme(), keys.Default())
	m.SetSize(80, 24)
	m.SetSpinChar("·")
	v := style.Plain(m.View())
	if v == "" {
		t.Fatal("expected non-empty view while loading")
	}
	if !strings.Contains(v, "loading") {
		t.Errorf("expected loading indicator in view, got:\n%s", v)
	}
}

func TestServerInfoModel_View_NotAvailable(t *testing.T) {
	m := views.NewServerInfoModel(testTheme(), keys.Default())
	m.SetSize(80, 24)
	cmd := m.Load(&stubClient{})
	m, _ = m.Update(cmd())
	v := style.Plain(m.View())
	if !strings.Contains(v, "server info not available") {
		t.Errorf("expected not-available message in view, got:\n%s", v)
	}
}

func TestServerInfoModel_View_HeadlineExtensionsAndSettings(t *testing.T) {
	m := loadedServerInfoModel(t, db.ServerInfo{
		Variant:        "PostgreSQL",
		Version:        "16.4",
		Database:       "app",
		CurrentUser:    "alice",
		Encoding:       "UTF8",
		Collation:      "en_US.utf8",
		TimeZone:       "UTC",
		SystemTimeZone: "Etc/UTC",
		Extensions: []db.ServerExtension{
			{Name: "pgcrypto", Version: "1.3", Description: "cryptographic functions"},
		},
		Settings: []db.ServerSetting{
			{Name: "max_connections", Value: "100", Scope: db.SettingScopeServer},
			{Name: "ENABLE_FTS5", Scope: db.SettingScopeCompile},
			{Name: "page_size", Value: "4096", Scope: db.SettingScopeDatabase},
		},
	}, 100, 40)
	v := style.Plain(m.View())
	for _, want := range []string{
		"Server Info",
		"PostgreSQL 16.4",
		"Database", "app",
		"User", "alice",
		"Encoding", "UTF8",
		"Collation", "en_US.utf8",
		"Time zone", "UTC",
		"System time zone", "Etc/UTC",
		"Extensions", "pgcrypto", "1.3",
		"Settings",
		"max_connections = 100 [server]",
		"ENABLE_FTS5 [compile]",
		"page_size = 4096 [database]",
		"I or esc",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q:\n%s", want, v)
		}
	}
}

func serverInfoFilterFixture(t *testing.T) views.ServerInfoModel {
	t.Helper()
	return loadedServerInfoModel(t, db.ServerInfo{
		Variant:        "PostgreSQL",
		Version:        "16.4",
		Database:       "app",
		CurrentUser:    "alice",
		Encoding:       "UTF8",
		Collation:      "en_US.utf8",
		TimeZone:       "UTC",
		SystemTimeZone: "Etc/UTC",
		Extensions: []db.ServerExtension{
			{Name: "pgcrypto", Version: "1.3", Description: "cryptographic functions"},
		},
		Settings: []db.ServerSetting{
			{Name: "max_connections", Value: "100", Scope: db.SettingScopeServer},
			{Name: "page_size", Value: "4096", Scope: db.SettingScopeDatabase},
		},
	}, 100, 40)
}

func typeRunes(m views.ServerInfoModel, s string) views.ServerInfoModel {
	for _, r := range s {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func TestServerInfoModel_FilterNarrowsLines(t *testing.T) {
	m := serverInfoFilterFixture(t)
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if !m.FilterInputActive() {
		t.Fatal("expected filter input to open on /")
	}
	m = typeRunes(m, "max_conn")
	v := style.Plain(m.View())
	if got := lipgloss.Height(m.View()); got != 40 {
		t.Errorf("View height = %d, want 40:\n%s", got, v)
	}
	for _, want := range []string{"max_connections", "Settings", "/max_conn"} {
		if !strings.Contains(v, want) {
			t.Errorf("filtered view missing %q:\n%s", want, v)
		}
	}
	for _, notWant := range []string{"Collation", "page_size", "pgcrypto", "Extensions"} {
		if strings.Contains(v, notWant) {
			t.Errorf("filtered view should not contain %q:\n%s", notWant, v)
		}
	}
}

func TestServerInfoModel_FilterCaseInsensitive(t *testing.T) {
	m := serverInfoFilterFixture(t)
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = typeRunes(m, "MAX_CONN")
	v := style.Plain(m.View())
	if !strings.Contains(v, "max_connections") {
		t.Errorf("case-insensitive filter should match max_connections:\n%s", v)
	}
	if strings.Contains(v, "Collation") {
		t.Errorf("case-insensitive filter should drop Collation headline:\n%s", v)
	}
}

func TestServerInfoModel_FilterEnterHoldsAndEscClears(t *testing.T) {
	m := serverInfoFilterFixture(t)
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = typeRunes(m, "max_conn")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.FilterInputActive() {
		t.Error("expected filter input to close on Enter")
	}
	if !m.FilterActive() {
		t.Fatal("expected held filter after Enter")
	}
	v := style.Plain(m.View())
	// 7 headline rows + 1 extension + 2 settings = 10 rows, 1 matches.
	wantHeld := `/ "max_conn"  1/10  ·  / edit  ·  esc clear`
	if !strings.Contains(v, wantHeld) {
		t.Errorf("held bar missing %q:\n%s", wantHeld, v)
	}
	if !strings.Contains(v, "max_connections") || strings.Contains(v, "Collation") {
		t.Errorf("held view should stay filtered:\n%s", v)
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.FilterActive() {
		t.Error("expected filter to clear on Esc")
	}
	v = style.Plain(m.View())
	if !strings.Contains(v, "Collation") || !strings.Contains(v, "page_size") {
		t.Errorf("Esc should restore all lines:\n%s", v)
	}
}

func TestServerInfoModel_FilterNoMatches(t *testing.T) {
	m := serverInfoFilterFixture(t)
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = typeRunes(m, "zzzz_no_match")
	v := style.Plain(m.View())
	if !strings.Contains(v, `no matches for "zzzz_no_match"`) {
		t.Errorf("expected no-matches line:\n%s", v)
	}
	for _, notWant := range []string{"max_connections", "Settings", "Collation"} {
		if strings.Contains(v, notWant) {
			t.Errorf("no-matches view should not contain %q:\n%s", notWant, v)
		}
	}
	if got := lipgloss.Height(m.View()); got != 40 {
		t.Errorf("View height = %d, want 40:\n%s", got, v)
	}
}

func TestServerInfoModel_FilterArrowsScrollWithoutTyping(t *testing.T) {
	var settings []db.ServerSetting
	for i := 0; i < 40; i++ {
		settings = append(settings, db.ServerSetting{
			Name:  fmt.Sprintf("setting_%02d", i),
			Value: "1",
			Scope: db.SettingScopeServer,
		})
	}
	m := loadedServerInfoModel(t, db.ServerInfo{
		Variant:  "PostgreSQL",
		Version:  "16.4",
		Database: "app",
		Settings: settings,
	}, 80, 10)
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = typeRunes(m, "setting_")
	// Arrow-down codes scroll while the input is open; they must not type.
	for i := 0; i < 40; i++ {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if !m.FilterInputActive() {
		t.Fatal("expected filter input to stay open after arrow scrolling")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "/setting_") {
		t.Errorf("arrows should not have typed into the filter:\n%s", v)
	}
	if !strings.Contains(v, "setting_39") {
		t.Errorf("arrow scrolling should reach setting_39:\n%s", v)
	}
	if strings.Contains(v, "setting_00") {
		t.Errorf("arrow scrolling should have scrolled past setting_00:\n%s", v)
	}
	// j types while the input is open.
	m = typeRunes(m, "j")
	v = style.Plain(m.View())
	if !strings.Contains(v, "/setting_j") {
		t.Errorf("j should type into the filter while open:\n%s", v)
	}
}

func TestServerInfoModel_ScrollsWithDownAndUp(t *testing.T) {
	var settings []db.ServerSetting
	for i := 0; i < 40; i++ {
		settings = append(settings, db.ServerSetting{
			Name:  fmt.Sprintf("setting_%02d", i),
			Value: "1",
			Scope: db.SettingScopeServer,
		})
	}
	m := loadedServerInfoModel(t, db.ServerInfo{
		Variant:  "PostgreSQL",
		Version:  "16.4",
		Database: "app",
		Settings: settings,
	}, 80, 10)

	first := style.Plain(m.View())
	if got := lipgloss.Height(m.View()); got != 10 {
		t.Errorf("View height = %d, want 10:\n%s", got, first)
	}
	if !strings.Contains(first, "setting_00") {
		t.Fatalf("first view should start at setting_00:\n%s", first)
	}
	if strings.Contains(first, "setting_39") {
		t.Fatalf("first view should not reach setting_39:\n%s", first)
	}
	if !strings.Contains(first, "↑/↓") {
		t.Errorf("scrollable view should hint at scrolling:\n%s", first)
	}

	for i := 0; i < 60; i++ {
		m, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	scrolled := style.Plain(m.View())
	if !strings.Contains(scrolled, "setting_39") {
		t.Errorf("scrolled view should reach setting_39:\n%s", scrolled)
	}
	if strings.Contains(scrolled, "setting_00") {
		t.Errorf("scrolled view should have scrolled past setting_00:\n%s", scrolled)
	}

	for i := 0; i < 60; i++ {
		m, _ = m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	}
	back := style.Plain(m.View())
	if !strings.Contains(back, "setting_00") {
		t.Errorf("view should scroll back to setting_00:\n%s", back)
	}
}

func TestServerInfoModel_PageKeys(t *testing.T) {
	var settings []db.ServerSetting
	for i := 0; i < 40; i++ {
		settings = append(settings, db.ServerSetting{
			Name:  fmt.Sprintf("setting_%02d", i),
			Value: "1",
			Scope: db.SettingScopeServer,
		})
	}
	m := loadedServerInfoModel(t, db.ServerInfo{
		Variant:  "PostgreSQL",
		Version:  "16.4",
		Database: "app",
		Settings: settings,
	}, 80, 10)

	press := func(code rune) {
		m, _ = m.Update(tea.KeyPressMsg{Code: code, Text: string(code)})
	}

	press('.') // NextPage: one visible page (5 lines at height 10)
	v := style.Plain(m.View())
	if strings.Contains(v, "setting_00") {
		t.Errorf("next page should scroll past setting_00:\n%s", v)
	}
	if !strings.Contains(v, "setting_01") {
		t.Errorf("next page should start at setting_01:\n%s", v)
	}

	press('G') // LastPage
	v = style.Plain(m.View())
	if !strings.Contains(v, "setting_39") {
		t.Errorf("last page should reach setting_39:\n%s", v)
	}

	press(',') // PrevPage
	v = style.Plain(m.View())
	if strings.Contains(v, "setting_39") {
		t.Errorf("prev page should scroll back from setting_39:\n%s", v)
	}

	press('g') // FirstPage
	v = style.Plain(m.View())
	if !strings.Contains(v, "setting_00") {
		t.Errorf("first page should return to setting_00:\n%s", v)
	}
}
