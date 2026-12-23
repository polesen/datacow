package views_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func sizedDatabasePicker(groups []views.TableGroup, current string, total int) views.DatabasePickerModel {
	m := views.NewDatabasePickerModel(testTheme(), groups, current, total)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Focus()
	return m
}

func pickerGroups() []views.TableGroup {
	return []views.TableGroup{
		{Name: "shop", Count: 3},
		{Name: "blog", Count: 2},
		{Name: "billing", Count: 4},
	}
}

func TestDatabasePickerModel_ListsAllAndGroupsWithCounts(t *testing.T) {
	m := sizedDatabasePicker(pickerGroups(), "", 9)
	v := style.Plain(m.View())
	for _, want := range []string{"Database", "All databases/schemas", "shop", "blog", "billing"} {
		if !strings.Contains(v, want) {
			t.Errorf("picker view missing %q, got:\n%s", want, v)
		}
	}
	if !strings.Contains(v, "esc close") || !strings.Contains(v, "select") {
		t.Errorf("picker footer missing hints, got:\n%s", v)
	}
	idxAll := strings.Index(v, "All databases/schemas")
	idxShop := strings.Index(v, "shop")
	if idxAll < 0 || idxShop < 0 || idxShop < idxAll {
		t.Errorf("All entry must come first, got:\n%s", v)
	}
}

func TestDatabasePickerModel_TypingFiltersEntries(t *testing.T) {
	m := sizedDatabasePicker(pickerGroups(), "", 9)
	for _, r := range "sh" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "shop") {
		t.Errorf("filtered picker should show shop, got:\n%s", v)
	}
	if strings.Contains(v, "blog") || strings.Contains(v, "billing") {
		t.Errorf("filtered picker should hide non-matches, got:\n%s", v)
	}
}

func TestDatabasePickerModel_EnterEmitsScope(t *testing.T) {
	cases := []struct {
		name    string
		current string
		typed   string
		down    int
		want    string
	}{
		{name: "typed group", typed: "blog", want: "blog"},
		{name: "all", down: 0, want: ""},
		{name: "moved to group", down: 2, want: "blog"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := sizedDatabasePicker(pickerGroups(), "", 9)
			for _, r := range tc.typed {
				m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
			for range tc.down {
				m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			}
			m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			_ = m
			msgs := runCmd(t, cmd)
			if len(msgs) != 1 {
				t.Fatalf("Enter should emit one message, got %v", msgs)
			}
			sel, ok := msgs[0].(views.DatabaseScopeSelectedMsg)
			if !ok {
				t.Fatalf("Enter emitted %T, want DatabaseScopeSelectedMsg", msgs[0])
			}
			if sel.Scope != tc.want {
				t.Errorf("scope = %q, want %q", sel.Scope, tc.want)
			}
		})
	}
}

func TestDatabasePickerModel_FocusStartsOnCurrentScope(t *testing.T) {
	m := sizedDatabasePicker(pickerGroups(), "billing", 9)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msgs := runCmd(t, cmd)
	if len(msgs) != 1 {
		t.Fatalf("Enter should emit one message, got %v", msgs)
	}
	sel, ok := msgs[0].(views.DatabaseScopeSelectedMsg)
	if !ok || sel.Scope != "billing" {
		t.Errorf("initial cursor should sit on current scope billing, got %+v", msgs[0])
	}
}
