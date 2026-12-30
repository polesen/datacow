package views_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

// tableSizesStub is a stubClient that also serves catalog table sizes.
type tableSizesStub struct {
	stubClient
	sizes      map[string]int64
	sizesErr   error
	sizesCalls int
}

func (s *tableSizesStub) TableSizes(_ context.Context) (map[string]int64, error) {
	s.sizesCalls++
	return s.sizes, s.sizesErr
}

func loadedTableListWithClient(t *testing.T, client db.Client, datasets []dataset.Dataset) views.TableListModel {
	t.Helper()
	m := views.NewTableListModel(testTheme(), keys.Default(), nil, nil, client, nil)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m, _ = m.Update(views.TablesLoadedMsg(datasets))
	return m
}

func pressSortKey(m views.TableListModel) (views.TableListModel, tea.Cmd) {
	return m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
}

// feedCmd runs cmd and delivers every message it produces to m, the way the
// Bubble Tea runtime would.
func feedCmd(t *testing.T, m views.TableListModel, cmd tea.Cmd) views.TableListModel {
	t.Helper()
	for _, msg := range runCmd(t, cmd) {
		m, _ = m.Update(msg)
	}
	return m
}

// assertViewOrder fails unless every name appears in the plain view in the
// given order.
func assertViewOrder(t *testing.T, view string, names ...string) {
	t.Helper()
	prev := -1
	for _, name := range names {
		idx := strings.Index(view, name)
		if idx < 0 {
			t.Fatalf("view missing %q, got:\n%s", name, view)
		}
		if idx <= prev {
			t.Errorf("view order: %q at %d, want after previous name at %d, got:\n%s", name, idx, prev, view)
		}
		prev = idx
	}
}

func sortTestDatasets() []dataset.Dataset {
	return []dataset.Dataset{
		{Name: "alpha", Table: "alpha", Kind: dataset.KindTable},
		{Name: "beta", Table: "beta", Kind: dataset.KindTable},
		{Name: "delta", Table: "delta", Kind: dataset.KindView},
		{Name: "epsilon", Table: "epsilon", Kind: dataset.KindTable},
		{Name: "gamma", Table: "gamma", Kind: dataset.KindTable},
	}
}

func TestAC_TableListSortBySize(t *testing.T) {
	stub := &tableSizesStub{sizes: map[string]int64{
		"alpha":   512,
		"beta":    1024 * 1024,
		"epsilon": 512,
	}}
	m := loadedTableListWithClient(t, stub, sortTestDatasets())

	// Select beta so the cursor must follow it through both toggles.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})

	m, cmd := pressSortKey(m)
	if cmd == nil {
		t.Fatal("first s should fire the sizes load")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "sort: size ↓") || !strings.Contains(v, "loading sizes") {
		t.Errorf("pending size sort should show the loading banner, got:\n%s", v)
	}
	assertViewOrder(t, v, "alpha", "beta", "delta", "epsilon", "gamma")

	m = feedCmd(t, m, cmd)
	v = style.Plain(m.View())
	// Largest first, equal sizes by name, unknown sizes (view, gamma) last by name.
	assertViewOrder(t, v, "beta", "alpha", "epsilon", "delta", "gamma")
	if !strings.Contains(v, "sort: size ↓  ·  s name") {
		t.Errorf("size order should show the sort banner, got:\n%s", v)
	}
	if !strings.Contains(v, "1.0 MB") || !strings.Contains(v, "512 B") {
		t.Errorf("known sizes should render as suffixes, got:\n%s", v)
	}
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "beta" {
		t.Errorf("cursor should stay on beta after sorting, got %+v", ds)
	}

	m, cmd = pressSortKey(m)
	if cmd != nil {
		t.Error("toggling back to name order should not fire a load")
	}
	v = style.Plain(m.View())
	assertViewOrder(t, v, "alpha", "beta", "delta", "epsilon", "gamma")
	if strings.Contains(v, "sort: size") || strings.Contains(v, "1.0 MB") {
		t.Errorf("name order should have no sort banner or size suffixes, got:\n%s", v)
	}
	if ds := m.SelectedDataset(); ds == nil || ds.Name != "beta" {
		t.Errorf("cursor should stay on beta after restoring name order, got %+v", ds)
	}
	if stub.sizesCalls != 1 {
		t.Errorf("sizes loaded %d times, want 1 (cached)", stub.sizesCalls)
	}

	// A cached toggle reapplies size order without another load.
	m, cmd = pressSortKey(m)
	if cmd != nil {
		t.Error("cached sizes should reorder without a load command")
	}
	assertViewOrder(t, style.Plain(m.View()), "beta", "alpha", "epsilon", "delta", "gamma")
}

