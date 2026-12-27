package views

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

func exportingModel() RowBrowserModel {
	m := NewRowBrowserModel(style.New(true), keys.Default(), nil, nil,
		dataset.Dataset{Name: "users", Table: "users"}, nil, nil)
	m.width = 80
	m.height = 24
	m.result = &dataset.QueryResult{
		Columns:  []db.Column{{Name: "id"}},
		Rows:     []map[string]any{{"id": int64(1)}},
		Page:     1,
		PageSize: 50,
	}
	m.colWidths = computeColWidths(m.result.Columns, m.result.Rows)
	m.export = m.export.Open(m.ds, dataset.QueryOptions{})
	m.export.state = exportExporting
	m.export.phase = dataset.PhaseWriting
	m.export.progress = 1203
	m.export.started = time.Now().Add(-3 * time.Second)
	return m
}

func TestExportingStatusLineShowsPhaseRowsAndElapsed(t *testing.T) {
	m := exportingModel()

	status := m.StatusLine()
	for _, want := range []string{"Writing... 1,203 rows written", "3s"} {
		if !strings.Contains(status, want) {
			t.Errorf("StatusLine %q missing %q", status, want)
		}
	}
	if frame := m.spinner.View(); frame != "" && !strings.Contains(status, frame) {
		t.Errorf("StatusLine %q missing spinner frame %q", status, frame)
	}
	if view := m.View(); !strings.Contains(view, "Writing... 1,203 rows written") {
		t.Errorf("View missing export progress:\n%s", view)
	}
}

func TestExportCancelledDoneEvent(t *testing.T) {
	m := exportingModel()
	updated, _ := m.Update(exportEvent{
		done:     true,
		err:      context.Canceled,
		progress: dataset.Progress{Phase: dataset.PhaseWriting, Rows: 42},
	})
	if got := updated.StatusLine(); got != "Export cancelled" {
		t.Errorf("StatusLine after cancel = %q, want %q", got, "Export cancelled")
	}
}
