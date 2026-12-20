package views_test

import (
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

// makeResult builds a QueryResult for tests. HasMore is derived from page < totalPages.
// TotalRows and TotalPages are nil (SkipCount semantics). totalRows parameter is unused
// but kept for readability at call sites that describe the logical dataset size.
func makeResult(page, totalPages int, _ int64, cols []db.Column, rows []map[string]any) *dataset.QueryResult {
	hasMore := page < totalPages
	return &dataset.QueryResult{
		Columns:  cols,
		Rows:     rows,
		Page:     page,
		PageSize: 50,
		HasMore:  hasMore,
	}
}

func newModel(ds dataset.Dataset) views.RowBrowserModel {
	return views.NewRowBrowserModel(testTheme(), keys.Default(), nil, nil, ds, nil, nil)
}

func TestRowBrowserModel_StartsLoading(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	if !m.IsLoading() {
		t.Error("expected loading state initially")
	}
}

func TestRowBrowserModel_RowsLoaded(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// HasMore=true on page 1 of 3 — totals are not yet known.
	result := makeResult(1, 3, 150,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{
			{"id": int64(1), "name": "Alice"},
			{"id": int64(2), "name": "Bob"},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	if m.IsLoading() {
		t.Error("should not be loading after rows loaded")
	}
	if m.Page() != 1 {
		t.Errorf("expected page 1, got %d", m.Page())
	}
	// Totals are unknown until end-of-data is discovered.
	if _, ok := m.TotalPages(); ok {
		t.Error("TotalPages should not be known when HasMore=true")
	}
	if _, ok := m.TotalRows(); ok {
		t.Error("TotalRows should not be known when HasMore=true")
	}
}

func TestRowBrowserModel_RowsLoaded_LastPage_DiscoversTotal(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// HasMore=false on page 3 — totals are inferred.
	rows := []map[string]any{{"id": int64(1)}, {"id": int64(2)}}
	result := makeResult(3, 3, 0,
		[]db.Column{{Name: "id"}},
		rows,
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	if tp, ok := m.TotalPages(); !ok || tp != 3 {
		t.Errorf("expected TotalPages=3, got %d (ok=%v)", tp, ok)
	}
	// Inferred: (3-1)*50 + 2 = 102
	if tr, ok := m.TotalRows(); !ok || tr != 102 {
		t.Errorf("expected TotalRows=102, got %d (ok=%v)", tr, ok)
	}
}

func TestRowBrowserModel_NextPage(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	result := makeResult(1, 3, 150,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(1)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Press ]
	m, _ = m.Update(tea.KeyPressMsg{Code: '.', Text: "."})
	if !m.IsLoading() {
		t.Error("expected loading state after next page key")
	}

	// Simulate page 2 arriving
	result2 := makeResult(2, 3, 150,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(51)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result2))
	if m.Page() != 2 {
		t.Errorf("expected page 2, got %d", m.Page())
	}
}

func TestRowBrowserModel_PrevPage(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	result := makeResult(2, 3, 150,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(51)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Press [
	m, _ = m.Update(tea.KeyPressMsg{Code: ',', Text: ","})
	if !m.IsLoading() {
		t.Error("expected loading state after prev page key")
	}
}

func TestRowBrowserModel_NextPageAtLastPage(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// HasMore=false means this is the last page.
	result := makeResult(3, 3, 150, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Press ] on last page — should not trigger loading
	m, _ = m.Update(tea.KeyPressMsg{Code: '.', Text: "."})
	if m.IsLoading() {
		t.Error("should not load when already on last page (HasMore=false)")
	}
}

func TestRowBrowserModel_PrevPageAtFirstPage(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	result := makeResult(1, 3, 150, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Press [ on first page — should not trigger loading
	m, _ = m.Update(tea.KeyPressMsg{Code: ',', Text: ","})
	if m.IsLoading() {
		t.Error("should not load when already on first page")
	}
}

func TestRowBrowserModel_HorizontalScroll(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	cols := []db.Column{{Name: "id"}, {Name: "name"}, {Name: "email"}}
	rows := []map[string]any{{"id": int64(1), "name": "Alice", "email": "a@b.com"}}
	result := makeResult(1, 1, 2, cols, rows)

	// Narrow window (width=0): only 1 column fits, so cursor and scroll move together.
	t.Run("narrow", func(t *testing.T) {
		m := newModel(ds)
		m, _ = m.Update(views.RowsLoadedMsg(result))

		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if m.ColCursor() != 1 || m.ColOffset() != 1 {
			t.Errorf("after right: cursor=%d offset=%d, want cursor=1 offset=1", m.ColCursor(), m.ColOffset())
		}

		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
		if m.ColCursor() != 0 || m.ColOffset() != 0 {
			t.Errorf("after left: cursor=%d offset=%d, want cursor=0 offset=0", m.ColCursor(), m.ColOffset())
		}

		// Cannot go left past 0.
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
		if m.ColCursor() != 0 || m.ColOffset() != 0 {
			t.Errorf("past left boundary: cursor=%d offset=%d, want cursor=0 offset=0", m.ColCursor(), m.ColOffset())
		}
	})

	// Wide window (all columns visible): cursor moves without scrolling colOffset.
	t.Run("wide", func(t *testing.T) {
		m := newModel(ds)
		m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
		m, _ = m.Update(views.RowsLoadedMsg(result))

		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if m.ColCursor() != 1 || m.ColOffset() != 0 {
			t.Errorf("right in wide: cursor=%d offset=%d, want cursor=1 offset=0", m.ColCursor(), m.ColOffset())
		}

		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if m.ColCursor() != 2 || m.ColOffset() != 0 {
			t.Errorf("right again in wide: cursor=%d offset=%d, want cursor=2 offset=0", m.ColCursor(), m.ColOffset())
		}

		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
		if m.ColCursor() != 1 || m.ColOffset() != 0 {
			t.Errorf("left in wide: cursor=%d offset=%d, want cursor=1 offset=0", m.ColCursor(), m.ColOffset())
		}
	})
}

// --- Status bar tests ---

func TestRowBrowserModel_StatusLine_TotalUnknown(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// Page 2 with more pages ahead — total unknown.
	result := makeResult(2, 5, 0, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	sl := m.StatusLine()
	if !strings.Contains(sl, "users") {
		t.Errorf("StatusLine %q missing dataset name", sl)
	}
	if !strings.Contains(sl, "page 2") {
		t.Errorf("StatusLine %q missing page number", sl)
	}
	// Total must NOT appear.
	if strings.Contains(sl, "/") {
		t.Errorf("StatusLine %q must not show total pages when unknown", sl)
	}
}

func TestRowBrowserModel_StatusLine_TotalInferred(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// HasMore=false on page 3 — totals are inferred (tilde).
	rows := []map[string]any{{"id": 1}, {"id": 2}}
	result := makeResult(3, 3, 0, []db.Column{{Name: "id"}}, rows)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	sl := m.StatusLine()
	if !strings.Contains(sl, "page 3/3") {
		t.Errorf("StatusLine %q missing page 3/3", sl)
	}
	if !strings.Contains(sl, "~") {
		t.Errorf("StatusLine %q missing tilde for inferred total", sl)
	}
	// Inferred: (3-1)*50 + 2 = 102
	if !strings.Contains(sl, "102") {
		t.Errorf("StatusLine %q missing inferred row count 102", sl)
	}
}

func TestRowBrowserModel_StatusLine_TotalExact(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// Inject an exact-count result (simulating countLoadedMsg arriving).
	tp := 5
	tr := int64(247)
	countResult := &dataset.QueryResult{
		Page:       1,
		PageSize:   50,
		TotalRows:  &tr,
		TotalPages: &tp,
	}
	m, _ = m.Update(views.CountLoadedMsgForTest(countResult))
	// After count, model loads the last page. Inject that page result.
	pageResult := makeResult(5, 5, 0, []db.Column{{Name: "id"}}, []map[string]any{{"id": 1}})
	m, _ = m.Update(views.RowsLoadedMsg(pageResult))

	sl := m.StatusLine()
	if !strings.Contains(sl, "page 5/5") {
		t.Errorf("StatusLine %q missing page 5/5", sl)
	}
	if strings.Contains(sl, "~") {
		t.Errorf("StatusLine %q must not have tilde for exact total", sl)
	}
	if !strings.Contains(sl, "247") {
		t.Errorf("StatusLine %q missing exact row count 247", sl)
	}
}

func TestRowBrowserModel_StatusLine_FindingLastPage(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 3, 0, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Press G — sets "Finding last page..." status.
	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	sl := m.StatusLine()
	if !strings.Contains(sl, "Finding last page") {
		t.Errorf("StatusLine %q should show 'Finding last page...' after G", sl)
	}
}

func TestRowBrowserModel_ViewShowsPageStatusInPaneFooter(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	rows := []map[string]any{{"id": int64(1)}, {"id": int64(2)}}
	result := makeResult(1, 1, 0, []db.Column{{Name: "id"}}, rows)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	lines := strings.Split(v, "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, "page 1/1") {
		t.Errorf("last view line %q missing page status", last)
	}
	if !strings.Contains(last, "~2 rows") {
		t.Errorf("last view line %q missing inferred row total", last)
	}
	if strings.Contains(last, "users") {
		t.Errorf("last view line %q repeats the dataset name already in the pane title", last)
	}
}

func TestRowBrowserModel_View(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	result := makeResult(1, 1, 2,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{
			{"id": int64(1), "name": "Alice"},
			{"id": int64(2), "name": nil},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	if v == "" {
		t.Error("expected non-empty view")
	}
	// Should contain column headers
	for _, col := range []string{"id", "name"} {
		if !strings.Contains(v, col) {
			t.Errorf("view missing column header %q", col)
		}
	}
	// Should show row data
	if !strings.Contains(v, "Alice") {
		t.Error("view missing row data 'Alice'")
	}
	// NULL value should appear
	if !strings.Contains(v, "null") {
		t.Error("view missing null indicator")
	}
}

// --- Page size input tests ---

func TestRowBrowserModel_PageSizeInput_Open(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	if !m.IsPageSizeInputOpen() {
		t.Error("expected page size input open after 'P'")
	}
}

func TestRowBrowserModel_PageSizeInput_EscCloses(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.IsPageSizeInputOpen() {
		t.Error("expected page size input closed after Esc")
	}
}

func TestRowBrowserModel_PageSizeInput_ValidValue_TriggersLoad(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	reg := views.NewPageSizeRegistry(50)
	m := views.NewRowBrowserModel(testTheme(), keys.Default(), nil, nil, ds, reg, nil)
	result := makeResult(1, 3, 0, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	// Clear pre-filled value ("50") then type new value.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	for _, r := range "25" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.IsPageSizeInputOpen() {
		t.Error("page size input should be closed after valid Enter")
	}
	if reg.Get("users") != 25 {
		t.Errorf("registry should have page size 25 for 'users', got %d", reg.Get("users"))
	}
}

func TestRowBrowserModel_PageSizeInput_PreservesPosition(t *testing.T) {
	// Page 3, cursor at row 10, page size 50:
	//   absolute row = (3-1)*50 + 10 = 110
	// Shrink to 25: new page = 110/25+1 = 5, cursor in page = 110%25 = 10.
	ds := dataset.Dataset{Name: "users", Table: "users"}
	reg := views.NewPageSizeRegistry(50)
	m := views.NewRowBrowserModel(testTheme(), keys.Default(), nil, nil, ds, reg, nil)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})

	// Page 3 with 50 rows, HasMore=true.
	rows := make([]map[string]any, 50)
	for i := range rows {
		rows[i] = map[string]any{"id": i + 1}
	}
	result := makeResult(3, 10, 0, []db.Column{{Name: "id"}}, rows)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Move cursor to row 10.
	for range 10 {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if m.RowCursor() != 10 {
		t.Fatalf("pre-condition: cursor should be at row 10, got %d", m.RowCursor())
	}

	// Open page-size input, clear "50", type "25", Enter.
	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	for _, r := range "25" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Simulate the new load arriving on page 5 (with 25 rows).
	newRows := make([]map[string]any, 25)
	for i := range newRows {
		newRows[i] = map[string]any{"id": i + 1}
	}
	newResult := makeResult(5, 10, 0, []db.Column{{Name: "id"}}, newRows)
	m, _ = m.Update(views.RowsLoadedMsg(newResult))

	if m.Page() != 5 {
		t.Errorf("expected page 5, got %d", m.Page())
	}
	if m.RowCursor() != 10 {
		t.Errorf("expected cursor at row 10, got %d", m.RowCursor())
	}
	// Cursor must be visible: rowOffset ≤ cursor < rowOffset + visibleRows.
	vis := m.VisibleRowCount()
	off := m.RowOffset()
	if m.RowCursor() < off || (vis > 0 && m.RowCursor() >= off+vis) {
		t.Errorf("cursor %d not visible: offset=%d visible=%d", m.RowCursor(), off, vis)
	}
}

func TestRowBrowserModel_PageSizeInput_InvalidValue_ShowsError(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	// Clear the pre-filled value ("50") and type "0" (invalid).
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = m.Update(tea.KeyPressMsg{Code: '0', Text: "0"})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if !m.IsPageSizeInputOpen() {
		t.Error("page size input should remain open after invalid value")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, "must be between") {
		t.Errorf("view should show error message, got: %q", v)
	}
}

func TestRowBrowserModel_PageSizeInput_NonDigitDropped(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	reg := views.NewPageSizeRegistry(50)
	m := views.NewRowBrowserModel(testTheme(), keys.Default(), nil, nil, ds, reg, nil)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	// Type 'a' — should be silently dropped.
	m, _ = m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if !m.IsPageSizeInputOpen() {
		t.Error("page size input must remain open after non-digit")
	}
}

func TestRowBrowserModel_PageSizeInput_ViewRendered(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	v := style.Plain(m.View())
	if !strings.Contains(v, "Page size:") {
		t.Errorf("view should show 'Page size:' bar when P pressed, got:\n%s", v)
	}
}

// --- First/last page ---

func TestRowBrowserModel_FirstPage_g(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	result := makeResult(3, 5, 0, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Press g — should load page 1.
	m, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if !m.IsLoading() {
		t.Error("expected loading after 'g' (first page)")
	}
}

func TestRowBrowserModel_FirstPage_Home(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	result := makeResult(3, 5, 0, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	if !m.IsLoading() {
		t.Error("expected loading after Home key (first page)")
	}
}

func TestRowBrowserModel_LastPage_G_SetsStatus(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	result := makeResult(1, 5, 0, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	sl := m.StatusLine()
	if !strings.Contains(sl, "Finding last page") {
		t.Errorf("after G, status should show 'Finding last page...', got: %q", sl)
	}
}

// --- Filter modal tests ---

func TestRowBrowserModel_FilterModal_Open(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	if !m.IsFilterModalOpen() {
		t.Error("expected filter modal open after 'q'")
	}
}

func TestRowBrowserModel_FilterModal_Cancel(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.IsFilterModalOpen() {
		t.Error("expected filter modal closed after esc")
	}
}

func TestRowBrowserModel_FilterModal_Apply(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	// Apply with Ctrl+J closes modal
	m, _ = m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	if m.IsFilterModalOpen() {
		t.Error("expected filter modal closed after Ctrl+J")
	}
}

// --- Local search tests ---

func TestRowBrowserModel_LocalSearch_Open(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if !m.IsLocalSearchInputActive() {
		t.Error("expected local search input active after '/'")
	}
}

func TestRowBrowserModel_LocalSearch_CloseWithEsc(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.IsLocalSearchInputActive() {
		t.Error("expected local search input closed after esc")
	}
}

func TestRowBrowserModel_LocalSearch_FilteredView(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 3,
		[]db.Column{{Name: "name"}},
		[]map[string]any{
			{"name": "Alice"},
			{"name": "Bob"},
			{"name": "Alice2"},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Open search and type "alice"
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "alice" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	v := style.Plain(m.View())
	// Matching rows visible
	if !strings.Contains(v, "Alice") {
		t.Error("filtered view should show Alice")
	}
	if !strings.Contains(v, "Alice2") {
		t.Error("filtered view should show Alice2")
	}
	// Non-matching row must NOT appear
	if strings.Contains(v, "Bob") {
		t.Error("filtered view must not show Bob")
	}

	// arrow keys navigate matches — no crash and input stays closed
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})

	if m.IsLocalSearchInputActive() {
		t.Error("search input should be closed after Enter")
	}
}

func TestRowBrowserModel_LocalSearch_FlashOnCommit(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 2,
		[]db.Column{{Name: "name"}},
		[]map[string]any{{"name": "Alice"}, {"name": "Bob"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "alice" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("Enter with active query must return a tick cmd for the flash")
	}
	if !m.IsLocalSearchFlashing() {
		t.Error("localSearchFlashing must be true immediately after Enter")
	}

	// Simulate flash expiry.
	m, _ = m.Update(views.LocalSearchFlashExpiredMsgForTest())
	if m.IsLocalSearchFlashing() {
		t.Error("localSearchFlashing must be false after expiry message")
	}
}

func TestRowBrowserModel_LocalSearch_OnFocusGained_Flashes(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Open, type, commit (hold the search).
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "foo" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	// Expire the commit flash so state is calm.
	m, _ = m.Update(views.LocalSearchFlashExpiredMsgForTest())

	m2, cmd := m.OnFocusGained()
	if cmd == nil {
		t.Error("OnFocusGained with held search must return a tick cmd")
	}
	if !m2.IsLocalSearchFlashing() {
		t.Error("OnFocusGained must set localSearchFlashing=true when search is held")
	}
}

func TestRowBrowserModel_LocalSearch_OnFocusGained_NoSearch(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	_, cmd := m.OnFocusGained()
	if cmd != nil {
		t.Error("OnFocusGained with no search must return nil cmd")
	}
}

func TestRowBrowserModel_LocalSearch_HeldBarVisible(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 2,
		[]db.Column{{Name: "name"}},
		[]map[string]any{{"name": "Alice"}, {"name": "Bob"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "alice" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.IsLocalSearchInputActive() {
		t.Fatal("expected search input closed after Enter")
	}
	v := style.Plain(m.View())
	if !strings.Contains(v, `"alice"`) {
		t.Errorf("held search bar must show quoted query, got:\n%s", v)
	}
	if !strings.Contains(v, "esc clear") {
		t.Errorf("held search bar must show 'esc clear' hint, got:\n%s", v)
	}
	if !strings.Contains(v, "↑/↓ navigate") {
		t.Errorf("held search bar must show '↑/↓ navigate' hint, got:\n%s", v)
	}
}

func TestRowBrowserModel_LocalSearch_ArrowNavigation(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 3,
		[]db.Column{{Name: "name"}},
		[]map[string]any{
			{"name": "Alice"},
			{"name": "Bob"},
			{"name": "Alice2"},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// commit a search that matches two rows
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "alice" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// initial cursor is at match 0 — Alice is selected, Alice2 also visible
	v := style.Plain(m.View())
	if !strings.Contains(v, "Alice") {
		t.Error("first match (Alice) must be visible initially")
	}

	// Down should advance to match 1
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	v = style.Plain(m.View())
	if !strings.Contains(v, "Alice2") {
		t.Error("second match (Alice2) must be visible after Down")
	}

	// Up should go back to match 0 — no crash
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.IsLocalSearchInputActive() {
		t.Error("search input must stay closed during arrow navigation")
	}
}

func TestRowBrowserModel_StatusLine_LocalSearchHeld(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "alice" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	sl := m.StatusLine()
	if strings.Contains(sl, "search:") {
		t.Errorf("StatusLine must not include search text when held (bar is in the view): %q", sl)
	}
	if !strings.Contains(sl, "users") {
		t.Errorf("StatusLine must show dataset name when search is held, got: %q", sl)
	}
}

func TestRowBrowserModel_QuickFilter_Open(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{{"id": int64(1), "name": "Alice"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: '=', Text: "="})
	if !m.IsFilterModalOpen() {
		t.Error("expected filter modal open after '='")
	}
}

// --- Sort tests ---

func TestRowBrowserModel_Sort_Cycle(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 2,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{{"id": int64(1), "name": "Alice"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// colCursor=0 → sort on "id"
	// First s: ASC
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	s := m.ActiveSort()
	if len(s) == 0 || s[0].Column != "id" || s[0].Desc {
		t.Errorf("expected sort id ASC, got %v", s)
	}

	// Second s: DESC
	m, _ = m.Update(views.RowsLoadedMsg(result)) // loaded first to unblock
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	s = m.ActiveSort()
	if len(s) == 0 || s[0].Column != "id" || !s[0].Desc {
		t.Errorf("expected sort id DESC, got %v", s)
	}

	// Third s: clear sort
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	s = m.ActiveSort()
	if len(s) != 0 {
		t.Errorf("expected no sort, got %v", s)
	}
}

func TestRowBrowserModel_Sort_ViewIndicator(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(1)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	v := style.Plain(m.View())
	if !strings.Contains(v, "↑") {
		t.Error("expected ↑ indicator in view after sort ASC")
	}
}

func TestRowBrowserModel_Sort_PillVisible(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "price"}},
		[]map[string]any{{"price": 9.99}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})

	v := style.Plain(m.View())
	if !strings.Contains(v, "price") || !strings.Contains(v, "↑") {
		t.Errorf("View missing sort pill (price ↑), got:\n%s", v)
	}
}

func TestRowBrowserModel_Sort_ClearsTotalOnChange(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)

	// Load last page (infers total).
	result := makeResult(3, 3, 0, []db.Column{{Name: "id"}}, []map[string]any{{"id": 1}})
	m, _ = m.Update(views.RowsLoadedMsg(result))

	if _, ok := m.TotalPages(); !ok {
		t.Fatal("expected TotalPages to be known after last page")
	}

	// Sort change must clear the discovered total.
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	if _, ok := m.TotalPages(); ok {
		t.Error("TotalPages should be cleared after sort change")
	}
}

// --- Export menu test ---

func TestRowBrowserModel_ExportMenu_Open(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !m.ExportMenuActive() {
		t.Error("expected export menu active after 'e'")
	}

	// Esc closes it
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.ExportMenuActive() {
		t.Error("expected export menu closed after esc")
	}
}

func TestRowBrowserModel_NeedsBackKey(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	if m.NeedsBackKey() {
		t.Error("NeedsBackKey should be false in normal mode")
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	if !m.NeedsBackKey() {
		t.Error("NeedsBackKey should be true when filter modal is open")
	}
}

func TestRowBrowserModel_NeedsBackKey_PageSizeInput(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	result := makeResult(1, 1, 1, []db.Column{{Name: "id"}}, nil)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	m, _ = m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	if !m.NeedsBackKey() {
		t.Error("NeedsBackKey should be true when page size input is open")
	}
}

// --- FK drill-down tests ---

func TestRowBrowserModel_RowCursor_Down(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 2,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{
			{"id": int64(1), "customer_id": int64(100)},
			{"id": int64(2), "customer_id": int64(101)},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	if m.RowCursor() != 0 {
		t.Errorf("expected row cursor 0 initially, got %d", m.RowCursor())
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.RowCursor() != 1 {
		t.Errorf("expected row cursor 1 after down, got %d", m.RowCursor())
	}

	// Cannot go past last row
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.RowCursor() != 1 {
		t.Errorf("expected row cursor still 1 at boundary, got %d", m.RowCursor())
	}
}

func TestRowBrowserModel_RowCursor_Up(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 2,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(1)}, {"id": int64(2)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.RowCursor() != 0 {
		t.Errorf("expected row cursor 0 after up, got %d", m.RowCursor())
	}

	// Cannot go above 0
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.RowCursor() != 0 {
		t.Errorf("expected row cursor still 0 at boundary, got %d", m.RowCursor())
	}
}

func TestRowBrowserModel_FKsLoaded(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)

	fks := []db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}
	m, _ = m.Update(views.FKsLoadedMsg(fks))

	if len(m.ForeignKeys()) != 1 {
		t.Errorf("expected 1 FK, got %d", len(m.ForeignKeys()))
	}
	if m.ForeignKeys()[0].Column != "customer_id" {
		t.Errorf("unexpected FK column: %s", m.ForeignKeys()[0].Column)
	}
}

func TestRowBrowserModel_DrillDown_OnFKCell(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": int64(1001)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	// Navigate to customer_id column
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})

	// Press Enter to drill down
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if !m.IsLoading() {
		t.Error("expected loading state after drill-down")
	}
	if m.DrillDepth() != 1 {
		t.Errorf("expected drill depth 1, got %d", m.DrillDepth())
	}
}

func TestRowBrowserModel_DrillDown_OnNonFKCell(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": int64(1001)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	// colCursor=0 (id column) — not an FK
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.DrillDepth() != 0 {
		t.Errorf("expected drill depth 0, got %d", m.DrillDepth())
	}
	if m.IsLoading() {
		t.Error("should not be loading after Enter on non-FK cell")
	}
}

func TestRowBrowserModel_DrillDown_NullFKCell(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": nil}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.DrillDepth() != 0 {
		t.Error("should not drill into null FK cell")
	}
}

func TestRowBrowserModel_PopDrillStack(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": int64(1001)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	// Drill down
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.DrillDepth() != 1 {
		t.Fatalf("setup: expected drill depth 1, got %d", m.DrillDepth())
	}

	// Press Esc to pop
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	if m.DrillDepth() != 0 {
		t.Errorf("expected drill depth 0 after esc, got %d", m.DrillDepth())
	}
	if m.IsLoading() {
		t.Error("should not be loading after pop")
	}
}

func TestRowBrowserModel_NeedsBackKey_WithDrillStack(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": int64(1001)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if !m.NeedsBackKey() {
		t.Error("NeedsBackKey should be true when drill stack is non-empty")
	}
}

func TestRowBrowserModel_DrillStack_Rendering(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": int64(1001)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	// Drill down
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Load child rows
	childResult := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{{"id": int64(1001), "name": "Jane Smith"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(childResult))

	v := style.Plain(m.View())
	if !strings.Contains(v, "orders") {
		t.Error("view should contain parent table name 'orders'")
	}
	if !strings.Contains(v, "customer_id") {
		t.Error("view should contain FK breadcrumb with column name 'customer_id'")
	}
	if !strings.Contains(v, "Jane Smith") {
		t.Error("view should contain child data 'Jane Smith'")
	}
}

func TestRowBrowserModel_DrillDown_MultiLevel(t *testing.T) {
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})

	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "customer_id"}},
		[]map[string]any{{"id": int64(42), "customer_id": int64(1001)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
	}))

	// First drill
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	customerResult := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}, {Name: "address_id"}},
		[]map[string]any{{"id": int64(1001), "address_id": int64(5)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(customerResult))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "address_id", ReferencedTable: "addresses", ReferencedColumn: "id"},
	}))

	if m.DrillDepth() != 1 {
		t.Fatalf("expected drill depth 1, got %d", m.DrillDepth())
	}

	// Second drill
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.DrillDepth() != 2 {
		t.Errorf("expected drill depth 2, got %d", m.DrillDepth())
	}

	// Pop twice
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.DrillDepth() != 1 {
		t.Errorf("after first pop, expected depth 1, got %d", m.DrillDepth())
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.DrillDepth() != 0 {
		t.Errorf("after second pop, expected depth 0, got %d", m.DrillDepth())
	}
}

func TestRowBrowserModel_DrillDown_CompositeFKGraceful(t *testing.T) {
	// Two FK columns on the same table — should drill on the selected one without crashing.
	ds := dataset.Dataset{Name: "order_items", Table: "order_items"}
	m := newModel(ds)
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "order_id"}, {Name: "product_id"}},
		[]map[string]any{{"order_id": int64(1), "product_id": int64(2)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(views.FKsLoadedMsg([]db.ForeignKey{
		{Column: "order_id", ReferencedTable: "orders", ReferencedColumn: "id"},
		{Column: "product_id", ReferencedTable: "products", ReferencedColumn: "id"},
	}))

	// Navigate to product_id column
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.DrillDepth() != 1 {
		t.Errorf("expected drill depth 1, got %d", m.DrillDepth())
	}
	if !m.IsLoading() {
		t.Error("expected loading after drill-down into product_id")
	}
}

// --- HD: Column header display tests ---

// HD01: multi-sort shows ↑¹ and ↓² adjacent to sorted column names.
func TestAC_HD01_MultiSortHeaderSuperscripts(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "name"}, {Name: "id"}},
		[]map[string]any{{"name": "Alice", "id": int64(1)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Inject multi-sort directly via S key + sort manager confirm path.
	// Use S to open manager, then Enter to confirm with a pre-built sort.
	// Instead, directly set state through the test-visible row browser Update path:
	// First press s on "name" (cursor=0) → single sort name ASC.
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // name ASC
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Move cursor to "id" and press s → should open sort manager with name+id.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})   // cursor → id
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // opens overlay
	// Confirm sort manager (press enter).
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	if !strings.Contains(v, "↑¹") {
		t.Errorf("expected ↑¹ marker on name, got:\n%s", v)
	}
	if !strings.Contains(v, "↑²") {
		t.Errorf("expected ↑² marker on id, got:\n%s", v)
	}
}

