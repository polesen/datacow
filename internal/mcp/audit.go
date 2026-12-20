package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const auditFileSinkBuffer = 256

// Event is one metadata-only MCP audit record. It carries names, counts,
// durations, and outcomes, never argument values or row data.
type Event struct {
	// Time is stamped by a sink at Record time when the caller leaves it
	// empty. FileSink stamps before enqueueing, so the timestamp is the
	// record time rather than the later write time.
	Time          string `json:"time"`
	Event         string `json:"event"`
	Client        string `json:"client,omitempty"`
	ClientVersion string `json:"client_version,omitempty"`
	Protocol      string `json:"protocol,omitempty"`
	Tool          string `json:"tool,omitempty"`
	Dataset       string `json:"dataset,omitempty"`
	Skill         string `json:"skill,omitempty"`
	Outcome       string `json:"outcome,omitempty"`
	DurationMS    int64  `json:"duration_ms,omitempty"`
	Rows          *int64 `json:"rows,omitempty"`
	Count         *int   `json:"count,omitempty"`
	Error         string `json:"error,omitempty"`
}

// AuditSink receives audit events on a best-effort basis. Record must never
// block or fail the caller, and implementations stamp Event.Time when it is
// empty.
type AuditSink interface {
	Record(Event)
}

var _ AuditSink = (*FileSink)(nil)

// FileSink appends Event values to a JSONL file. A single writer goroutine
// owns the file; Record never blocks a tool handler.
type FileSink struct {
	file *os.File
	enc  *json.Encoder
	ch   chan Event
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
		ch:   make(chan Event, auditFileSinkBuffer),
	}
	s.enc.SetEscapeHTML(false)
	s.wg.Add(1)
	go s.run()
	return s, nil
}

// Record enqueues an event. It drops the event when the buffer is full or
// the sink is closed.
func (s *FileSink) Record(e Event) {
	if e.Time == "" {
		e.Time = time.Now().UTC().Format(time.RFC3339Nano)
	}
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

// Close drains queued events and closes the file. It is idempotent and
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
		if err := s.enc.Encode(e); err != nil {
			s.writeErr = err
		}
	}
}
