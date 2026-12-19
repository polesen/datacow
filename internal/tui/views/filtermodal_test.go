package views_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func testCols() []db.Column {
	return []db.Column{
		{Name: "id", Type: "integer", Nullable: false},
		{Name: "name", Type: "text", Nullable: true},
		{Name: "status", Type: "text", Nullable: false},
		{Name: "created_at", Type: "timestamp", Nullable: true},
		{Name: "price", Type: "numeric", Nullable: true},
		{Name: "active", Type: "boolean", Nullable: false},
	}
}

func testDS() dataset.Dataset {
	return dataset.Dataset{Name: "orders", Table: "orders"}
}

func newModal(filters []dataset.Filter) views.FilterModalModel {
	return views.NewFilterModal(testTheme(), testDS(), testCols(), filters, nil).SetSize(100, 30)
}

var (
	enterKey     = tea.KeyPressMsg{Code: tea.KeyEnter}
	tabKey       = tea.KeyPressMsg{Code: tea.KeyTab}
	escKey       = tea.KeyPressMsg{Code: tea.KeyEsc}
	backspaceKey = tea.KeyPressMsg{Code: tea.KeyBackspace}
	ctrlS        = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	downKey      = tea.KeyPressMsg{Code: tea.KeyDown}
	upKey        = tea.KeyPressMsg{Code: tea.KeyUp}
	rightKey     = tea.KeyPressMsg{Code: tea.KeyRight}
)

func typeFilterText(m views.FilterModalModel, text string) views.FilterModalModel {
	for _, r := range text {
		m, _ = m.Update(pressKey(r))
	}
	return m
}

func plainView(m views.FilterModalModel) string {
	return style.Plain(m.View())
}

// --- Tests ---

func TestFilterModal_OpenWithExistingFilters(t *testing.T) {
	existing := []dataset.Filter{
		{Column: "status", Operator: "=", Value: "'active'"},
		{Column: "id", Operator: ">", Value: "100"},
	}
	m := newModal(existing)

	filters := m.Filters()
	if len(filters) != 2 {
		t.Fatalf("expected 2 filters, got %d", len(filters))
	}
	if filters[0].Column != "status" {
		t.Errorf("filter[0].Column = %q, want 'status'", filters[0].Column)
	}

	// Enter opens row 1 for editing.
	m, _ = m.Update(enterKey)
	if v := plainView(m); !strings.Contains(v, "▸ status") {
		t.Errorf("first row not selected for editing:\n%s", v)
	}
}

func TestFilterModal_ApplyViaCtrlJ(t *testing.T) {
	m := newModal(nil)
	m2, _ := m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	if !m2.IsApplied() {
		t.Error("expected IsApplied() after Ctrl+J")
	}
	if m2.IsCancelled() {
		t.Error("should not be cancelled")
	}
}

func TestFilterModal_ApplyViaCtrlS(t *testing.T) {
	m := newModal(nil)
	m2, _ := m.Update(ctrlS)
	if !m2.IsApplied() {
		t.Error("expected IsApplied() after Ctrl+S")
	}
}

func TestFilterModal_CancelViaEsc(t *testing.T) {
	m := newModal(nil)
	m2, _ := m.Update(escKey)
	if !m2.IsCancelled() {
		t.Error("expected IsCancelled() after Esc")
	}
	if m2.IsApplied() {
		t.Error("should not be applied")
	}
}

func TestFilterModal_AddFilterLeavesRowSelected(t *testing.T) {
	m := newModal(nil)

	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "id")
	m, _ = m.Update(enterKey) // accept column, operator segment
	m, _ = m.Update(enterKey) // operator → value
	m = typeFilterText(m, "42")
	m, _ = m.Update(enterKey) // commit row, back to row mode

	filters := m.Filters()
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter after entry, got %d", len(filters))
	}
	if filters[0].Column != "id" || filters[0].Operator != "=" {
		t.Errorf("filter = %+v, want id =", filters[0])
	}
	if m.IsApplied() {
		t.Error("should not be applied yet — the row was just committed")
	}

	// Enter reopens the row that was just added.
	m, _ = m.Update(enterKey)
	if v := plainView(m); !strings.Contains(v, "▸ id") {
		t.Errorf("added row not selected after Enter:\n%s", v)
	}
}

