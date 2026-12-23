package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/polesen/datacow/internal/core/dataset"
)

// progressMode controls --progress reporting on stderr. Auto follows
// whether stderr is a terminal, so piped output stays clean.
type progressMode int

const (
	progressAuto progressMode = iota
	progressOn
	progressOff
)

func parseProgressMode(value string) (progressMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "auto":
		return progressAuto, nil
	case "on", "true":
		return progressOn, nil
	case "off", "false":
		return progressOff, nil
	default:
		return progressAuto, usageErrorf("--progress: unknown value %q (use auto, on, or off)", value)
	}
}

func progressEnabled(mode progressMode, stderrIsTTY bool) bool {
	switch mode {
	case progressOn:
		return true
	case progressOff:
		return false
	default:
		return stderrIsTTY
	}
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// progressReporter renders export progress on stderr. On a terminal a ticker
// redraws one line; otherwise whole lines are written sparingly. A disabled
// reporter ignores every call, so callers can pass Update unconditionally.
type progressReporter struct {
	w       io.Writer
	enabled bool
	tty     bool

	mu       sync.Mutex
	start    time.Time
	started  bool
	stopped  bool
	current  dataset.Progress
	frame    int
	lastLine dataset.Progress
	hasLine  bool
	stopCh   chan struct{}
	doneCh   chan struct{}
}

func newProgressReporter(w io.Writer, enabled, tty bool) *progressReporter {
	return &progressReporter{w: w, enabled: enabled, tty: tty}
}

func (r *progressReporter) Start() {
	if r == nil || !r.enabled {
		return
	}
	r.mu.Lock()
	if r.started || r.stopped {
		r.mu.Unlock()
		return
	}
	r.started = true
	r.start = time.Now()
	if r.tty {
		r.stopCh = make(chan struct{})
		r.doneCh = make(chan struct{})
		go r.runTicker(r.stopCh, r.doneCh)
	}
	r.mu.Unlock()
	if r.tty {
		r.tick()
	}
}

func (r *progressReporter) runTicker(stopCh, doneCh chan struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			r.tick()
		case <-stopCh:
			return
		}
	}
}

func (r *progressReporter) Update(p dataset.Progress) {
	if r == nil || !r.enabled {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return
	}
	r.current = p
	if r.tty {
		return
	}
	if r.shouldWriteLineLocked(p) {
		_, _ = fmt.Fprintf(r.w, "%s... %s rows written\n", p.Phase.String(), formatThousands(p.Rows)) // a failed progress line does not fail the query
		r.lastLine = p
		r.hasLine = true
	}
}

// shouldWriteLineLocked throttles piped progress. Stream alternates
// querying/writing per row, so a bare phase change would flood a pipe; a
// phase change only writes when the row count stands still, plus the
// finishing transition and every 500 rows.
func (r *progressReporter) shouldWriteLineLocked(p dataset.Progress) bool {
	if !r.hasLine {
		return true
	}
	if p.Rows-r.lastLine.Rows >= 500 {
		return true
	}
	if p.Phase == dataset.PhaseFinishing && r.lastLine.Phase != dataset.PhaseFinishing {
		return true
	}
	return p.Phase != r.lastLine.Phase && p.Rows == r.lastLine.Rows
}

func (r *progressReporter) tick() {
	if r == nil || !r.enabled || !r.tty {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped || !r.started {
		return
	}
	frame := spinnerFrames[r.frame%len(spinnerFrames)]
	r.frame++
	elapsed := time.Since(r.start).Truncate(time.Second)
	_, _ = fmt.Fprintf(r.w, "\r%s %s... %s rows written · %s", frame, r.current.Phase.String(), formatThousands(r.current.Rows), formatElapsed(elapsed)) // a failed progress line does not fail the query
}

func (r *progressReporter) Stop() {
	if r == nil || !r.enabled {
		return
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.stopped = true
	started := r.started
	stopCh, doneCh := r.stopCh, r.doneCh
	r.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
		<-doneCh
	}
	if started && r.tty {
		r.mu.Lock()
		_, _ = fmt.Fprint(r.w, "\r\x1b[K") // a failed progress line does not fail the query
		r.mu.Unlock()
	}
}

func formatThousands(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func formatElapsed(d time.Duration) string {
	total := int64(d / time.Second)
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}