// HD02: nil sort → no superscript markers.
func TestAC_HD02_NoSortNoSuperscripts(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "name"}, {Name: "id"}},
		[]map[string]any{{"name": "Alice", "id": int64(1)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	for _, marker := range []string{"↑¹", "↓¹", "↑²", "↓²"} {
		if strings.Contains(v, marker) {
			t.Errorf("expected no superscript %q when no sort, got:\n%s", marker, v)
		}
	}
}

// HD03: unsorted columns in multi-sort have no sort marker.
func TestAC_HD03_UnsortedColumnsNoMarker(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "name"}, {Name: "id"}, {Name: "email"}},
		[]map[string]any{{"name": "Alice", "id": int64(1), "email": "a@b.com"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Sort only on "name".
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // name ASC
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	// "id" and "email" columns should have no sort markers.
	if strings.Contains(v, "↑²") || strings.Contains(v, "↓²") {
		t.Errorf("expected no ↑²/↓² on unsorted columns, got:\n%s", v)
	}
}

// --- PL: Pill bar display tests ---

// PL01: multi-sort pill shows both columns and a separator.
func TestAC_PL01_MultiSortPillBothColumns(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "name"}, {Name: "created_at"}},
		[]map[string]any{{"name": "Alice", "created_at": "2024-01-01"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Sort on name ASC, then move to created_at and open manager → pre-added.
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // name ASC
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})   // cursor → created_at
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // opens manager with name+created_at
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	if !strings.Contains(v, "name") {
		t.Errorf("expected 'name' in sort pill, got:\n%s", v)
	}
	if !strings.Contains(v, "created_at") {
		t.Errorf("expected 'created_at' in sort pill, got:\n%s", v)
	}
	if !strings.Contains(v, "·") {
		t.Errorf("expected separator '·' in multi-sort pill, got:\n%s", v)
	}
}

