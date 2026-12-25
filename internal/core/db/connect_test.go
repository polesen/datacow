package db_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
	_ "modernc.org/sqlite"
)

// The client under test is query_only, so fixtures cannot write through it.
func writableSQLite(t *testing.T, ddl ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	if _, err := raw.Exec("CREATE TABLE IF NOT EXISTS dc_seed (x INTEGER)"); err != nil {
		_ = raw.Close()
		t.Fatalf("create seed table: %v", err)
	}
	for _, stmt := range ddl {
		if _, err := raw.Exec(stmt); err != nil {
			_ = raw.Close()
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close writable: %v", err)
	}
	return path
}

func TestConnect_SQLiteForms(t *testing.T) {
	path := writableSQLite(t)
	cases := map[string]string{
		"sqlite scheme":   "sqlite:" + path,
		"sqlite slashes":  "sqlite://" + path,
		"native file URI": "file:" + path,
		"sqlite file URI": "sqlite:file:" + path,
		"bare path":       path,
	}
	for name, dsn := range cases {
		t.Run(name, func(t *testing.T) {
			client, err := db.Connect(dsn)
			if err != nil {
				t.Fatalf("Connect(%q): %v", dsn, err)
			}
			defer func() { _ = client.Close() }()
			if err := client.Ping(context.Background()); err != nil {
				t.Fatalf("Ping: %v", err)
			}
			if got := client.Dialect(); got != db.DialectSQLite {
				t.Errorf("Dialect() = %q, want %q", got, db.DialectSQLite)
			}
		})
	}
}

func TestConnect_SQLiteReadOnly(t *testing.T) {
	path := writableSQLite(t,
		"CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)",
		"INSERT INTO t (v) VALUES ('x')",
	)
	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	ctx := context.Background()

	rows, err := client.Query(ctx, "SELECT v FROM t")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(rows) != 1 || valueString(rows[0]["v"]) != "x" {
		t.Fatalf("read: got %v, want one x", rows)
	}

	if _, err := client.Query(ctx, "INSERT INTO t (v) VALUES ('y')"); err == nil {
		t.Error("INSERT succeeded on a query_only connection")
	}

	rows, err = client.Query(ctx, "PRAGMA busy_timeout")
	if err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("busy_timeout: got %v, want one row", rows)
	}
	if got, ok := rows[0]["timeout"].(int64); !ok || got != 5000 {
		t.Errorf("busy_timeout = %v, want 5000", rows[0]["timeout"])
	}
}

func TestConnect_SQLiteMissingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	_, err := db.Connect("sqlite://" + path)
	if err == nil {
		t.Fatal("Connect succeeded for a missing file")
	}
	if !strings.Contains(err.Error(), "no such file") {
		t.Errorf("error = %q, want a no such file message", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Connect created %s; want no file", path)
	}
}

func TestConnect_SQLiteMemoryRejected(t *testing.T) {
	for _, dsn := range []string{
		"sqlite::memory:",
		":memory:",
		"file::memory:?cache=shared",
		"file:?mode=memory&cache=shared",
	} {
		t.Run(dsn, func(t *testing.T) {
			_, err := db.Connect(dsn)
			if !errors.Is(err, db.ErrSQLiteMemory) {
				t.Fatalf("Connect(%q) error = %v, want ErrSQLiteMemory", dsn, err)
			}
		})
	}
}

func TestConnect_SQLiteDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir.db")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_, err := db.Connect(dir)
	if err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("Connect(%q) error = %v, want a not a file message", dir, err)
	}
}

func TestConnect_UnsupportedDSN(t *testing.T) {
	_, err := db.Connect("bogus://host/db")
	if err == nil {
		t.Fatal("Connect accepted an unknown scheme")
	}
	for _, want := range []string{"postgres://", "mysql://", "sqlite://"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
}

func TestConnect_SQLiteFileURIWithParams(t *testing.T) {
	path := writableSQLite(t)
	client, err := db.Connect("file:" + path + "?mode=ro")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestConnect_MySQLDatabaseNameRejectsSmuggledParams(t *testing.T) {
	for _, dsn := range []string{
		"mysql://u@127.0.0.1/appdb%3Ftls=skip-verify",
		"mysql://u@127.0.0.1/appdb/extra",
	} {
		_, err := db.Connect(dsn)
		if err == nil || !strings.Contains(err.Error(), "must not contain") {
			t.Fatalf("Connect(%q) error = %v, want a database-name error", dsn, err)
		}
	}
}

func TestConnect_SQLitePathWithSpace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, "app.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	if _, err := raw.Exec("CREATE TABLE t (x INTEGER)"); err != nil {
		_ = raw.Close()
		t.Fatalf("create: %v", err)
	}
	_ = raw.Close()

	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close() }()
	entries, err := client.ListTables(context.Background())
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	assertContains(t, tableEntryNames(entries), "t")
}
