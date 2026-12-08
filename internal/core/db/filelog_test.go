package db

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func readLogRecords(t *testing.T, path string) []logRecord {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer func() { _ = f.Close() }()

	var records []logRecord
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var rec logRecord
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			t.Fatalf("line %d is not valid JSON: %v\n%s", len(records)+1, err, scanner.Text())
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan log: %v", err)
	}
	return records
}

func splitLines(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func TestFileSink_MultilineSQLStaysOneLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}
	multiline := "SELECT name\n  FROM pragma_table_list\n WHERE schema = 'main'"
	sink.Record(QueryEntry{
		Label:     "list tables",
		Kind:      QueryKindSystem,
		StartedAt: time.Now(),
		Statements: []QueryStatement{
			{SQL: multiline, Duration: time.Millisecond},
		},
	})
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got := len(splitLines(string(data))); got != 1 {
		t.Fatalf("want 1 physical line, got %d", got)
	}
	records := readLogRecords(t, path)
	if len(records) != 1 {
		t.Fatalf("want 1 record, got %d", len(records))
	}
	if len(records[0].Queries) != 1 || records[0].Queries[0].SQL != multiline {
		t.Errorf("multiline SQL did not round-trip: %+v", records[0].Queries)
	}
}

func TestFileSink_AppendsAcrossSinks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")

	for i := range 2 {
		sink, err := NewFileSink(path)
		if err != nil {
			t.Fatalf("NewFileSink %d: %v", i, err)
		}
		sink.Record(QueryEntry{
			Label:      fmt.Sprintf("run %d", i),
			Kind:       QueryKindUser,
			StartedAt:  time.Now(),
			Statements: []QueryStatement{{SQL: fmt.Sprintf("SELECT %d", i)}},
		})
		if err := sink.Close(); err != nil {
			t.Fatalf("Close %d: %v", i, err)
		}
	}

	records := readLogRecords(t, path)
	if len(records) != 2 {
		t.Fatalf("want 2 appended records, got %d", len(records))
	}
	if records[0].Label != "run 0" || records[1].Label != "run 1" {
		t.Errorf("append order wrong: %q, %q", records[0].Label, records[1].Label)
	}
}

func TestFileSink_ConcurrentRecordsDoNotInterleave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}

	const n = 100
	var wg sync.WaitGroup
	wg.Add(n)
	for i := range n {
		go func(i int) {
			defer wg.Done()
			sink.Record(QueryEntry{
				Label:      fmt.Sprintf("q%d", i),
				Kind:       QueryKindUser,
				StartedAt:  time.Now(),
				Statements: []QueryStatement{{SQL: fmt.Sprintf("SELECT %d", i)}},
			})
		}(i)
	}
	wg.Wait()
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	records := readLogRecords(t, path)
	if len(records) != n {
		t.Fatalf("want %d records, got %d", n, len(records))
	}
	seen := make(map[string]bool, n)
	for _, rec := range records {
		seen[rec.Label] = true
	}
	for i := range n {
		if !seen[fmt.Sprintf("q%d", i)] {
			t.Errorf("missing record q%d", i)
		}
	}
}

func TestFileSink_CloseDrainsQueuedRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}

	const n = 10
	for i := range n {
		sink.Record(QueryEntry{
			Label:      fmt.Sprintf("q%d", i),
			Kind:       QueryKindUser,
			StartedAt:  time.Now(),
			Statements: []QueryStatement{{SQL: fmt.Sprintf("SELECT %d", i)}},
		})
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	records := readLogRecords(t, path)
	if len(records) != n {
		t.Fatalf("want %d drained records, got %d", n, len(records))
	}
}

func TestFileSink_ModeIs0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("want mode 0600, got %04o", perm)
	}
}

func TestFileSink_TightensExistingFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	if err := os.WriteFile(path, []byte("existing\n"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("want mode 0600 on existing file, got %04o", perm)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "existing\n" {
		t.Errorf("existing contents changed: %q", data)
	}
}

func TestFileSink_UnwritablePathErrors(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("setup: %v", err)
	}

	sink, err := NewFileSink(filepath.Join(blocker, "query.jsonl"))
	if err == nil {
		_ = sink.Close()
		t.Fatal("want error for path under a regular file, got nil")
	}
}

func TestFileSink_CloseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	sink.Record(QueryEntry{Label: "after close"})
}

func TestFileSink_SharedAcrossDatasources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}

	for _, ds := range []string{"prod", "staging"} {
		ql := NewQueryLog()
		ql.Configure(ds, sink)
		lc := NewLoggingClient(&stubClient{tables: []TableEntry{{Name: "orders"}}}, ql)
		if _, err := lc.ListTables(context.Background()); err != nil {
			t.Fatalf("ListTables %s: %v", ds, err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	records := readLogRecords(t, path)
	if len(records) != 2 {
		t.Fatalf("want 2 records across datasources, got %d", len(records))
	}
	if records[0].Datasource != "prod" || records[1].Datasource != "staging" {
		t.Errorf("datasource tags = %q, %q; want prod, staging", records[0].Datasource, records[1].Datasource)
	}
}

func BenchmarkFileSink_Record(b *testing.B) {
	path := filepath.Join(b.TempDir(), "bench.jsonl")
	sink, err := NewFileSink(path)
	if err != nil {
		b.Fatalf("NewFileSink: %v", err)
	}
	entry := QueryEntry{
		Label:      "query",
		Kind:       QueryKindUser,
		StartedAt:  time.Now(),
		Statements: []QueryStatement{{SQL: "SELECT 1", Duration: time.Millisecond}},
	}

	b.ResetTimer()
	for range b.N {
		sink.Record(entry)
	}
	b.StopTimer()
	if err := sink.Close(); err != nil {
		b.Fatalf("Close: %v", err)
	}
}