// PL02: nil sort → no sort pill.
func TestAC_PL02_NoSortNoPill(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(1)}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	// No sort arrow glyphs should appear in pill area.
	if strings.Contains(v, "↑¹") || strings.Contains(v, "↓¹") {
		t.Errorf("expected no sort pill when sort is nil, got:\n%s", v)
	}
}

// PL03: single-element sort → pill contains column and direction without separator.
func TestAC_PL03_SingleSortPillNoSeparator(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	result := makeResult(1, 1, 1,
		[]db.Column{{Name: "name"}},
		[]map[string]any{{"name": "Alice"}},
	)
	m, _ = m.Update(views.RowsLoadedMsg(result))
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // name ASC
	m, _ = m.Update(views.RowsLoadedMsg(result))

	v := style.Plain(m.View())
	if !strings.Contains(v, "name") {
		t.Errorf("expected 'name' in sort pill, got:\n%s", v)
	}
	if !strings.Contains(v, "↑") {
		t.Errorf("expected ↑ in sort pill, got:\n%s", v)
	}
	if strings.Contains(v, "·") {
		t.Errorf("expected no separator '·' for single sort, got:\n%s", v)
	}
}

// --- g/G goto first/last row tests ---

// g on page 1 snaps the row cursor from a mid-page position back to row 0.
func TestRowBrowserModel_FirstPage_g_OnPage1_SnapsCursorToZero(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	rows := make([]map[string]any, 0, 10)
	for i := 0; i < 10; i++ {
		rows = append(rows, map[string]any{"id": int64(i)})
	}
	result := makeResult(1, 1, 10, []db.Column{{Name: "id"}}, rows)
	m, _ = m.Update(views.RowsLoadedMsg(result))

	// Walk down a few rows.
	for i := 0; i < 5; i++ {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if m.RowCursor() != 5 {
		t.Fatalf("pre-condition: rowCursor should be 5, got %d", m.RowCursor())
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if m.IsLoading() {
		t.Errorf("g on page 1 should not trigger a page load")
	}
	if m.RowCursor() != 0 {
		t.Errorf("after g on page 1, rowCursor should snap to 0, got %d", m.RowCursor())
	}
	if m.RowOffset() != 0 {
		t.Errorf("after g on page 1, rowOffset should be 0, got %d", m.RowOffset())
	}
}

// G when already on the last known page short-circuits to the last row of the
// current page without issuing a new query.
func TestRowBrowserModel_LastPage_G_ShortCircuitOnLastPage(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// Seed the model with an exact total of 1 page so the short-circuit applies.
	tp := 1
	tr := int64(5)
	countResult := &dataset.QueryResult{
		Page:       1,
		PageSize:   50,
		TotalRows:  &tr,
		TotalPages: &tp,
	}
	m, _ = m.Update(views.CountLoadedMsgForTest(countResult))
	pageResult := makeResult(1, 1, 5,
		[]db.Column{{Name: "id"}},
		[]map[string]any{
			{"id": int64(1)},
			{"id": int64(2)},
			{"id": int64(3)},
			{"id": int64(4)},
			{"id": int64(5)},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(pageResult))
	// The count flow placed the cursor on the last row. Walk it back to row 0
	// so we can verify the short-circuit moves it.
	for m.RowCursor() > 0 {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	}
	if m.RowCursor() != 0 {
		t.Fatalf("pre-condition: rowCursor should be 0, got %d", m.RowCursor())
	}

	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})

	if m.IsLoading() {
		t.Errorf("G on the known-last page should not trigger a load")
	}
	sl := m.StatusLine()
	if strings.Contains(sl, "Finding last page") {
		t.Errorf("G on known-last page should NOT show 'Finding last page', got: %q", sl)
	}
	if m.RowCursor() != 4 {
		t.Errorf("after G short-circuit, rowCursor should be last row (4), got %d", m.RowCursor())
	}
}

// G from an earlier page issues a COUNT then loads the last page, and the
// cursor lands on the last row of the loaded page (not row 0).
func TestRowBrowserModel_LastPage_G_LandsOnLastRow(t *testing.T) {
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newModel(ds)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// Initial page-1 load.
	page1 := makeResult(1, 3, 0, []db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(1)}, {"id": int64(2)}})
	m, _ = m.Update(views.RowsLoadedMsg(page1))

	// G triggers COUNT (no short-circuit because totals aren't exact yet).
	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})

	// Simulate the COUNT response — totalPages 3.
	tp := 3
	tr := int64(7)
	countResult := &dataset.QueryResult{
		Page:       1,
		PageSize:   50,
		TotalRows:  &tr,
		TotalPages: &tp,
	}
	m, _ = m.Update(views.CountLoadedMsgForTest(countResult))

	// Now the model is loading page 3. Simulate the page arriving with 3 rows.
	page3 := makeResult(3, 3, 7, []db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(5)}, {"id": int64(6)}, {"id": int64(7)}})
	m, _ = m.Update(views.RowsLoadedMsg(page3))

	if m.IsLoading() {
		t.Errorf("model should no longer be loading after last page arrives")
	}
	if m.RowCursor() != 2 {
		t.Errorf("after G + page load, rowCursor should be last row (2), got %d", m.RowCursor())
	}
	// Viewport should keep the last row visible.
	off := m.RowOffset()
	vis := m.VisibleRowCount()
	if vis > 0 && (m.RowCursor() < off || m.RowCursor() >= off+vis) {
		t.Errorf("last row not visible: cursor=%d offset=%d visible=%d", m.RowCursor(), off, vis)
	}
}

