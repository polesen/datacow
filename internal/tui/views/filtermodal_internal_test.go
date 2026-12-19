package views

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/style"
)

var (
	enterMsg = tea.KeyPressMsg{Code: tea.KeyEnter}
	downMsg  = tea.KeyPressMsg{Code: tea.KeyDown}
	tabMsg   = tea.KeyPressMsg{Code: tea.KeyTab}
	ctrlRMsg = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	ctrlSMsg = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
)

func teaKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

type stubFilterData struct {
	count      int64
	countErr   error
	countCalls int

	values    []string
	valuesErr error
	requested []string
}

func (s *stubFilterData) Count(_ context.Context, _ dataset.Dataset, _ []dataset.Filter) (int64, error) {
	s.countCalls++
	return s.count, s.countErr
}

func (s *stubFilterData) DistinctValues(_ context.Context, _ dataset.Dataset, column string, _ int) ([]string, error) {
	s.requested = append(s.requested, column)
	return s.values, s.valuesErr
}

// blockingFilterData reports the context of each Count call and waits for
// cancellation, so tests can prove in-flight counts are canceled without
// sleeping.
type blockingFilterData struct {
	started chan context.Context
}

func newBlockingFilterData() *blockingFilterData {
	return &blockingFilterData{started: make(chan context.Context, 4)}
}

func (s *blockingFilterData) Count(ctx context.Context, _ dataset.Dataset, _ []dataset.Filter) (int64, error) {
	s.started <- ctx
	<-ctx.Done()
	return 0, ctx.Err()
}

func (s *blockingFilterData) DistinctValues(context.Context, dataset.Dataset, string, int) ([]string, error) {
	return nil, nil
}

func waitForCountStart(t *testing.T, started <-chan context.Context) context.Context {
	t.Helper()
	select {
	case ctx := <-started:
		return ctx
	case <-time.After(2 * time.Second):
		t.Fatal("count command did not start")
		return nil
	}
}

func waitForCountCancel(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight count was not canceled")
	}
}

func internalTestCols() []db.Column {
	return []db.Column{
		{Name: "id", Type: "integer"},
		{Name: "status", Type: "text"},
		{Name: "payload", Type: "jsonb"},
		{Name: "active", Type: "boolean"},
	}
}

func internalModal(data FilterData, filters []dataset.Filter) FilterModalModel {
	theme := style.New(true)
	ds := dataset.Dataset{Name: "orders", Table: "orders"}
	return NewFilterModal(theme, ds, internalTestCols(), filters, data).SetSize(100, 30)
}

func internalType(m FilterModalModel, text string) FilterModalModel {
	for _, r := range text {
		m, _ = m.Update(teaKey(r))
	}
	return m
}

// TestFilterModalCountDebounce drives the preview tick and count message by
// hand so the sequence guard is exercised without timers.
func TestFilterModalCountDebounce(t *testing.T) {
	data := &stubFilterData{count: 42}
	m := internalModal(data, nil)

	m, tick := m.schedulePreview()
	msg := tick()
	m, countCmd := m.Update(msg)
	if countCmd == nil {
		t.Fatal("preview tick produced no count command")
	}
	m, _ = m.Update(countCmd())

	if m.matchCount == nil || *m.matchCount != 42 {
		t.Fatalf("matchCount = %v, want 42", m.matchCount)
	}
	if data.countCalls != 1 {
		t.Errorf("Count called %d times, want 1", data.countCalls)
	}
	if got := m.statusText(); !strings.Contains(got, "42 rows match") {
		t.Errorf("statusText = %q, want a 42-row match", got)
	}
}

func TestFilterModalCountIgnoresStaleSequence(t *testing.T) {
	data := &stubFilterData{count: 7}
	m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

	m, tick := m.schedulePreview()
	m, countCmd := m.Update(tick())
	m, _ = m.Update(countCmd())
	if m.matchCount == nil || *m.matchCount != 7 {
		t.Fatalf("matchCount = %v, want 7", m.matchCount)
	}

	// A late result from an older preview must not overwrite the current one.
	m, _ = m.Update(filterCountMsg{seq: m.previewSeq - 1, count: 999, elapsed: 0})
	if m.matchCount == nil || *m.matchCount != 7 {
		t.Fatalf("stale count overwrote matchCount: %v", m.matchCount)
	}
}

