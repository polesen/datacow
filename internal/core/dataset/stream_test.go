package dataset_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

// collectSink records a stream for assertions.
type collectSink struct {
	columns     []db.Column
	rows        []map[string]any
	columnCalls int
	failAt      int // when > 0, Row fails once this many rows have been received
}

func (s *collectSink) Columns(cols []db.Column) error {
	s.columnCalls++
	s.columns = cols
	return nil
}

func (s *collectSink) Row(row map[string]any) error {
	if s.failAt > 0 && len(s.rows) == s.failAt {
		return errors.New("sink stopped")
	}
	s.rows = append(s.rows, row)
	return nil
}

// countGuard counts COUNT queries and stream opens and closes so a test can
// prove Stream runs one streaming query and releases it.
type countGuard struct {
	db.Client
	counts int
	opens  int
	closes int
}

func (c *countGuard) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	if strings.Contains(strings.ToUpper(query), "COUNT(") {
		c.counts++
	}
	return c.Client.Query(ctx, query, args...)
}

func (c *countGuard) QueryStream(ctx context.Context, query string, args ...any) (db.RowStream, error) {
	streamer, ok := c.Client.(db.RowStreamer)
	if !ok {
		return nil, db.ErrStreamUnsupported
	}
	stream, err := streamer.QueryStream(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	c.opens++
	return &countingStream{RowStream: stream, closes: &c.closes}, nil
}

type countingStream struct {
	db.RowStream
	closes *int
}

func (s *countingStream) Close() error {
	*s.closes++
	return s.RowStream.Close()
}

// streamClient seeds a table with total rows and returns a read-only client.
func streamClient(t *testing.T, total int) db.Client {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stream.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	if _, err := raw.Exec(`CREATE TABLE stream_rows (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		_ = raw.Close()
		t.Fatalf("create: %v", err)
	}
	tx, err := raw.Begin()
	if err != nil {
		_ = raw.Close()
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < total; i++ {
		if _, err := tx.Exec("INSERT INTO stream_rows (id, name) VALUES (?, ?)", i, fmt.Sprintf("row-%d", i)); err != nil {
			_ = tx.Rollback()
			_ = raw.Close()
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		_ = raw.Close()
		t.Fatalf("commit: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close writable: %v", err)
	}

	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestStream_DeliversEveryRow(t *testing.T) {
	guard := &countGuard{Client: streamClient(t, 1203)}
	ex := dataset.NewExecutor(guard)
	ds := dataset.Dataset{Name: "stream_rows", Table: "stream_rows"}

	sink := &collectSink{}
	if err := ex.Stream(context.Background(), ds, dataset.QueryOptions{}, nil, sink, nil); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if sink.columnCalls != 1 {
		t.Errorf("Columns called %d times, want 1", sink.columnCalls)
	}
	if len(sink.columns) != 2 || sink.columns[0].Name != "id" {
		t.Errorf("columns = %+v", sink.columns)
	}
	if len(sink.rows) != 1203 {
		t.Fatalf("rows = %d, want 1203", len(sink.rows))
	}
	for i, row := range sink.rows {
		if got, ok := row["id"].(int64); !ok || got != int64(i) {
			t.Fatalf("row %d id = %v (%T), want %d", i, row["id"], row["id"], i)
		}
	}
	if guard.counts != 0 {
		t.Errorf("Stream ran %d COUNT queries, want 0", guard.counts)
	}
	if guard.opens != 1 {
		t.Errorf("Stream opened %d streams, want 1", guard.opens)
	}
	if guard.closes != 1 {
		t.Errorf("Stream closed %d streams, want 1", guard.closes)
	}
}

func TestStream_Limit(t *testing.T) {
	ex := dataset.NewExecutor(streamClient(t, 1203))
	ds := dataset.Dataset{Name: "stream_rows", Table: "stream_rows"}

	for _, limit := range []int{1, 3, 500, 1203} {
		sink := &collectSink{}
		if err := ex.Stream(context.Background(), ds, dataset.QueryOptions{}, &limit, sink, nil); err != nil {
			t.Fatalf("Stream(limit=%d): %v", limit, err)
		}
		if len(sink.rows) != limit {
			t.Errorf("limit %d: delivered %d rows", limit, len(sink.rows))
		}
		if sink.columnCalls != 1 {
			t.Errorf("limit %d: Columns called %d times, want 1", limit, sink.columnCalls)
		}
	}
}

func TestStream_SinkErrorStops(t *testing.T) {
	guard := &countGuard{Client: streamClient(t, 10)}
	ex := dataset.NewExecutor(guard)
	ds := dataset.Dataset{Name: "stream_rows", Table: "stream_rows"}

	sink := &collectSink{failAt: 3}
	err := ex.Stream(context.Background(), ds, dataset.QueryOptions{}, nil, sink, nil)
	if err == nil || err.Error() != "sink stopped" {
		t.Fatalf("got %v, want the sink error", err)
	}
	if len(sink.rows) != 3 {
		t.Errorf("rows = %d, want 3 before the failure", len(sink.rows))
	}
	if guard.closes != 1 {
		t.Errorf("stream closed %d times after sink error, want 1", guard.closes)
	}
}

func TestStream_Progress(t *testing.T) {
	ex := dataset.NewExecutor(streamClient(t, 1203))
	ds := dataset.Dataset{Name: "stream_rows", Table: "stream_rows"}

	var events []dataset.Progress
	sink := &collectSink{}
	err := ex.Stream(context.Background(), ds, dataset.QueryOptions{}, nil, sink, func(p dataset.Progress) {
		events = append(events, p)
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("no progress events")
	}
	if first := events[0]; first.Phase != dataset.PhaseQuerying || first.Rows != 0 {
		t.Errorf("first event = %+v, want {querying 0}", first)
	}
	foundWriting := false
	for i, e := range events {
		if e.Phase == dataset.PhaseWriting && e.Rows == 1203 {
			foundWriting = true
		}
		if i > 0 && e.Rows < events[i-1].Rows {
			t.Errorf("rows decreased at event %d: %+v after %+v", i, e, events[i-1])
		}
	}
	if !foundWriting {
		t.Errorf("no writing event with 1203 rows in %d events", len(events))
	}
}
