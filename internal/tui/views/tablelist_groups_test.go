package views_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func groupedDatasets() []dataset.Dataset {
	return []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "shop.products", Table: "shop.products", Kind: dataset.KindTable},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
		{Name: "blog.comments", Table: "blog.comments", Kind: dataset.KindTable},
	}
}

func loadedGroupedModel(t *testing.T) views.TableListModel {
	t.Helper()
	return loadedTableListModel(t, nil, groupedDatasets())
}

func TestTableListGroups_CollapsedRootsWithCounts(t *testing.T) {
	m := loadedGroupedModel(t)
	if !m.HasGroups() {
		t.Fatal("two qualifiers should activate grouping")
	}
	v := style.Plain(m.View())
	for _, want := range []string{"▶ shop  (2)", "▶ blog  (2)"} {
		if !strings.Contains(v, want) {
			t.Errorf("collapsed roots missing %q, got:\n%s", want, v)
		}
	}
	if strings.Contains(v, "shop.orders") || strings.Contains(v, "blog.posts") {
		t.Errorf("collapsed groups must not show member rows, got:\n%s", v)
	}
	if !m.FocusedGroup() {
		t.Error("cursor should start on the first group root")
	}
	if m.SelectedDataset() != nil {
		t.Error("SelectedDataset must be nil on a group row")
	}
	if !m.FocusedExpandable() || m.FocusedExpanded() {
		t.Error("focused collapsed group must be expandable and not expanded")
	}
	groups := m.Groups()
	if len(groups) != 2 || groups[0].Name != "shop" || groups[0].Count != 2 || groups[1].Name != "blog" || groups[1].Count != 2 {
		t.Errorf("Groups() = %+v, want shop(2), blog(2)", groups)
	}
}

func TestTableListGroups_UngroupedFirst(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "audit_log", Table: "audit_log", Kind: dataset.KindTable},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
	})
	v := style.Plain(m.View())
	idxBare := strings.Index(v, "audit_log")
	idxShop := strings.Index(v, "▶ shop")
	if idxBare < 0 || idxShop < 0 || idxBare > idxShop {
		t.Errorf("ungrouped datasets must render before group roots, got:\n%s", v)
	}
	ds := m.SelectedDataset()
	if ds == nil || ds.Name != "audit_log" {
		t.Errorf("cursor should start on the first ungrouped dataset, got %+v", ds)
	}
}

func TestTableListGroups_EnterRightExpandLeftCollapse(t *testing.T) {
	m := loadedGroupedModel(t)

	m, _ = pressEnter(m)
	if !m.FocusedExpanded() {
		t.Fatal("Enter on a group should expand it")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "▼ shop  (2)") {
		t.Errorf("expanded group header should show the qualifier, got:\n%s", v)
	}
	if !strings.Contains(v, "orders") || strings.Contains(v, "shop.orders") {
		t.Errorf("expanded group members should render unqualified under the group header, got:\n%s", v)
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.FocusedExpanded() {
		t.Fatal("Left on an expanded group should collapse it")
	}
	if v := style.Plain(m.View()); strings.Contains(v, "shop.orders") {
		t.Errorf("collapsed group must hide members again, got:\n%s", v)
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if !m.FocusedExpanded() {
		t.Fatal("Right on a collapsed group should expand it")
	}

	m, _ = pressEnter(m)
	if m.FocusedExpanded() {
		t.Fatal("Enter on an expanded group should collapse it")
	}
}

func TestTableListGroups_DownRootChildNextRoot(t *testing.T) {
	m := loadedGroupedModel(t)
	m, _ = pressEnter(m)

	wantDatasets := []string{"shop.orders", "shop.products"}
	for _, want := range wantDatasets {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		ds := m.SelectedDataset()
		if ds == nil || ds.Name != want {
			t.Fatalf("Down should land on %s, got %+v", want, ds)
		}
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if !m.FocusedGroup() || m.SelectedDataset() != nil {
		t.Fatal("Down past the last shop member should land on the next group root")
	}
	m, _ = pressEnter(m)
	if v := style.Plain(m.View()); !strings.Contains(v, "▼ blog  (2)") {
		t.Fatalf("the next root after shop should be blog, got:\n%s", v)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "blog.posts" {
		t.Fatalf("Down from blog root should land on blog.posts, got %+v", ds)
	}
}

func TestTableListGroups_FirstLastLandOnNavigableRows(t *testing.T) {
	m := loadedGroupedModel(t)
	m, _ = pressEnter(m)

	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if !m.FocusedGroup() {
		t.Fatal("G should land on the last navigable row (blog root)")
	}
	m, _ = pressEnter(m)
	if v := style.Plain(m.View()); !strings.Contains(v, "▼ blog  (2)") {
		t.Fatalf("G should have landed on blog, got:\n%s", v)
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if !m.FocusedGroup() {
		t.Fatal("g should land on the first navigable row (shop root)")
	}
	m, _ = pressEnter(m)
	if v := style.Plain(m.View()); !strings.Contains(v, "▶ shop  (2)") || strings.Contains(v, "shop.orders") {
		t.Fatalf("g should have landed on shop, got:\n%s", v)
	}
}

func TestTableListGroups_SingleQualifierUnchanged(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "shop.products", Table: "shop.products", Kind: dataset.KindTable},
	})
	if m.HasGroups() {
		t.Fatal("one qualifier must not activate grouping")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "shop.orders") || !strings.Contains(v, "shop.products") {
		t.Errorf("single-qualifier list should render flat, got:\n%s", v)
	}
	if strings.Contains(v, "▶ shop  (") || strings.Contains(v, "▼ shop  (") {
		t.Errorf("single-qualifier list must not render group headers, got:\n%s", v)
	}
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "shop.orders" {
		t.Errorf("cursor should start on the first dataset, got %+v", ds)
	}
}

func TestTableListGroups_BareListUnchanged(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "users", Table: "users", Kind: dataset.KindTable},
		{Name: "posts", Table: "posts", Kind: dataset.KindTable},
	})
	if m.HasGroups() {
		t.Fatal("bare names must not activate grouping")
	}
	v := style.Plain(m.View())
	if strings.Contains(v, "(2)") {
		t.Errorf("bare list must not render group headers, got:\n%s", v)
	}
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "users" {
		t.Errorf("cursor should start on users, got %+v", ds)
	}
}