func TestFilterModalFastCountKeepsAutomaticPreview(t *testing.T) {
	data := &stubFilterData{count: 5}
	m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

	m, tick := m.schedulePreview()
	m, countCmd := m.Update(tick())
	m, _ = m.Update(countCmd())
	if m.previewManual {
		t.Fatal("a fast count should not pause automatic preview")
	}
	if m.matchCount == nil || *m.matchCount != 5 {
		t.Fatalf("matchCount = %v, want 5", m.matchCount)
	}

	data.count = 8
	m, nextTick := m.schedulePreview()
	if nextTick == nil {
		t.Fatal("a fast count should keep scheduling previews")
	}
	m, nextCountCmd := m.Update(nextTick())
	if nextCountCmd == nil {
		t.Fatal("next preview tick produced no count command")
	}
	m, _ = m.Update(nextCountCmd())
	if data.countCalls != 2 {
		t.Errorf("Count called %d times, want 2", data.countCalls)
	}
	if m.matchCount == nil || *m.matchCount != 8 {
		t.Fatalf("matchCount = %v, want 8", m.matchCount)
	}
	if m.previewManual {
		t.Fatal("fast previews should stay automatic")
	}
}

func TestFilterModalSlowCountPausesAutomaticPreview(t *testing.T) {
	data := &stubFilterData{count: 12}
	m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

	m, tick := m.schedulePreview()
	if tick == nil {
		t.Fatal("initial preview should schedule a tick")
	}
	m, _ = m.Update(filterCountMsg{seq: m.previewSeq, count: 12, elapsed: filterPreviewSlow})
	if !m.previewManual {
		t.Fatal("a slow count should switch previews to manual mode")
	}
	if m.matchCount == nil || *m.matchCount != 12 {
		t.Fatalf("matchCount = %v, want 12", m.matchCount)
	}

	m, nextCmd := m.schedulePreview()
	if nextCmd != nil {
		t.Error("a paused preview should not schedule a tick")
	}
	if data.countCalls != 0 {
		t.Errorf("Count called %d times after pausing", data.countCalls)
	}
	if m.matchCount != nil {
		t.Errorf("matchCount = %v, want cleared after an edit", m.matchCount)
	}
	if got := m.statusText(); !strings.Contains(got, "count paused") || !strings.Contains(got, "ctrl+r") {
		t.Errorf("statusText = %q, want the paused ctrl+r hint", got)
	}

	// An edit in the dialog stays paused as well.
	m, _ = m.Update(enterMsg)
	m, _ = m.Update(tabMsg)
	m, _ = m.Update(tabMsg)
	m = internalType(m, "x")
	if data.countCalls != 0 {
		t.Errorf("editing the value called Count %d times while paused", data.countCalls)
	}
	if m.matchCount != nil {
		t.Errorf("matchCount = %v, want nil after editing", m.matchCount)
	}
	if got := m.statusText(); !strings.Contains(got, "count paused") || !strings.Contains(got, "ctrl+r") {
		t.Errorf("statusText = %q after editing, want the paused ctrl+r hint", got)
	}
}

func TestFilterModalSlowCountErrorOffersRetry(t *testing.T) {
	data := &stubFilterData{count: 3}
	m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

	m, _ = m.Update(filterCountMsg{seq: m.previewSeq, count: 3, elapsed: filterPreviewSlow})
	m, _ = m.Update(filterCountMsg{
		seq:     m.previewSeq,
		err:     errors.New("boom"),
		elapsed: filterPreviewSlow,
	})

	if m.previewManual != true {
		t.Fatal("a slow error should keep the dialog in manual mode")
	}
	if got := m.statusText(); !strings.Contains(got, "count unavailable") || !strings.Contains(got, "ctrl+r") {
		t.Errorf("statusText = %q, want the unavailable retry hint", got)
	}
}