func TestTableListSortBySize_PerspectiveStaysAfterParent(t *testing.T) {
	stub := &tableSizesStub{sizes: map[string]int64{"alpha": 512, "beta": 2048}}
	m := loadedTableListWithClient(t, stub, []dataset.Dataset{
		{Name: "alpha", Table: "alpha", Kind: dataset.KindTable},
		{Name: "alpha_persp", Table: "alpha", ParentTable: "alpha", Kind: dataset.KindPerspective},
		{Name: "beta", Table: "beta", Kind: dataset.KindTable},
	})

	// Expand alpha so its perspective row renders.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})

	m, cmd := pressSortKey(m)
	m = feedCmd(t, m, cmd)

	v := style.Plain(m.View())
	assertViewOrder(t, v, "beta", "alpha", "alpha_persp")
	if !strings.Contains(v, "2 KB") {
		t.Errorf("beta should show its size suffix, got:\n%s", v)
	}
	// The perspective delegates to its parent row: no size suffix of its own.
	for _, line := range strings.Split(v, "\n") {
		if strings.Contains(line, "alpha_persp") && strings.Contains(line, "KB") {
			t.Errorf("perspective row should show no size suffix, got %q", line)
		}
	}

	m, _ = pressSortKey(m)
	v = style.Plain(m.View())
	assertViewOrder(t, v, "alpha", "alpha_persp", "beta")
}

func TestTableListSortBySize_UnsupportedClient(t *testing.T) {
	m := loadedTableListWithClient(t, &stubClient{}, sortTestDatasets())

	m, cmd := pressSortKey(m)
	if cmd != nil {
		t.Error("unsupported client should not fire a load")
	}
	if got := m.StatusLine(); got != "sizes not available for this database" {
		t.Errorf("status = %q, want sizes-not-available message", got)
	}
	v := style.Plain(m.View())
	assertViewOrder(t, v, "alpha", "beta", "delta", "epsilon", "gamma")
	if strings.Contains(v, "sort: size") {
		t.Errorf("unsupported client should stay in name order, got:\n%s", v)
	}
}

func TestTableListSortBySize_LoadErrorReverts(t *testing.T) {
	stub := &tableSizesStub{sizesErr: errors.New("boom")}
	m := loadedTableListWithClient(t, stub, sortTestDatasets())

	m, cmd := pressSortKey(m)
	m = feedCmd(t, m, cmd)

	if got := m.StatusLine(); got != "sizes unavailable: boom" {
		t.Errorf("status = %q, want sizes unavailable: boom", got)
	}
	v := style.Plain(m.View())
	assertViewOrder(t, v, "alpha", "beta", "delta", "epsilon", "gamma")
	if strings.Contains(v, "sort: size") {
		t.Errorf("failed load should stay in name order, got:\n%s", v)
	}
}

func TestTableListSortBySize_CancelWhileLoadingCachesSizes(t *testing.T) {
	stub := &tableSizesStub{sizes: map[string]int64{"alpha": 512, "beta": 2048}}
	m := loadedTableListWithClient(t, stub, sortTestDatasets())

	m, pending := pressSortKey(m)
	if pending == nil {
		t.Fatal("first s should fire the sizes load")
	}
	// Cancel before the load lands: back to name order, no banner.
	m, cmd := pressSortKey(m)
	if cmd != nil {
		t.Error("cancelling while loading should not fire another load")
	}
	v := style.Plain(m.View())
	assertViewOrder(t, v, "alpha", "beta", "delta", "epsilon", "gamma")
	if strings.Contains(v, "sort: size") {
		t.Errorf("cancelled size sort should show no banner, got:\n%s", v)
	}

	// The late arrival caches sizes but must not reorder.
	m = feedCmd(t, m, pending)
	v = style.Plain(m.View())
	assertViewOrder(t, v, "alpha", "beta", "delta", "epsilon", "gamma")
	if strings.Contains(v, "sort: size") {
		t.Errorf("late sizes arrival should not reorder in name mode, got:\n%s", v)
	}

	// The next s reorders from the cache without loading again.
	m, cmd = pressSortKey(m)
	if cmd != nil {
		t.Error("cached sizes should reorder without a load command")
	}
	assertViewOrder(t, style.Plain(m.View()), "beta", "alpha", "delta", "epsilon", "gamma")
	if stub.sizesCalls != 1 {
		t.Errorf("sizes loaded %d times, want 1 (cached)", stub.sizesCalls)
	}
}

