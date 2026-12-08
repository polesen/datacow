package db

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const fileSinkBuffer = 256

type logRecord struct {
	Time       string     `json:"time"`
	Datasource string     `json:"datasource"`
	Kind       string     `json:"kind"`
	Label      string     `json:"label"`
	DurationMS float64    `json:"duration_ms"`
	Rows       int64      `json:"rows"`
	Error      string     `json:"error"`
	Queries    []logQuery `json:"queries"`
}

type logQuery struct {
	SQL        string  `json:"sql"`
	Args       []any   `json:"args"`
	DurationMS float64 `json:"duration_ms"`
}

var _ QuerySink = (*FileSink)(nil)

// FileSink appends completed QueryEntry values to a JSONL file. A single
// writer goroutine owns the file; Record never blocks a query goroutine.
type FileSink struct {
	file *os.File
	enc  *json.Encoder
	ch   chan QueryEntry
	wg   sync.WaitGroup

	mu        sync.Mutex
	closed    bool
	writeErr  error
	closeErr  error
	closeOnce sync.Once
}

// NewFileSink opens path for append, creating its parent directories.
func NewFileSink(path string) (*FileSink, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	// OpenFile only applies the mode when it creates the file. Tighten a file
	// that already existed with broader permissions.
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, err
	}

	s := &FileSink{
		file: f,
		enc:  json.NewEncoder(f),
		ch:   make(chan QueryEntry, fileSinkBuffer),
	}
	s.enc.SetEscapeHTML(false)
	s.wg.Add(1)
	go s.run()
	return s, nil
}

// Record enqueues an entry. It drops the entry when the buffer is full or the
// sink is closed.
func (s *FileSink) Record(e QueryEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- e:
	default:
	}
}

// Close drains queued entries and closes the file. It is idempotent and
// returns the first write error.
func (s *FileSink) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		close(s.ch)
		s.mu.Unlock()

		s.wg.Wait()
		if s.writeErr != nil {
			s.closeErr = s.writeErr
			_ = s.file.Close()
			return
		}
		s.closeErr = s.file.Close()
	})
	return s.closeErr
}

func (s *FileSink) run() {
	defer s.wg.Done()
	for e := range s.ch {
		if s.writeErr != nil {
			continue
		}
		if err := s.enc.Encode(toLogRecord(e)); err != nil {
			s.writeErr = err
		}
	}
}

func toLogRecord(e QueryEntry) logRecord {
	queries := make([]logQuery, 0, len(e.Statements))
	for _, st := range e.Statements {
		args := st.Args
		if args == nil {
			args = []any{}
		}
		queries = append(queries, logQuery{
			SQL:        st.SQL,
			Args:       args,
			DurationMS: float64(st.Duration) / float64(time.Millisecond),
		})
	}
	errStr := ""
	if e.Error != nil {
		errStr = e.Error.Error()
	}

	return logRecord{
		Time:       e.StartedAt.UTC().Format(time.RFC3339Nano),
		Datasource: e.Datasource,
		Kind:       kindName(e.Kind),
		Label:      e.Label,
		DurationMS: float64(e.Duration) / float64(time.Millisecond),
		Rows:       e.RowCount,
		Error:      errStr,
		Queries:    queries,
	}
}

func kindName(k QueryKind) string {
	if k == QueryKindSystem {
		return "system"
	}
	return "user"
}