func TestFilterModal_AddFilter_ValidColumn(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "name")
	m, _ = m.Update(enterKey)
	m, _ = m.Update(enterKey)
	m = typeFilterText(m, "alice")
	m, _ = m.Update(enterKey)

	filters := m.Filters()
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter, got %d", len(filters))
	}
	if filters[0].Column != "name" {
		t.Errorf("filter.Column = %q, want 'name'", filters[0].Column)
	}
	if filters[0].Value != "alice" {
		t.Errorf("filter.Value = %v, want 'alice'", filters[0].Value)
	}
}

func TestFilterModal_RowModeUpDownMovesRows(t *testing.T) {
	existing := []dataset.Filter{
		{Column: "status", Operator: "=", Value: "active"},
		{Column: "id", Operator: "=", Value: "1"},
	}
	m := newModal(existing)

	m, _ = m.Update(downKey)
	m, _ = m.Update(enterKey)
	if v := plainView(m); !strings.Contains(v, "▸ id") {
		t.Errorf("Down did not move to the second row:\n%s", v)
	}

	m, _ = m.Update(escKey) // back to row mode
	m, _ = m.Update(upKey)
	m, _ = m.Update(enterKey)
	if v := plainView(m); !strings.Contains(v, "▸ status") {
		t.Errorf("Up did not move back to the first row:\n%s", v)
	}
}

func TestFilterModal_OperatorSegmentUpDownChangesOperator(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "price")
	m, _ = m.Update(enterKey) // accept column, operator segment

	m, _ = m.Update(downKey) // "=" → ">"
	m, _ = m.Update(enterKey)
	m = typeFilterText(m, "5")
	m, _ = m.Update(enterKey)

	filters := m.Filters()
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter, got %d", len(filters))
	}
	if filters[0].Operator != ">" {
		t.Errorf("filter.Operator = %q, want '>' after Down", filters[0].Operator)
	}
}

func TestFilterModal_OperatorSetFollowsType(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "name")
	m, _ = m.Update(enterKey)
	m, _ = m.Update(rightKey) // "=" → "like"
	m, _ = m.Update(enterKey)
	m = typeFilterText(m, "B%")
	m, _ = m.Update(enterKey)

	filters := m.Filters()
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter, got %d", len(filters))
	}
	if filters[0].Operator != "like" {
		t.Errorf("filter.Operator = %q, want 'like'", filters[0].Operator)
	}
}

func TestFilterModal_BackspaceDoesNotRemoveFilter(t *testing.T) {
	t.Run("row mode", func(t *testing.T) {
		m := newModal([]dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})
		m, _ = m.Update(backspaceKey)
		if got := len(m.Filters()); got != 1 {
			t.Errorf("Backspace in row mode removed a filter: %d left", got)
		}
	})

	t.Run("value segment", func(t *testing.T) {
		m := newModal([]dataset.Filter{{Column: "id", Operator: "=", Value: "1"}})
		m, _ = m.Update(enterKey) // edit row
		m, _ = m.Update(tabKey)   // operator
		m, _ = m.Update(tabKey)   // value
		m, _ = m.Update(backspaceKey)

		if got := len(m.Filters()); got != 1 {
			t.Errorf("Backspace in the value segment removed a filter: %d left", got)
		}
	})
}

func TestFilterModal_DeleteRowWithDAndX(t *testing.T) {
	existing := []dataset.Filter{
		{Column: "status", Operator: "=", Value: "active"},
		{Column: "id", Operator: "=", Value: "1"},
	}
	m := newModal(existing)

	m, _ = m.Update(pressKey('d'))
	if got := len(m.Filters()); got != 1 {
		t.Fatalf("expected 1 filter after d, got %d", got)
	}
	m, _ = m.Update(pressKey('x'))
	if got := len(m.Filters()); got != 0 {
		t.Fatalf("expected 0 filters after x, got %d", got)
	}
}

func TestFilterModal_DeleteOnAddRowIsNoOp(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('d'))
	if got := len(m.Filters()); got != 0 {
		t.Errorf("expected no filters, got %d", got)
	}
	if v := plainView(m); !strings.Contains(v, "+ add filter") {
		t.Errorf("add row disappeared:\n%s", v)
	}
}

