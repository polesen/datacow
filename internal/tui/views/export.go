package views

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/polesen/datacow/internal/tui/style"
)

// exportEvent is sent by the export goroutine to report progress and completion.
type exportEvent struct {
	progress dataset.Progress
	done     bool
	path     string
	err      error
}

type exportState int

const (
	exportIdle exportState = iota
	exportMenu
	exportExporting
)

// exportSession owns one export's lifecycle: the format menu, the running
// export, and its progress. The dataset and query options are captured when
// the menu opens, so a later change to the caller's view cannot change what
// gets exported. The caller keeps ownership of any status string: Start
// and HandleEvent return the text to show, and the caller assigns it.
type exportSession struct {
	exporter *export.Exporter
	state    exportState
	ds       dataset.Dataset
	opts     dataset.QueryOptions
	ch       chan exportEvent
	cancel   context.CancelFunc
	progress int64
	phase    dataset.Phase
	started  time.Time
}

func newExportSession(exporter *export.Exporter) exportSession {
	return exportSession{exporter: exporter}
}

// Open captures ds and opts and moves to the format menu.
func (s exportSession) Open(ds dataset.Dataset, opts dataset.QueryOptions) exportSession {
	s.state = exportMenu
	s.ds = ds
	s.opts = opts
	return s
}

func (s exportSession) MenuActive() bool { return s.state == exportMenu }
func (s exportSession) Exporting() bool  { return s.state == exportExporting }
func (s exportSession) Active() bool     { return s.state != exportIdle }

// HandleMenuKey handles c, x, and esc while the format menu is open. The
// returned status is non-empty only when an export cannot start; the caller
// assigns it to its own status field.
func (s exportSession) HandleMenuKey(msg tea.KeyPressMsg, tick tea.Cmd) (exportSession, tea.Cmd, string) {
	switch msg.String() {
	case "c":
		return s.Start(export.FormatCSV, tick)
	case "x":
		return s.Start(export.FormatExcel, tick)
	case "esc":
		s.state = exportIdle
	}
	return s, nil, ""
}

// Start begins exporting the captured dataset in format. tick, when non-nil,
// is batched with the channel read so the caller's spinner keeps advancing.
// A nil exporter returns to idle with a "No exporter available" status.
func (s exportSession) Start(format export.Format, tick tea.Cmd) (exportSession, tea.Cmd, string) {
	if s.exporter == nil {
		s.state = exportIdle
		return s, nil, "No exporter available"
	}

	ext := "csv"
	if format == export.FormatExcel {
		ext = "xlsx"
	}
	timestamp := time.Now().Format("20060102_150405")
	path := fmt.Sprintf("%s_%s.%s", s.ds.Name, timestamp, ext)

	ctx, cancel := context.WithCancel(context.Background())

	ch := make(chan exportEvent, 20)
	ds := s.ds
	opts := s.opts
	ex := s.exporter

	s.ch = ch
	s.cancel = cancel
	s.progress = 0
	s.phase = dataset.PhaseQuerying
	s.started = time.Now()
	s.state = exportExporting

	go func() {
		defer cancel()
		var total int64
		err := ex.Export(ctx, ds, opts, format, path, func(p dataset.Progress) {
			total = p.Rows
			select {
			case ch <- exportEvent{progress: p}:
			default:
			}
		})
		if err != nil {
			ch <- exportEvent{done: true, err: err, progress: dataset.Progress{Rows: total}}
		} else {
			ch <- exportEvent{done: true, path: path, progress: dataset.Progress{Phase: dataset.PhaseFinishing, Rows: total}}
		}
	}()

	cmds := []tea.Cmd{tick, func() tea.Msg { return <-ch }}
	return s, tea.Batch(cmds...), ""
}

// HandleEvent folds one export goroutine message into the session. On a
// done event it returns to idle and the terminal status text for the
// caller to show; on a progress event it returns the next channel read.
func (s exportSession) HandleEvent(ev exportEvent) (exportSession, string, tea.Cmd) {
	s.progress = ev.progress.Rows
	s.phase = ev.progress.Phase
	if !ev.done {
		if s.ch == nil {
			return s, "", nil
		}
		ch := s.ch
		return s, "", func() tea.Msg { return <-ch }
	}
	s.state = exportIdle
	s.ch = nil
	s.cancel = nil

	var status string
	switch {
	case errors.Is(ev.err, context.Canceled):
		status = "Export cancelled"
	case ev.err != nil:
		status = "Export failed: " + ev.err.Error()
	default:
		status = fmt.Sprintf("Exported %s rows → %s", formatCount(ev.progress.Rows), ev.path)
	}
	return s, status, nil
}

// Cancel stops the running export, if any, and returns to idle. The export
// channel is kept so the done event that follows is still consumed and the
// caller can show the cancelled status from it as well.
func (s exportSession) Cancel() exportSession {
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = nil
	s.state = exportIdle
	return s
}

// ProgressText renders the running export's progress line, given the
// caller's current spinner frame.
func (s exportSession) ProgressText(spinnerView string) string {
	elapsed := int64(0)
	if !s.started.IsZero() {
		elapsed = int64(time.Since(s.started).Seconds())
	}
	return fmt.Sprintf("%s %s... %s rows written · %ds", spinnerView, exportPhaseLabel(s.phase), formatCount(s.progress), elapsed)
}

func exportPhaseLabel(p dataset.Phase) string {
	switch p {
	case dataset.PhaseQuerying:
		return "Querying"
	case dataset.PhaseWriting:
		return "Writing"
	case dataset.PhaseFinishing:
		return "Finishing"
	default:
		return "Unknown"
	}
}

// BottomBar renders the one-line bar shown under the content while the
// menu is open (choose a format) or an export is running (progress).
func (s exportSession) BottomBar(theme *style.Theme, width int, spinnerView string) string {
	switch s.state {
	case exportMenu:
		return theme.ExportBar.Width(width).Render(
			theme.StatusKey.Render("c") + theme.StatusDesc.Render(" CSV") +
				"  " +
				theme.StatusKey.Render("x") + theme.StatusDesc.Render(" Excel") +
				"  " +
				theme.StatusKey.Render("esc") + theme.StatusDesc.Render(" cancel"),
		)
	case exportExporting:
		return theme.ExportBar.Width(width).Render(
			theme.Progress.Render(s.ProgressText(spinnerView)),
		)
	}
	return ""
}
