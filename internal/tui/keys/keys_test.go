package keys_test

import (
	"testing"

	"github.com/polesen/datacow/internal/tui/keys"
)

// Every binding must appear in the reference exactly once, so a new one cannot
// be added without a help entry and two groups cannot both claim it.
func TestGroupsCoverEveryBinding(t *testing.T) {
	k := keys.Default()
	seen := map[string]int{}
	for _, g := range k.Groups() {
		for _, b := range g.Bindings {
			seen[b.Help().Key+" "+b.Help().Desc]++
		}
	}

	for _, g := range k.Groups() {
		for _, b := range g.Bindings {
			if n := seen[b.Help().Key+" "+b.Help().Desc]; n > 1 {
				t.Errorf("%q appears %d times in the reference", b.Help().Key, n)
			}
		}
	}

	// The list of keys the map declares is the authority. Any binding missing
	// from the reference is invisible to a user who only reads "?".
	want := []string{
		k.Quit.Help().Key, k.Help.Help().Key, k.QueryFilter.Help().Key,
		k.LocalSearch.Help().Key, k.TableListFilter.Help().Key,
		k.QuickFilterCell.Help().Key, k.Sort.Help().Key, k.Export.Help().Key,
		k.QueryLog.Help().Key, k.QueryLogShowAll.Help().Key, k.Maximize.Help().Key,
		k.SwitchFocus.Help().Key, k.SwitchFocusBack.Help().Key,
		k.Pane1.Help().Key, k.Pane2.Help().Key, k.Pane3.Help().Key,
		k.Up.Help().Key, k.Down.Help().Key, k.Left.Help().Key, k.Right.Help().Key,
		k.Enter.Help().Key, k.Back.Help().Key, k.NextPage.Help().Key,
		k.PrevPage.Help().Key, k.FirstPage.Help().Key, k.LastPage.Help().Key,
		k.PageSize.Help().Key, k.ViewCell.Help().Key, k.Goto.Help().Key,
		k.Refresh.Help().Key, k.TableInfo.Help().Key, k.DrillFwd.Help().Key,
		k.DrillReverse.Help().Key, k.ColumnPicker.Help().Key,
		k.SavePerspective.Help().Key, k.SortManager.Help().Key, k.EditSQL.Help().Key,
	}
	inReference := map[string]bool{}
	for _, g := range k.Groups() {
		for _, b := range g.Bindings {
			inReference[b.Help().Key] = true
		}
	}
	for _, key := range want {
		if !inReference[key] {
			t.Errorf("binding %q is not in the help reference", key)
		}
	}
}

// The footer's first three hints are the screen's primary actions. Locking them
// here makes reordering a deliberate edit instead of an accident.
func TestFooterPriority(t *testing.T) {
	k := keys.Default()
	cases := []struct {
		scope keys.Scope
		want  []string
	}{
		{keys.ScopeTables, []string{"↵", "/", "i"}},
		{keys.ScopeRowBrowser, []string{"f", "s", "x"}},
		{keys.ScopeSQL, []string{"↑/k", "↓/j", "tab"}},
		{keys.ScopeQueryLog, []string{"↑/k", "↓/j", "s"}},
		{keys.ScopeGoto, []string{"↑/k", "↓/j", "↵"}},
		{keys.ScopeModal, []string{"esc"}},
	}
	for _, c := range cases {
		got := k.Footer(c.scope)
		if len(got) < len(c.want) {
			t.Fatalf("scope %d has %d hints, want at least %d", c.scope, len(got), len(c.want))
		}
		for i, key := range c.want {
			if got[i].Help().Key != key {
				t.Errorf("scope %d hint %d = %q, want %q", c.scope, i, got[i].Help().Key, key)
			}
		}
	}
}
