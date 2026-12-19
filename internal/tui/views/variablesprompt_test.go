package views

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/tui/style"
)

func variablesModel(t *testing.T, names ...string) VariablesPromptModel {
	t.Helper()
	vars := make([]dataset.Variable, len(names))
	for i, n := range names {
		vars[i] = dataset.Variable{Name: n}
	}
	m := NewVariablesPromptModel(style.New(true), vars, 80, 20)
	m, _ = m.Focus()
	return m
}

func TestVariablesPrompt_RendersOneInputPerVariable(t *testing.T) {
	m := variablesModel(t, "year", "status")

	v := m.View()
	for _, name := range []string{"year", "status"} {
		if !strings.Contains(v, name+":") {
			t.Fatalf("view is missing the %q label:\n%s", name, v)
		}
	}
	if !strings.Contains(v, "Query variables") {
		t.Fatalf("view is missing its title:\n%s", v)
	}
	if !strings.Contains(v, "run") || !strings.Contains(v, "cancel") {
		t.Fatalf("view is missing its footer hints:\n%s", v)
	}
}

func TestVariablesPrompt_ValuesReturnsEnteredValues(t *testing.T) {
	m := variablesModel(t, "year", "status")

	for _, r := range "2026" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, r := range "paid" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}

	got := m.Values()
	if got["year"] != "2026" || got["status"] != "paid" {
		t.Fatalf("Values() = %v, want year=2026 status=paid", got)
	}
}

func TestVariablesPrompt_PrefillsDefaults(t *testing.T) {
	vars := []dataset.Variable{
		{Name: "year", Default: 2026},
		{Name: "plan", Default: "free"},
		{Name: "status"},
	}
	m := NewVariablesPromptModel(style.New(true), vars, 80, 20)
	m, _ = m.Focus()

	view := style.Plain(m.View())
	for _, want := range []string{"2026", "free"} {
		if !strings.Contains(view, want) {
			t.Fatalf("prefilled default %q missing from view:\n%s", want, view)
		}
	}

	// Unedited prefilled fields keep their declared type; a field with no
	// default starts empty.
	got := m.Values()
	if got["year"] != 2026 {
		t.Fatalf("year = %#v, want int 2026", got["year"])
	}
	if got["plan"] != "free" {
		t.Fatalf("plan = %#v, want string \"free\"", got["plan"])
	}
	if got["status"] != "" {
		t.Fatalf("status = %#v, want empty", got["status"])
	}

	// Editing a prefilled field overrides the default with the typed string.
	for range len("2026") {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	for _, r := range "2025" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := m.Values(); got["year"] != "2025" {
		t.Fatalf("year after edit = %#v, want \"2025\"", got["year"])
	}

	// Enter is blocked until the one empty field is filled.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.IsSubmitted() {
		t.Fatal("Enter with the empty status field must not submit")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, r := range "paid" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.IsSubmitted() {
		t.Fatal("Enter with every field filled must submit")
	}
}

func TestVariablesPrompt_TabMovesFocus(t *testing.T) {
	m := variablesModel(t, "a", "b")

	m, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})

	got := m.Values()
	if got["a"] != "x" || got["b"] != "y" {
		t.Fatalf("tab did not move focus: Values() = %v, want a=x b=y", got)
	}
}

func TestVariablesPrompt_ShiftTabMovesFocusBack(t *testing.T) {
	m := variablesModel(t, "a", "b")

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})

	got := m.Values()
	if got["a"] != "z" || got["b"] != "" {
		t.Fatalf("shift+tab did not move focus back: Values() = %v, want a=z b=\"\"", got)
	}
}

func TestVariablesPrompt_EmptySubmitStays(t *testing.T) {
	m := variablesModel(t, "year")

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.IsSubmitted() {
		t.Fatal("Enter with an empty field must not submit")
	}
	if m.IsCancelled() {
		t.Fatal("Enter must not cancel")
	}
}

func TestVariablesPrompt_SubmitRequiresAllFilled(t *testing.T) {
	m := variablesModel(t, "year", "status")

	for _, r := range "2026" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	// status is still empty, so Enter must not submit.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.IsSubmitted() {
		t.Fatal("Enter with one empty field must not submit")
	}

	// Fill status, then Enter submits.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, r := range "paid" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.IsSubmitted() {
		t.Fatal("Enter with every field filled must submit")
	}
}

func TestVariablesPrompt_EscCancels(t *testing.T) {
	m := variablesModel(t, "year")

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	if !m.IsCancelled() {
		t.Fatal("Esc must cancel")
	}
	if m.IsSubmitted() {
		t.Fatal("Esc must not submit")
	}
}