// expandSizesStub names each table's single column after the table, so a
// test can tell which dataset an expansion result landed on.
type expandSizesStub struct {
	tableSizesStub
}

func (s *expandSizesStub) Describe(_ context.Context, table string) ([]db.Column, error) {
	return []db.Column{{Name: "col_" + table}}, nil
}

func TestTableListSortBySize_ExpansionLandsOnRightDatasetAfterToggle(t *testing.T) {
	stub := &expandSizesStub{tableSizesStub: tableSizesStub{sizes: map[string]int64{"alpha": 512, "beta": 2048}}}
	m := loadedTableListWithClient(t, stub, []dataset.Dataset{
		{Name: "alpha", Table: "alpha", Kind: dataset.KindTable},
		{Name: "beta", Table: "beta", Kind: dataset.KindTable},
	})

	// Expand alpha (cursor starts there) but hold the load result.
	m, expandCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if expandCmd == nil {
		t.Fatal("expanding alpha should fire a load")
	}

	// Toggle to size order, which moves alpha below beta.
	m, sortCmd := pressSortKey(m)
	m = feedCmd(t, m, sortCmd)
	assertViewOrder(t, style.Plain(m.View()), "beta", "alpha")

	// The held expansion result lands now; it belongs to alpha, not to
	// whichever dataset now sits at alpha's old index.
	m = feedCmd(t, m, expandCmd)
	v := style.Plain(m.View())
	assertViewOrder(t, v, "beta", "alpha", "col_alpha")
	if strings.Contains(v, "col_beta") {
		t.Errorf("expansion result should not land on beta, got:\n%s", v)
	}
}

func TestTableListSortBySize_SurvivesReload(t *testing.T) {
	stub := &tableSizesStub{sizes: map[string]int64{"alpha": 512, "beta": 2048}}
	m := loadedTableListWithClient(t, stub, sortTestDatasets())

	m, cmd := pressSortKey(m)
	m = feedCmd(t, m, cmd)
	assertViewOrder(t, style.Plain(m.View()), "beta", "alpha", "delta", "epsilon", "gamma")

	// A refresh delivers the same datasets in load order again; size order
	// must be reapplied from the cache.
	m, _ = m.Update(views.TablesLoadedMsg(sortTestDatasets()))
	v := style.Plain(m.View())
	assertViewOrder(t, v, "beta", "alpha", "delta", "epsilon", "gamma")
	if !strings.Contains(v, "sort: size ↓  ·  s name") {
		t.Errorf("reload should keep the sort banner, got:\n%s", v)
	}
}

// groupedSizeDatasets loads shop first, then blog's tables out of size
// order, then a view-only vault group with no catalog size.
func groupedSizeDatasets() []dataset.Dataset {
	return []dataset.Dataset{
		{Name: "shop.orders", Table: "shop.orders", Kind: dataset.KindTable},
		{Name: "blog.comments", Table: "blog.comments", Kind: dataset.KindTable},
		{Name: "blog.posts", Table: "blog.posts", Kind: dataset.KindTable},
		{Name: "blog.media", Table: "blog.media", Kind: dataset.KindTable},
		{Name: "vault.notes", Table: "vault.notes", Kind: dataset.KindView},
	}
}

// groupedSizeStub sizes shop singly at 3.0 MB and blog as 2.0 MB + 1.0 MB +
// 512 KB = 3.5 MB summed, so blog wins on the sum despite having no single
// table larger than shop's. vault.notes is absent: views have no size.
func groupedSizeStub() *tableSizesStub {
	const mb = 1024 * 1024
	return &tableSizesStub{sizes: map[string]int64{
		"shop.orders":   3 * mb,
		"blog.comments": 512 * 1024,
		"blog.posts":    2 * mb,
		"blog.media":    mb,
	}}
}

// groupRowLine returns the rendered group-root line for name.
func groupRowLine(t *testing.T, view, name string) string {
	t.Helper()
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "▶ "+name) || strings.Contains(line, "▼ "+name) {
			return line
		}
	}
	t.Fatalf("view missing group row for %q, got:\n%s", name, view)
	return ""
}

