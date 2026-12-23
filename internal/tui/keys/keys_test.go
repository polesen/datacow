package keys_test

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/key"

	"github.com/polesen/datacow/internal/tui/keys"
)

// Every binding field on Map must appear in the reference exactly once, so a
// new binding cannot be added without a help entry and two groups cannot both
// claim it. Reflection walks the struct, so there is no second list to forget.
func TestGroupsCoverEveryBinding(t *testing.T) {
	k := keys.Default()
	seen := map[string]int{}
	for _, g := range k.Groups() {
		for _, b := range g.Bindings {
			id := b.Help().Key + " " + b.Help().Desc
			seen[id]++
			if seen[id] > 1 {
				t.Errorf("%q appears %d times in the reference", b.Help().Key, seen[id])
			}
		}
	}

	v := reflect.ValueOf(k)
	for i := range v.NumField() {
		field := v.Type().Field(i)
		b, ok := v.Field(i).Interface().(key.Binding)
		if !ok {
			t.Errorf("keys.Map.%s is %T, want key.Binding", field.Name, v.Field(i).Interface())
			continue
		}
		h := b.Help()
		if h.Key == "" || h.Desc == "" {
			t.Errorf("keys.Map.%s has no help text; every binding needs a key and description", field.Name)
			continue
		}
		if seen[h.Key+" "+h.Desc] == 0 {
			t.Errorf("keys.Map.%s (%q %q) is missing from Groups(); add it to a help section", field.Name, h.Key, h.Desc)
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
		{keys.ScopeTables, []string{"↵", "/", "d"}},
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
