package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func mysqlClient(t *testing.T) db.Client {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	client, err := db.Connect(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := client.Ping(context.Background()); err != nil {
		_ = client.Close()
		t.Fatalf("mysql not reachable: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestMySQL_Ping(t *testing.T) {
	client := mysqlClient(t)
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestMySQL_Conformance(t *testing.T) {
	runClientConformance(t, mysqlConformanceFixture(t))
}

// mysqlConformanceFixture seeds the schema the shared suite reads. The suite is
// read-only so the same one can run against a write-protected client.
func mysqlConformanceFixture(t *testing.T) conformanceFixture {
	t.Helper()
	client := mysqlClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP VIEW IF EXISTS dc_active_customers",
		"DROP TABLE IF EXISTS dc_orders",
		"DROP TABLE IF EXISTS dc_pair",
		"DROP TABLE IF EXISTS dc_customers",
		"DROP TABLE IF EXISTS dc_probe",
		`CREATE TABLE dc_customers (
			id    INT AUTO_INCREMENT PRIMARY KEY,
			name  VARCHAR(255) NOT NULL,
			email VARCHAR(255)
		)`,
		`CREATE TABLE dc_orders (
			id          INT AUTO_INCREMENT PRIMARY KEY,
			customer_id INT NOT NULL,
			amount      DECIMAL(10,2) NOT NULL,
			CONSTRAINT fk_customer FOREIGN KEY (customer_id) REFERENCES dc_customers(id)
		)`,
		"CREATE UNIQUE INDEX dc_customers_email_idx ON dc_customers(email)",
		"CREATE VIEW dc_active_customers AS SELECT * FROM dc_customers",
		"CREATE TABLE dc_pair (a INT NOT NULL, b INT NOT NULL, PRIMARY KEY (a, b))",
		"CREATE TABLE dc_probe (i BIGINT, f DOUBLE, s TEXT, b BLOB, n TEXT, t DATETIME)",
		"INSERT INTO dc_customers (name, email) VALUES ('Alice', NULL)",
		`INSERT INTO dc_probe (i, f, s, b, n, t)
		 VALUES (7, 1.5, 'hello', X'6279746573', NULL, '2026-01-02 03:04:05')`,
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
		dialect:      db.DialectMySQL,
		placeholders: [3]string{"?", "?", "?"},
	}
}

func TestMySQL_TableStats(t *testing.T) {
	client := mysqlClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_stats_test",
		"CREATE TABLE dc_stats_test (id INT AUTO_INCREMENT PRIMARY KEY, val VARCHAR(255))",
		"INSERT INTO dc_stats_test (val) VALUES ('hello')",
	} {
		if _, err := queryExec(ctx, client, stmt); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, client, "DROP TABLE IF EXISTS dc_stats_test") //nolint:errcheck
	})

	sp, ok := client.(db.StatsProvider)
	if !ok {
		t.Fatal("mysqlClient does not implement StatsProvider")
	}

	stats, err := sp.TableStats(ctx, "dc_stats_test")
	if err != nil {
		t.Fatalf("TableStats: %v", err)
	}

	if stats.TotalBytes == nil || *stats.TotalBytes < 0 {
		t.Errorf("TotalBytes: got %v, want >= 0", stats.TotalBytes)
	}
	if stats.TableBytes == nil || *stats.TableBytes < 0 {
		t.Errorf("TableBytes: got %v, want >= 0", stats.TableBytes)
	}
	if stats.IndexBytes == nil || *stats.IndexBytes < 0 {
		t.Errorf("IndexBytes: got %v, want >= 0", stats.IndexBytes)
	}
	if stats.Engine == "" {
		t.Error("Engine: got empty, want InnoDB or similar")
	}
	if stats.CreatedAt == nil {
		t.Error("CreatedAt: got nil, want non-nil")
	}
}