func TestTableListGroups_FilterAcrossCollapsedGroups(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "shop.products", Table: "shop.products", Kind: dataset.KindTable},
		{Name: "blog.orders", Table: "blog.orders", Kind: dataset.KindTable},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
	})
	m, _ = pressSlash(m)
	m, _ = typeText(m, "orders")
	v := style.Plain(m.View())
	for _, want := range []string{"▼ shop", "▼ blog", "orders"} {
		if !strings.Contains(v, want) {
			t.Errorf("filter across collapsed groups should show %q under its header, got:\n%s", want, v)
		}
	}
	if strings.Contains(v, "shop.orders") || strings.Contains(v, "blog.orders") {
		t.Errorf("filtered members should render unqualified under their group headers, got:\n%s", v)
	}
	if strings.Contains(v, "products") || strings.Contains(v, "posts") {
		t.Errorf("non-matching rows must stay hidden, got:\n%s", v)
	}

	// Group headers are visual only: Down moves match to match.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "blog.orders" {
		t.Errorf("Down in filtered groups should land on blog.orders, got %+v", ds)
	}
}

func TestTableListGroups_FilterSingleSchemaUnqualifiedUnderHeader(t *testing.T) {
	m := loadedGroupedModel(t)
	m, _ = pressSlash(m)
	m, _ = typeText(m, "prod")
	v := style.Plain(m.View())
	if !strings.Contains(v, "▼ shop") {
		t.Errorf("single-schema filter should keep the shop header, got:\n%s", v)
	}
	if !strings.Contains(v, "products") || strings.Contains(v, "shop.products") {
		t.Errorf("single-schema filter should render products unqualified under the header, got:\n%s", v)
	}
	if strings.Contains(v, "blog") {
		t.Errorf("single-schema filter should hide other groups, got:\n%s", v)
	}
}

func TestTableListGroups_SetScopeShowsBannerAndHidesOthers(t *testing.T) {
	m := loadedGroupedModel(t)
	m = m.SetScope("blog")
	if m.Scope() != "blog" {
		t.Fatalf("Scope() = %q, want blog", m.Scope())
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "db blog · 2 · d change · esc all") {
		t.Errorf("scope banner missing, got:\n%s", v)
	}
	if !strings.Contains(v, "posts") || !strings.Contains(v, "comments") || strings.Contains(v, "blog.posts") || strings.Contains(v, "blog.comments") {
		t.Errorf("scoped list should show only blog tables, unqualified under the banner, got:\n%s", v)
	}
	if strings.Contains(v, "shop") {
		t.Errorf("scoped list must hide other groups, got:\n%s", v)
	}
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "blog.posts" {
		t.Errorf("scope should snap the cursor to the first scoped dataset, got %+v", ds)
	}
}

func TestTableListGroups_ScopeBannerWrapsNarrowPane(t *testing.T) {
	m := views.NewTableListModel(testTheme(), keys.Default(), nil, nil, nil, nil)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 24, Height: 12})
	m, _ = m.Update(views.TablesLoadedMsg(groupedDatasets()))
	m = m.SetScope("blog")
	v := style.Plain(m.View())
	if !strings.Contains(v, "db blog · 2") || !strings.Contains(v, "d change · esc all") {
		t.Errorf("narrow banner should keep both parts on two lines, got:\n%s", v)
	}
	if !strings.Contains(v, "posts") || strings.Contains(v, "blog.posts") {
		t.Errorf("scoped rows should still render unqualified under the wrapped banner, got:\n%s", v)
	}
}