func TestFilterModalCtrlRStartsCountWhenPaused(t *testing.T) {
	data := &stubFilterData{count: 3}
	m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

	m, _ = m.Update(filterCountMsg{seq: m.previewSeq, count: 3, elapsed: filterPreviewSlow})
	m, _ = m.schedulePreview()
	if got := m.statusText(); !strings.Contains(got, "count paused") {
		t.Fatalf("statusText = %q, want a paused count", got)
	}

	data.count = 9
	m, cmd := m.Update(ctrlRMsg)
	if cmd == nil {
		t.Fatal("ctrl+r should start a count while previews are paused")
	}
	m, _ = m.Update(cmd())
	if data.countCalls != 1 {
		t.Errorf("Count called %d times, want 1", data.countCalls)
	}
	if m.matchCount == nil || *m.matchCount != 9 {
		t.Fatalf("matchCount = %v, want 9", m.matchCount)
	}
	if got := m.statusText(); !strings.Contains(got, "9 rows match") {
		t.Errorf("statusText = %q, want the fresh match count", got)
	}
}

func TestFilterModalCtrlRCountsInEveryMode(t *testing.T) {
	cases := []struct {
		name  string
		open  func(FilterModalModel) FilterModalModel
		value any
	}{
		{
			name:  "row mode",
			open:  func(m FilterModalModel) FilterModalModel { return m },
			value: "active",
		},
		{
			name: "column segment",
			open: func(m FilterModalModel) FilterModalModel {
				m, _ = m.Update(enterMsg)
				return m
			},
			value: "active",
		},
		{
			name: "operator segment",
			open: func(m FilterModalModel) FilterModalModel {
				m, _ = m.Update(enterMsg)
				m, _ = m.Update(tabMsg)
				return m
			},
			value: "active",
		},
		{
			name: "value segment while typing",
			open: func(m FilterModalModel) FilterModalModel {
				m, _ = m.Update(enterMsg)
				m, _ = m.Update(tabMsg)
				m, _ = m.Update(tabMsg)
				return internalType(m, "x")
			},
			value: "activex",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := &stubFilterData{count: 21}
			m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})
			m = tc.open(m)

			m, cmd := m.Update(ctrlRMsg)
			if cmd == nil {
				t.Fatal("ctrl+r produced no count command")
			}
			m, _ = m.Update(cmd())
			if data.countCalls != 1 {
				t.Errorf("Count called %d times, want 1", data.countCalls)
			}
			if m.matchCount == nil || *m.matchCount != 21 {
				t.Fatalf("matchCount = %v, want 21", m.matchCount)
			}
			if got := m.Filters()[0].Value; got != tc.value {
				t.Errorf("filter value = %v, want %v", got, tc.value)
			}
		})
	}
}

func TestFilterModalNewPreviewCancelsInFlightCount(t *testing.T) {
	t.Run("automatic schedule", func(t *testing.T) {
		data := newBlockingFilterData()
		m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

		m, tick := m.schedulePreview()
		m, countCmd := m.Update(tick())
		if countCmd == nil {
			t.Fatal("preview tick produced no count command")
		}
		go func() { _ = countCmd() }()
		firstCtx := waitForCountStart(t, data.started)

		m, nextTick := m.schedulePreview()
		waitForCountCancel(t, firstCtx)
		if nextTick == nil {
			t.Fatal("a new preview should still schedule a tick")
		}
		m.cancelPreview()
	})

	t.Run("manual count", func(t *testing.T) {
		data := newBlockingFilterData()
		m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

		m, tick := m.schedulePreview()
		m, countCmd := m.Update(tick())
		if countCmd == nil {
			t.Fatal("preview tick produced no count command")
		}
		go func() { _ = countCmd() }()
		firstCtx := waitForCountStart(t, data.started)

		m, manualCmd := m.Update(ctrlRMsg)
		if manualCmd == nil {
			t.Fatal("ctrl+r produced no count command")
		}
		waitForCountCancel(t, firstCtx)
		m.cancelPreview()
	})
}

