package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func postgresClient(t *testing.T) db.Client {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	client, err := db.Connect(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := client.Ping(context.Background()); err != nil {
		_ = client.Close()
		t.Fatalf("postgres not reachable: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestPostgres_Ping(t *testing.T) {
	client := postgresClient(t)
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestPostgres_Conformance(t *testing.T) {
	runClientConformance(t, postgresConformanceFixture(t))
}

// postgresConformanceFixture seeds the schema the shared suite reads. The
// suite is read-only so the same one can run against a write-protected client.
func postgresConformanceFixture(t *testing.T) conformanceFixture {
	t.Helper()
	client := postgresClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP VIEW IF EXISTS dc_active_customers",
		"DROP TABLE IF EXISTS dc_orders",
		"DROP TABLE IF EXISTS dc_pair",
		"DROP TABLE IF EXISTS dc_customers",
		"DROP TABLE IF EXISTS dc_probe",
		`CREATE TABLE dc_customers (
			id    SERIAL PRIMARY KEY,
			name  TEXT NOT NULL,
			email TEXT
		)`,
		`CREATE TABLE dc_orders (
			id          SERIAL PRIMARY KEY,
			customer_id INT NOT NULL REFERENCES dc_customers(id),
			amount      NUMERIC NOT NULL
		)`,
		"CREATE UNIQUE INDEX dc_customers_email_idx ON dc_customers(email)",
		"CREATE VIEW dc_active_customers AS SELECT * FROM dc_customers",
		"CREATE TABLE dc_pair (a INT NOT NULL, b INT NOT NULL, PRIMARY KEY (a, b))",
		"CREATE TABLE dc_probe (i BIGINT, f DOUBLE PRECISION, s TEXT, b BYTEA, n TEXT, t TIMESTAMP)",
		"INSERT INTO dc_customers (name, email) VALUES ('Alice', NULL)",
		`INSERT INTO dc_probe (i, f, s, b, n, t)
		 VALUES (7, 1.5, 'hello', '\x6279746573', NULL, '2026-01-02 03:04:05')`,
	} {
		if _, err := queryExec(ctx, client, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}

	t.Cleanup(func() {
		for _, stmt := range []string{
			"DROP VIEW IF EXISTS dc_active_customers",
			"DROP TABLE IF EXISTS dc_orders",
			"DROP TABLE IF EXISTS dc_pair",
			"DROP TABLE IF EXISTS dc_customers",
			"DROP TABLE IF EXISTS dc_probe",
		} {
			queryExec(ctx, client, stmt) //nolint:errcheck
		}
	})

	return conformanceFixture{
		client:       client,
		dialect:      db.DialectPostgres,
		placeholders: [3]string{"$1", "$2", "$3"},
	}
}

func TestPostgres_TableStats(t *testing.T) {
	client := postgresClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_stats_test",
		`CREATE TABLE dc_stats_test (id SERIAL PRIMARY KEY, val TEXT)`,
		"INSERT INTO dc_stats_test (val) VALUES ('hello')",
		"ANALYZE dc_stats_test",
	} {
		if _, err := queryExec(ctx, client, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, client, "DROP TABLE IF EXISTS dc_stats_test") //nolint:errcheck
	})

	sp, ok := client.(db.StatsProvider)
	if !ok {
		t.Fatal("postgresClient does not implement StatsProvider")
	}

	stats, err := sp.TableStats(ctx, "dc_stats_test")
	if err != nil {
		t.Fatalf("TableStats: %v", err)
	}

	if stats.RowEstimate == nil || *stats.RowEstimate < 0 {
		t.Errorf("RowEstimate: got %v, want >= 0", stats.RowEstimate)
	}
	if stats.TotalBytes == nil || *stats.TotalBytes <= 0 {
		t.Errorf("TotalBytes: got %v, want > 0", stats.TotalBytes)
	}
	if stats.TableBytes == nil || *stats.TableBytes <= 0 {
		t.Errorf("TableBytes: got %v, want > 0", stats.TableBytes)
	}
	if stats.IndexBytes == nil || *stats.IndexBytes < 0 {
		t.Errorf("IndexBytes: got %v, want >= 0", stats.IndexBytes)
	}
	if stats.Description != "" {
		t.Errorf("Description: got %q, want empty", stats.Description)
	}
}