func TestTableListGroups_FilterWithinScope(t *testing.T) {
	m := loadedGroupedModel(t)
	m = m.SetScope("shop")
	m, _ = pressSlash(m)
	m, _ = typeText(m, "prod")
	if status := m.FilterStatus(); !strings.Contains(status, "1/2") {
		t.Errorf("scoped filter denominator should be the scoped count, got %q", status)
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "products") || strings.Contains(v, "shop.products") || strings.Contains(v, "blog") {
		t.Errorf("filter within scope should only match scoped rows, unqualified under the banner, got:\n%s", v)
	}
	if !strings.Contains(v, "db shop") {
		t.Errorf("scope banner should still show the qualifier, got:\n%s", v)
	}
}

func TestTableListGroups_BackClearsFilterThenScope(t *testing.T) {
	m := loadedGroupedModel(t)
	m = m.SetScope("blog")
	m, _ = pressSlash(m)
	m, _ = typeText(m, "posts")
	m, _ = pressEnter(m)

	m, _ = pressEsc(m)
	if m.FilterActive() {
		t.Fatal("first Esc should clear the filter")
	}
	if m.Scope() != "blog" {
		t.Fatalf("first Esc must keep the scope, got %q", m.Scope())
	}

	m, _ = pressEsc(m)
	if m.Scope() != "" {
		t.Fatalf("second Esc should clear the scope, got %q", m.Scope())
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "shop") {
		t.Errorf("clearing the scope should restore all groups, got:\n%s", v)
	}
}

func TestTableListGroups_SelectByNameExpandsGroup(t *testing.T) {
	m := loadedGroupedModel(t)
	m, found := m.SelectByName("blog.posts")
	if !found {
		t.Fatal("SelectByName should find blog.posts")
	}
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "blog.posts" {
		t.Errorf("cursor should land on blog.posts, got %+v", ds)
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "▼ blog  (2)") {
		t.Errorf("SelectByName should expand the target group, got:\n%s", v)
	}
	if !strings.Contains(v, "▶ shop  (2)") {
		t.Errorf("other groups should stay collapsed, got:\n%s", v)
	}
}

func TestTableListGroups_PerspectiveNestsUnderGroup(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "big_orders", ParentTable: "shop.orders", Kind: dataset.KindPerspective},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
	})
	m, _ = pressEnter(m)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "shop.orders" {
		t.Fatalf("Down from shop root should land on shop.orders, got %+v", ds)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "big_orders" {
		t.Fatalf("Down should land on the perspective under the expanded table, got %+v", ds)
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "    ⊙ big_orders") {
		t.Errorf("perspective should nest under the group indent, got:\n%s", v)
	}
}

func TestTableListGroups_LeftFromMemberCollapsesGroup(t *testing.T) {
	m := loadedGroupedModel(t)
	m, _ = pressEnter(m)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "shop.orders" {
		t.Fatalf("Down from shop root should land on shop.orders, got %+v", ds)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if !m.FocusedGroup() || m.SelectedDataset() != nil {
		t.Fatalf("Left from a group member should land on the group root, FocusedGroup=%v SelectedDataset=%+v", m.FocusedGroup(), m.SelectedDataset())
	}
	if m.FocusedExpanded() {
		t.Error("Left from a group member should collapse the group")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "▶ shop  (2)") || strings.Contains(v, "▼ shop") {
		t.Errorf("group should render collapsed after Left from a member, got:\n%s", v)
	}
}

func TestTableListGroups_LeftFromPerspectiveStepsThroughTableThenGroup(t *testing.T) {
	m := loadedTableListModel(t, nil, []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "big_orders", ParentTable: "shop.orders", Kind: dataset.KindPerspective},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
	})
	m, _ = pressEnter(m)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "big_orders" {
		t.Fatalf("Down should land on the perspective, got %+v", ds)
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "shop.orders" {
		t.Fatalf("first Left should land on the parent table, got %+v", ds)
	}
	if m.FocusedExpanded() {
		t.Error("first Left should collapse the table")
	}
	if m.FocusedGroup() {
		t.Error("first Left must leave the cursor on the table, not the group")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "▼ shop") {
		t.Errorf("first Left must keep the group expanded, got:\n%s", v)
	}
	if strings.Contains(v, "Columns") || strings.Contains(v, "big_orders") {
		t.Errorf("first Left should hide the table sub-rows and perspective, got:\n%s", v)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if !m.FocusedGroup() || m.SelectedDataset() != nil {
		t.Fatalf("second Left should land on the group root, FocusedGroup=%v SelectedDataset=%+v", m.FocusedGroup(), m.SelectedDataset())
	}
	if m.FocusedExpanded() {
		t.Error("second Left should collapse the group")
	}
	v = style.Plain(m.View())
	if !strings.Contains(v, "▶ shop") || strings.Contains(v, "▼ shop") {
		t.Errorf("group should render collapsed after the second Left, got:\n%s", v)
	}
}