func TestFilterModal_ApplyDropsEmptyRows(t *testing.T) {
	m := newModal([]dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})
	m, _ = m.Update(pressKey('a')) // new empty row, editing
	m, _ = m.Update(ctrlS)

	if !m.IsApplied() {
		t.Fatal("expected apply to close the dialog")
	}
	if got := len(m.Filters()); got != 1 {
		t.Errorf("expected the empty row dropped, got %d filters", got)
	}
}

func TestFilterModal_ApplyRejectsUnknownColumn(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "nonexistent_col")
	m, _ = m.Update(enterKey) // unknown column, stays put
	m, _ = m.Update(ctrlS)

	if m.IsApplied() {
		t.Fatal("apply should not close on an unknown column")
	}
	if v := plainView(m); !strings.Contains(v, "unknown") {
		t.Errorf("expected an unknown-column error in the view:\n%s", v)
	}
}

func TestFilterModal_BooleanToggles(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "active")
	m, _ = m.Update(enterKey) // accept column
	m, _ = m.Update(enterKey) // operator → value
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m, _ = m.Update(enterKey) // commit

	filters := m.Filters()
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter, got %d", len(filters))
	}
	if filters[0].Value != "true" {
		t.Errorf("boolean value = %v, want 'true'", filters[0].Value)
	}
}

func TestFilterModal_IntegerRejectsLetters(t *testing.T) {
	m := newModal(nil)
	m, _ = m.Update(pressKey('a'))
	m = typeFilterText(m, "id")
	m, _ = m.Update(enterKey)
	m, _ = m.Update(enterKey)

	m = typeFilterText(m, "ad") // refused for an integer column
	m = typeFilterText(m, "5")
	m, _ = m.Update(enterKey)

	filters := m.Filters()
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter, got %d", len(filters))
	}
	value := filters[0].Value.(string)
	if strings.ContainsAny(value, "ad") {
		t.Errorf("integer field accepted letters, got value: %v", value)
	}
	if value != "5" {
		t.Errorf("integer value = %q, want '5'", value)
	}
}

func TestFilterModal_QuickFilterPrefilled(t *testing.T) {
	m := views.NewFilterModalQuickFilter(testTheme(), testDS(), testCols(), nil, "status", "active", nil).
		SetSize(100, 30)

	filters := m.Filters()
	if len(filters) != 1 || filters[0].Column != "status" || filters[0].Value != "active" {
		t.Fatalf("quick filter rows = %+v, want one status = active", filters)
	}
	v := plainView(m)
	if !strings.Contains(v, "status") {
		t.Error("view should contain column name 'status'")
	}
	if !strings.Contains(v, "active") {
		t.Error("view should contain pre-filled value")
	}
}

func TestFilterModal_ViewChrome(t *testing.T) {
	m := newModal(nil)
	v := plainView(m)

	for _, want := range []string{"Filter · orders", "+ add filter", "ctrl+s apply", "ctrl+r count"} {
		if !strings.Contains(v, want) {
			t.Errorf("View() missing %q", want)
		}
	}
	for _, gone := range []string{"Query Filter", "Active filters", "Help"} {
		if strings.Contains(v, gone) {
			t.Errorf("View() still renders the old %q section", gone)
		}
	}
	if strings.Contains(v, "> >") {
		t.Errorf("View() renders the old double prompt:\n%s", v)
	}
}

func TestFilterModal_EditingFooterShowsRecount(t *testing.T) {
	m := newModal([]dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})
	m, _ = m.Update(enterKey)

	if v := plainView(m); !strings.Contains(v, "ctrl+r count") {
		t.Errorf("editing footer missing ctrl+r count:\n%s", v)
	}
}

func TestFilterModal_EveryLineSameWidth(t *testing.T) {
	m := newModal([]dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})
	m, _ = m.Update(enterKey) // editing row adds more content

	lines := strings.Split(plainView(m), "\n")
	want := lipgloss.Width(lines[0])
	for i, line := range lines {
		if got := lipgloss.Width(line); got != want {
			t.Fatalf("line %d has width %d, want %d", i, got, want)
		}
	}
}

func TestFilterModal_Filters_IndependentCopy(t *testing.T) {
	existing := []dataset.Filter{{Column: "id", Operator: "=", Value: "1"}}
	m := newModal(existing)
	filters := m.Filters()
	filters[0].Column = "mutated"
	if m.Filters()[0].Column != "id" {
		t.Error("Filters() should return an independent copy")
	}
}
