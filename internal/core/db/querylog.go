package db

import (
	"context"
	"strings"
	"sync"
	"time"
)

// QueryKind distinguishes user-initiated queries from system/introspection ones.
type QueryKind int

const (
	QueryKindUser   QueryKind = iota // triggered by user navigation
	QueryKindSystem                  // schema introspection / datacow-internal
)

// QueryStatement is one SQL statement the driver sent for a QueryLog entry.
type QueryStatement struct {
	SQL      string
	Args     []any
	Duration time.Duration
}

// QueryEntry records one logged client call, which may run several SQL
// statements (for example index discovery).
type QueryEntry struct {
	ID         int
	Label      string
	SQL        string // statements joined for display, e.g. the TUI preview
	Datasource string
	Statements []QueryStatement
	Kind       QueryKind
	StartedAt  time.Time
	Duration   time.Duration // 0 = still running
	RowCount   int64
	Error      error

	recorder *sqlRecorder // per-call SQL collector, nil once the entry ends
}

// QuerySink receives every completed QueryEntry. Record must not block the
// query goroutine.
type QuerySink interface {
	Record(QueryEntry)
}

// QueryLog is a thread-safe ring buffer tracking in-flight and completed queries.
type QueryLog struct {
	mu         sync.RWMutex
	nextID     int
	running    map[int]*QueryEntry // in-flight; Duration==0
	history    []QueryEntry        // completed, newest-first, cap 200
	datasource string
	sink       QuerySink
}

// NewQueryLog returns an empty QueryLog.
func NewQueryLog() *QueryLog {
	return &QueryLog{
		running: make(map[int]*QueryEntry),
	}
}

// Configure tags subsequent entries with datasource and sends completed entries
// to sink. A nil sink disables file logging.
func (l *QueryLog) Configure(datasource string, sink QuerySink) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.datasource = datasource
	l.sink = sink
}

// begin starts an entry and returns a context carrying the recorder the driver
// helpers write per-statement SQL into.
func (l *QueryLog) begin(ctx context.Context, label, sql string, kind QueryKind) (context.Context, int) {
	rec := &sqlRecorder{}

	l.mu.Lock()
	id := l.nextID
	l.nextID++
	l.running[id] = &QueryEntry{
		ID:         id,
		Label:      label,
		SQL:        sql,
		Datasource: l.datasource,
		Kind:       kind,
		StartedAt:  time.Now(),
		recorder:   rec,
	}
	l.mu.Unlock()

	return context.WithValue(ctx, sqlRecorderKey{}, rec), id
}

func (l *QueryLog) end(id int, rowCount int64, err error) {
	l.mu.Lock()
	e, ok := l.running[id]
	if !ok {
		l.mu.Unlock()
		return
	}
	delete(l.running, id)
	e.Duration = time.Since(e.StartedAt)
	e.RowCount = rowCount
	e.Error = err
	e.Statements = e.recorder.snapshot()
	e.recorder = nil
	if len(e.Statements) > 0 {
		parts := make([]string, len(e.Statements))
		for i, s := range e.Statements {
			parts[i] = s.SQL
		}
		e.SQL = strings.Join(parts, "\n\n")
	}
	entry := *e
	l.history = append([]QueryEntry{entry}, l.history...)
	if len(l.history) > 200 {
		l.history = l.history[:200]
	}
	sink := l.sink
	l.mu.Unlock()

	if sink != nil {
		sink.Record(entry)
	}
}

// RunningCount returns the number of in-flight queries.
func (l *QueryLog) RunningCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.running)
}

// CurrentLabel returns the label of an arbitrary in-flight query (empty if none).
func (l *QueryLog) CurrentLabel() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, e := range l.running {
		return e.Label
	}
	return ""
}

// Snapshot returns copies of all running and history entries.
// Running entries have Duration set to current elapsed time.
func (l *QueryLog) Snapshot() (running []QueryEntry, history []QueryEntry) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	now := time.Now()
	for _, e := range l.running {
		entry := *e
		entry.Duration = now.Sub(e.StartedAt)
		running = append(running, entry)
	}
	history = make([]QueryEntry, len(l.history))
	copy(history, l.history)
	return running, history
}
