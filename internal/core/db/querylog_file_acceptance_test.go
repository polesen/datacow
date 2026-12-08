package db_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestAC_QL01_QueryLogFileCapturesIntrospectionSQL(t *testing.T) {
	path := writableSQLite(t,
		"CREATE TABLE dc_customers (id INTEGER PRIMARY KEY, email TEXT)",
		`CREATE TABLE dc_orders (
			id          INTEGER PRIMARY KEY,
			customer_id INTEGER NOT NULL REFERENCES dc_customers(id)
		)`,
		"CREATE UNIQUE INDEX dc_customers_email_idx ON dc_customers(email)",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	logPath := filepath.Join(t.TempDir(), "query.jsonl")
	sink, err := db.NewFileSink(logPath)
	if err != nil {
		t.Fatalf("NewFileSink: %v", err)
	}
	ql := db.NewQueryLog()
	ql.Configure("test-sqlite", sink)
	lc := db.NewLoggingClient(client, ql)
	ctx := context.Background()

	if _, err := lc.ListTables(ctx); err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	if _, err := lc.Describe(ctx, "dc_customers"); err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if _, err := lc.ForeignKeys(ctx, "dc_orders"); err != nil {
		t.Fatalf("ForeignKeys: %v", err)
	}
	if _, err := lc.Indexes(ctx, "dc_customers"); err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	f, err := os.Open(logPath)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer func() { _ = f.Close() }()

	var allSQL []string
	lines := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines++
		var rec struct {
			Datasource string `json:"datasource"`
			Queries    []struct {
				SQL string `json:"sql"`
			} `json:"queries"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			t.Fatalf("line %d is not valid JSON: %v", lines, err)
		}
		if rec.Datasource != "test-sqlite" {
			t.Errorf("line %d: datasource = %q, want test-sqlite", lines, rec.Datasource)
		}
		if len(rec.Queries) == 0 {
			t.Errorf("line %d: no queries recorded", lines)
		}
		for _, q := range rec.Queries {
			allSQL = append(allSQL, q.SQL)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan log: %v", err)
	}
	if lines == 0 {
		t.Fatal("query log file is empty")
	}

	joined := strings.Join(allSQL, "\n")
	for _, want := range []string{
		"pragma_table_list",
		"pragma_table_info",
		"pragma_foreign_key_list",
		"pragma_index_list",
		"pragma_index_info",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("query log is missing introspection SQL for %q", want)
		}
	}
}