func TestFilterModalClosingCancelsInFlightCount(t *testing.T) {
	t.Run("escape", func(t *testing.T) {
		data := newBlockingFilterData()
		m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

		m, tick := m.schedulePreview()
		m, countCmd := m.Update(tick())
		if countCmd == nil {
			t.Fatal("preview tick produced no count command")
		}
		go func() { _ = countCmd() }()
		firstCtx := waitForCountStart(t, data.started)

		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if !m.IsCancelled() {
			t.Fatal("escape did not cancel the dialog")
		}
		waitForCountCancel(t, firstCtx)
	})

	t.Run("apply", func(t *testing.T) {
		data := newBlockingFilterData()
		m := internalModal(data, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})

		m, tick := m.schedulePreview()
		m, countCmd := m.Update(tick())
		if countCmd == nil {
			t.Fatal("preview tick produced no count command")
		}
		go func() { _ = countCmd() }()
		firstCtx := waitForCountStart(t, data.started)

		m, _ = m.Update(ctrlSMsg)
		if !m.IsApplied() {
			t.Fatal("ctrl+s did not apply the dialog")
		}
		waitForCountCancel(t, firstCtx)
	})
}

func TestFilterModalCountFailureShowsUnavailable(t *testing.T) {
	data := &stubFilterData{countErr: errors.New("boom")}
	m := internalModal(data, nil)

	m, tick := m.schedulePreview()
	m, countCmd := m.Update(tick())
	m, _ = m.Update(countCmd())

	if m.matchCount != nil {
		t.Errorf("matchCount = %v, want nil after a count error", m.matchCount)
	}
	if got := m.statusText(); got != "count unavailable" {
		t.Errorf("statusText = %q, want %q", got, "count unavailable")
	}
}

// TestFilterModalValueSuggestions drives a stub that returns distinct values,
// then filters them by the typed text and accepts one with Enter.
func TestFilterModalSkipsPreviewForPartialColumn(t *testing.T) {
	data := &stubFilterData{count: 1}
	m := internalModal(data, nil)

	m, _ = m.Update(teaKey('a'))
	m = internalType(m, "sta")
	m, cmd := m.schedulePreview()

	if cmd != nil {
		t.Error("a partial column name should not schedule a count")
	}
	if got := m.statusText(); got != "" {
		t.Errorf("statusText = %q, want quiet while the column is incomplete", got)
	}
	if data.countCalls != 0 {
		t.Errorf("Count called %d times for a partial column", data.countCalls)
	}
}

func TestFilterModalValueSuggestions(t *testing.T) {
	data := &stubFilterData{values: []string{"active", "archived", "deleted"}}
	m := internalModal(data, nil)

	m, _ = m.Update(teaKey('a'))
	m = internalType(m, "status")
	m, _ = m.Update(enterMsg)
	m, cmd := m.Update(enterMsg) // operator → value fetches values
	if cmd == nil {
		t.Fatal("entering the value segment produced no value command")
	}
	m, _ = m.Update(cmd())

	if len(data.requested) != 1 || data.requested[0] != "status" {
		t.Fatalf("requested columns = %v, want [status]", data.requested)
	}
	if got := m.valueSuggestions(); len(got) != 3 {
		t.Fatalf("value suggestions = %v, want three", got)
	}

	// Typing narrows the list and Down highlights the first match.
	m = internalType(m, "ar")
	m, _ = m.Update(downMsg)
	if got := m.valueSuggestions(); len(got) != 1 {
		t.Fatalf("filtered suggestions = %v, want one", got)
	}
	if m.valueIdx != 0 {
		t.Fatalf("valueIdx = %d, want 0 after Down", m.valueIdx)
	}

	m, _ = m.Update(enterMsg)
	if got := m.Filters(); len(got) != 1 || got[0].Value != "archived" {
		t.Fatalf("accepted value = %+v, want archived", got)
	}
}

