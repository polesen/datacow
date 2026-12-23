package db_test

import (
	"context"
	"slices"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestQueryStream_SQLite(t *testing.T) {
	path := writableSQLite(t,
		"CREATE TABLE dc_stream (id INTEGER PRIMARY KEY, name TEXT NOT NULL)",
		"INSERT INTO dc_stream (id, name) VALUES (1, 'a'), (2, 'b'), (3, 'c')",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	streamer, ok := client.(db.RowStreamer)
	if !ok {
		t.Fatal("sqlite client does not implement RowStreamer")
	}
	stream, err := streamer.QueryStream(context.Background(), "SELECT id, name FROM dc_stream ORDER BY id")
	if err != nil {
		t.Fatalf("QueryStream: %v", err)
	}
	if got, want := stream.Columns(), []string{"id", "name"}; !slices.Equal(got, want) {
		t.Errorf("Columns() = %v, want %v", got, want)
	}

	var rows []map[string]any
	for stream.Next() {
		rows = append(rows, stream.Row())
	}
	if err := stream.Err(); err != nil {
		t.Errorf("Err() after exhaustion = %v, want nil", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	for i, row := range rows {
		if got, want := row["id"], int64(i+1); got != want {
			t.Errorf("row %d id = %v, want %v", i, got, want)
		}
	}
	if err := stream.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Errorf("second Close = %v, want nil (idempotent)", err)
	}
}