// --- Refresh view ---

func TestRowBrowserModel_RefreshView_KeepsViewWhileLoading(t *testing.T) {
	stub := &queryStub{columns: []db.Column{{Name: "id"}, {Name: "name"}}}
	m := newStubRowBrowser(perspectiveStubDataset(), stub)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	initial := makeResult(1, 1, 2,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{
			{"id": int64(1), "name": "Alice"},
			{"id": int64(2), "name": "Bob"},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(initial))
	m = holdSearch(m, "Ali")

	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if !m.IsLoading() {
		t.Fatal("pressing r must put the model in loading state")
	}
	if cmd == nil {
		t.Fatal("pressing r with an executor must return a load command")
	}
	if m.Err() != nil {
		t.Fatalf("refresh should clear error, got %v", m.Err())
	}

	v := style.Plain(m.View())
	for _, want := range []string{"Alice", "name = 'Alice'", "id ↓", `search: "Ali"`, "querying…"} {
		if !strings.Contains(v, want) {
			t.Errorf("view while refreshing must contain %q, got:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Bob") {
		t.Errorf("view while refreshing must keep the local search applied, got:\n%s", v)
	}
	if strings.Contains(v, "Loading...") {
		t.Errorf("refresh with an existing result must keep the table, not show full-screen loading, got:\n%s", v)
	}
}

func TestRowBrowserModel_RefreshView_NilExecutor(t *testing.T) {
	m := newModel(perspectiveStubDataset())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = m.Update(views.RowsLoadedMsg(makeResult(1, 1, 1,
		[]db.Column{{Name: "id"}},
		[]map[string]any{{"id": int64(1)}},
	)))

	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if !m.IsLoading() {
		t.Error("refresh without an executor should still set loading")
	}
	if cmd != nil {
		t.Error("refresh without an executor must return a nil command")
	}
}

func TestRowBrowserModel_RefreshView_ReloadsPageAndPreservesState(t *testing.T) {
	stub := &queryStub{
		columns: []db.Column{{Name: "id"}, {Name: "name"}},
		rows: []map[string]any{
			{"id": int64(3), "name": "Alicia"},
			{"id": int64(4), "name": "Robert"},
		},
	}
	m := newStubRowBrowser(perspectiveStubDataset(), stub)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	initial := makeResult(2, 3, 0,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{
			{"id": int64(1), "name": "Alice"},
			{"id": int64(2), "name": "Bobby"},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(initial))
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = holdSearch(m, "ob")

	before := style.Plain(m.View())
	if !strings.Contains(before, "Bobby") || !strings.Contains(before, `search: "ob"`) {
		t.Fatalf("setup: expected held search to show Bobby, got:\n%s", before)
	}

	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if !m.IsLoading() {
		t.Fatal("pressing r must start loading")
	}
	m = feedMessages(m, runCmd(t, cmd))

	if m.IsLoading() {
		t.Error("model should not be loading after the refresh result arrives")
	}
	if m.Err() != nil {
		t.Fatalf("refresh failed: %v", m.Err())
	}
	if m.Page() != 2 {
		t.Errorf("refresh must stay on page 2, got page %d", m.Page())
	}
	if m.RowCursor() != 1 {
		t.Errorf("refresh must keep cursor at row 1, got %d", m.RowCursor())
	}
	if got := m.Filters(); len(got) != 1 || got[0].Column != "name" || got[0].Value != "Alice" {
		t.Errorf("filters changed across refresh: %+v", got)
	}
	if got := m.ActiveSort(); len(got) != 1 || got[0].Column != "id" || !got[0].Desc {
		t.Errorf("sort changed across refresh: %+v", got)
	}

	v := style.Plain(m.View())
	for _, want := range []string{"Robert", "name = 'Alice'", "id ↓", `search: "ob"`, "query took "} {
		if !strings.Contains(v, want) {
			t.Errorf("view after refresh must contain %q, got:\n%s", want, v)
		}
	}
	for _, stale := range []string{"Bobby", "Alicia"} {
		if strings.Contains(v, stale) {
			t.Errorf("view after refresh must not contain %q, got:\n%s", stale, v)
		}
	}

	if len(stub.calls) != 1 {
		t.Fatalf("expected one query, got %d", len(stub.calls))
	}
	call := stub.calls[0]
	if !strings.Contains(call.sql, "WHERE name = ?") || !strings.Contains(call.sql, "ORDER BY id DESC") {
		t.Errorf("refresh query lost filters or sort: %s", call.sql)
	}
	if len(call.args) != 3 || call.args[0] != "Alice" || call.args[1] != 51 || call.args[2] != 50 {
		t.Errorf("refresh query args = %#v, want [Alice 51 50] (page 2, page size 50)", call.args)
	}

	// A second refresh clears the previous duration while the query runs.
	m, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	v = style.Plain(m.View())
	if !strings.Contains(v, "querying…") {
		t.Errorf("view during second refresh must show querying…, got:\n%s", v)
	}
	if strings.Contains(v, "query took ") {
		t.Errorf("view during second refresh must clear the old duration, got:\n%s", v)
	}
}

func TestRowBrowserModel_RefreshView_RetriesAfterInitialError(t *testing.T) {
	stub := &queryStub{
		columns: []db.Column{{Name: "id"}, {Name: "name"}},
		rows:    []map[string]any{{"id": int64(1), "name": "Alice"}},
	}
	m := newStubRowBrowser(perspectiveStubDataset(), stub)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = m.Update(views.ErrMsg{Err: errors.New("connection reset")})

	v := style.Plain(m.View())
	if !strings.Contains(v, "Error: connection reset") {
		t.Fatalf("setup: expected full-screen error, got:\n%s", v)
	}

	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if !m.IsLoading() || m.Err() != nil {
		t.Fatalf("refresh from initial error: loading=%v err=%v, want loading=true err=nil", m.IsLoading(), m.Err())
	}
	if cmd == nil {
		t.Fatal("refresh from initial error must return a load command")
	}
	m = feedMessages(m, runCmd(t, cmd))

	if m.IsLoading() || m.Err() != nil {
		t.Fatalf("after retry: loading=%v err=%v, want both clear", m.IsLoading(), m.Err())
	}
	if m.Page() != 1 {
		t.Errorf("refresh without a result must load page 1, got %d", m.Page())
	}
	v = style.Plain(m.View())
	if !strings.Contains(v, "Alice") || !strings.Contains(v, "query took ") {
		t.Errorf("view after retry must show rows and duration, got:\n%s", v)
	}
	last := stub.calls[len(stub.calls)-1]
	if len(last.args) != 3 || last.args[2] != 0 {
		t.Errorf("retry should load offset 0 (page 1), args = %#v", last.args)
	}
}

func TestRowBrowserModel_RefreshView_ErrorKeepsOldResult(t *testing.T) {
	stub := &queryStub{columns: []db.Column{{Name: "id"}, {Name: "name"}}}
	ds := dataset.Dataset{Name: "users", Table: "users"}
	m := newStubRowBrowser(ds, stub)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	initial := makeResult(1, 1, 2,
		[]db.Column{{Name: "id"}, {Name: "name"}},
		[]map[string]any{
			{"id": int64(1), "name": "Alice"},
			{"id": int64(2), "name": "Bob"},
		},
	)
	m, _ = m.Update(views.RowsLoadedMsg(initial))

	stub.queryErr = errors.New("connection lost")
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = feedMessages(m, runCmd(t, cmd))

	if m.IsLoading() {
		t.Error("model should not be loading after failed refresh")
	}
	if m.Err() == nil {
		t.Fatal("expected the refresh error to be recorded")
	}
	v := style.Plain(m.View())
	for _, want := range []string{"Alice", "Bob", "Error:", "connection lost"} {
		if !strings.Contains(v, want) {
			t.Errorf("view after failed refresh must contain %q, got:\n%s", want, v)
		}
	}
	if strings.Contains(v, "querying…") {
		t.Errorf("failed refresh must replace the spinner line, got:\n%s", v)
	}
	if strings.Contains(v, "query took ") {
		t.Errorf("failed refresh must not show a duration, got:\n%s", v)
	}

	// The old result stays usable after a failed refresh.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.RowCursor() != 1 {
		t.Errorf("cursor should still move over the old result, got %d", m.RowCursor())
	}
}