func TestFilterModalValuesIgnoreStaleColumn(t *testing.T) {
	data := &stubFilterData{values: []string{"active"}}
	m := internalModal(data, nil)

	m, _ = m.Update(teaKey('a'))
	m = internalType(m, "status")
	m, _ = m.Update(enterMsg)
	m, cmd := m.Update(enterMsg)
	_ = cmd

	m, _ = m.Update(filterValuesMsg{seq: m.valuesSeq - 1, column: "status", values: []string{"stale"}})
	if len(m.values) != 0 {
		t.Fatalf("stale value result was applied: %v", m.values)
	}
}

func TestFilterModalSkipValuesForJSON(t *testing.T) {
	data := &stubFilterData{values: []string{"{}"}}
	m := internalModal(data, nil)

	m, _ = m.Update(teaKey('a'))
	m = internalType(m, "payload")
	m, _ = m.Update(enterMsg)
	_, cmd := m.Update(enterMsg)

	if cmd != nil {
		t.Error("JSON column should not fetch distinct values")
	}
	if len(data.requested) != 0 {
		t.Errorf("DistinctValues called for a JSON column: %v", data.requested)
	}
}

func TestFilterModalColumnChangeDoesNotKeepStaleOperator(t *testing.T) {
	cols := []db.Column{
		{Name: "id", Type: "integer"},
		{Name: "id_label", Type: "text"},
	}
	m := NewFilterModal(style.New(true), dataset.Dataset{Name: "orders", Table: "orders"}, cols,
		[]dataset.Filter{{Column: "id", Operator: ">", Value: "5"}}, nil).SetSize(100, 30)

	m, _ = m.Update(enterMsg) // edit row: integer column, current op ">"
	m, _ = m.Update(downMsg)  // highlight "id"
	m, _ = m.Update(downMsg)  // highlight "id_label"
	m, _ = m.Update(enterMsg) // accept the text column

	if got := m.currentOpName(); got != "=" {
		t.Fatalf("operator after switching from integer > to text = %q, want '='", got)
	}
}

func TestFilterModalNoDataDoesNotPanic(t *testing.T) {
	m := internalModal(nil, []dataset.Filter{{Column: "status", Operator: "=", Value: "active"}})
	m, _ = m.Update(enterMsg)
	m, cmd := m.Update(enterMsg)
	if cmd != nil {
		t.Error("nil FilterData should not produce commands")
	}
	if got := m.statusText(); got != "" {
		t.Errorf("statusText = %q, want empty without data", got)
	}
	_ = m.View()
}

func TestFilterModalBoxGeometry(t *testing.T) {
	for _, size := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			m := internalModal(nil, []dataset.Filter{{Column: "status", Operator: "=", Value: "表表表"}}).
				SetSize(size.w, size.h)
			box := style.Plain(m.View())
			lines := strings.Split(box, "\n")

			innerW := filterModalInnerWidth(size.w)
			wantW := innerW + 2
			for i, line := range lines {
				if got := lipgloss.Width(line); got != wantW {
					t.Fatalf("line %d has width %d, want %d. Line: %q", i, got, wantW, line)
				}
			}
			if !strings.HasPrefix(lines[0], "╭") || !strings.HasSuffix(lines[0], "╮") {
				t.Fatalf("top border = %q, want rounded corners", lines[0])
			}
			if !strings.HasPrefix(lines[len(lines)-1], "╰") || !strings.HasSuffix(lines[len(lines)-1], "╯") {
				t.Fatalf("bottom border = %q, want rounded corners", lines[len(lines)-1])
			}
		})
	}
}

func TestOverlayFrameKeepsBackgroundSides(t *testing.T) {
	bg := "left--------right\nsecond-line-here"
	got := overlayFrame(bg, "BOX", 4, 0)
	first := strings.Split(got, "\n")[0]
	if !strings.HasPrefix(first, "left") || !strings.HasSuffix(first, "right") {
		t.Fatalf("overlay lost the background sides: %q", first)
	}
	if !strings.Contains(first, "BOX") {
		t.Fatalf("overlay did not place the box: %q", first)
	}
}
