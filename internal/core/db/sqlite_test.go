package db_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
	_ "modernc.org/sqlite"
)

func TestSQLite_Conformance(t *testing.T) {
	runClientConformance(t, sqliteConformanceFixture(t))
}

// sqliteConformanceFixture seeds through a writable handle because the client
// under test opens query_only. That also proves the seeded file stays browsable
// through the real connection path.
func sqliteConformanceFixture(t *testing.T) conformanceFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.db")

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open writable: %v", err)
	}
	for _, stmt := range []string{
		"CREATE TABLE dc_customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT)",
		`CREATE TABLE dc_orders (
			id          INTEGER PRIMARY KEY,
			customer_id INTEGER NOT NULL REFERENCES dc_customers(id),
			amount      NUMERIC NOT NULL
		)`,
		"CREATE UNIQUE INDEX dc_customers_email_idx ON dc_customers(email)",
		"CREATE VIEW dc_active_customers AS SELECT * FROM dc_customers",
		"CREATE TABLE dc_probe (i INTEGER, f REAL, s TEXT, b BLOB, n TEXT, t DATETIME)",
		"INSERT INTO dc_customers (name, email) VALUES ('Alice', NULL)",
		`INSERT INTO dc_probe (i, f, s, b, n, t)
		 VALUES (7, 1.5, 'hello', X'6279746573', NULL, '2026-01-02 03:04:05')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			_ = raw.Close()
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close writable: %v", err)
	}

	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	return conformanceFixture{
		client:       client,
		dialect:      db.DialectSQLite,
		placeholders: [3]string{"?", "?", "?"},
	}
}