func TestAC_TableListSortBySize_GroupsSortBySummedSize(t *testing.T) {
	m := loadedTableListWithClient(t, groupedSizeStub(), groupedSizeDatasets())

	// Load order is shop, blog, vault, with no size suffixes on group rows.
	v := style.Plain(m.View())
	assertViewOrder(t, v, "shop", "blog", "vault")
	for _, name := range []string{"shop", "blog", "vault"} {
		if line := groupRowLine(t, v, name); strings.Contains(line, "MB") || strings.Contains(line, "KB") {
			t.Errorf("name order group row %q should have no size suffix, got %q", name, line)
		}
	}

	// Park the cursor on the blog group root (Down from the shop root the
	// list opens on) so the toggle must carry it to that same group.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if !m.FocusedGroup() {
		t.Fatal("Down should land on the blog group root")
	}

	m, cmd := pressSortKey(m)
	m = feedCmd(t, m, cmd)
	v = style.Plain(m.View())

	// Summed sizes put blog (3.5 MB) ahead of shop (3.0 MB); the sizeless
	// vault group sorts last.
	assertViewOrder(t, v, "blog", "shop", "vault")
	if line := groupRowLine(t, v, "blog"); line != "" && !strings.Contains(line, "▶ blog  (3)  3.5 MB") {
		t.Errorf("blog group row should carry its summed size, got %q", line)
	}
	if line := groupRowLine(t, v, "shop"); line != "" && !strings.Contains(line, "▶ shop  (1)  3.0 MB") {
		t.Errorf("shop group row should carry its summed size, got %q", line)
	}
	if line := groupRowLine(t, v, "vault"); strings.Contains(line, "MB") || strings.Contains(line, "KB") {
		t.Errorf("sizeless group row should have no size suffix, got %q", line)
	}

	// Groups() stays the load-order lookup list the database picker uses.
	groups := m.Groups()
	want := []string{"shop", "blog", "vault"}
	if len(groups) != len(want) {
		t.Fatalf("Groups() = %+v, want %v in load order", groups, want)
	}
	for i, name := range want {
		if groups[i].Name != name {
			t.Errorf("Groups()[%d] = %q, want load order %v", i, groups[i].Name, want)
		}
	}

	// The cursor followed blog across the toggle: expanding the focused
	// group expands blog, whose members stay largest-first.
	m, _ = pressEnter(m)
	v = style.Plain(m.View())
	if !strings.Contains(v, "▼ blog  (3)  3.5 MB") {
		t.Errorf("focused group after toggle should be blog, got:\n%s", v)
	}
	assertViewOrder(t, v, "posts", "media", "comments")

	// Toggling back restores the load group order and drops every suffix.
	m, cmd = pressSortKey(m)
	if cmd != nil {
		t.Error("toggling back to name order should not fire a load")
	}
	v = style.Plain(m.View())
	assertViewOrder(t, v, "shop", "blog", "vault")
	if strings.Contains(v, "sort: size") {
		t.Errorf("name order should have no sort banner, got:\n%s", v)
	}
	for _, name := range []string{"shop", "blog", "vault"} {
		if line := groupRowLine(t, v, name); strings.Contains(line, "MB") || strings.Contains(line, "KB") {
			t.Errorf("name order group row %q should have no size suffix, got %q", name, line)
		}
	}
}

func TestTableListSortBySize_ScopedBannerShowsSummedSize(t *testing.T) {
	m := loadedTableListWithClient(t, groupedSizeStub(), groupedSizeDatasets())
	m, cmd := pressSortKey(m)
	m = feedCmd(t, m, cmd)

	m = m.SetScope("blog")
	v := style.Plain(m.View())
	if !strings.Contains(v, "db blog · 3 · 3.5 MB · d change · esc all") {
		t.Errorf("scoped banner should carry the summed size, got:\n%s", v)
	}
	assertViewOrder(t, v, "posts", "media", "comments")

	// On a narrow pane the banner wraps after the size, keeping both parts
	// from the same text the width check measured.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 32, Height: 12})
	v = style.Plain(m.View())
	if strings.Contains(v, "db blog · 3 · 3.5 MB · d change · esc all") {
		t.Errorf("narrow scoped banner should wrap, got:\n%s", v)
	}
	leadLine, tailLine := -1, -1
	for i, line := range strings.Split(v, "\n") {
		if strings.Contains(line, "db blog · 3 · 3.5 MB") {
			leadLine = i
		}
		if strings.Contains(line, "d change · esc all") {
			tailLine = i
		}
	}
	if leadLine < 0 || tailLine < 0 || leadLine == tailLine {
		t.Errorf("narrow banner should keep lead and tail on separate lines, got:\n%s", v)
	}

	// A scoped group with no known size shows no size in the banner.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m = m.SetScope("vault")
	v = style.Plain(m.View())
	if !strings.Contains(v, "db vault · 1 · d change · esc all") {
		t.Errorf("sizeless scoped banner should have no size, got:\n%s", v)
	}
}
