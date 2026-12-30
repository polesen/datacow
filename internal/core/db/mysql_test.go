package db_test

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/db"
)

func mysqlClient(t *testing.T) db.Client {
	t.Helper()
	return connectMySQL(t, db.Connect)
}

func mysqlWritableClient(t *testing.T) db.Client {
	t.Helper()
	return connectMySQL(t, db.ConnectWritable)
}

func connectMySQL(t *testing.T, connect func(string) (db.Client, error)) db.Client {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	client, err := connect(dsn)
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

func TestMySQL_ReadOnly(t *testing.T) {
	assertMySQLReadOnly(t, mysqlClient(t))
}

func TestMySQL_ReadOnlyOverridesDSNParam(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}

	client, err := db.Connect(dsn + sep + "transaction_read_only=off")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	assertMySQLReadOnly(t, client)
}

func assertMySQLReadOnly(t *testing.T, client db.Client) {
	t.Helper()
	ctx := context.Background()

	rows, err := client.Query(ctx, "SELECT 1 AS n")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("read: got %v, want one row", rows)
	}

	table := "dc_readonly_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	_, err = client.Query(ctx, "CREATE TABLE "+table+" (id INT)")
	if err == nil {
		t.Cleanup(func() {
			writer := mysqlWritableClient(t)
			writer.Query(ctx, "DROP TABLE IF EXISTS "+table) //nolint:errcheck
		})
		t.Fatal("CREATE TABLE succeeded on a read-only connection")
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "read only") && !strings.Contains(msg, "read-only") {
		t.Errorf("error = %q, want a read-only rejection", err)
	}
}

func TestMySQL_Conformance(t *testing.T) {
	runClientConformance(t, mysqlConformanceFixture(t))
}

func mysqlConformanceFixture(t *testing.T) conformanceFixture {
	t.Helper()
	writer := mysqlWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP VIEW IF EXISTS dc_active_customers",
		"DROP TABLE IF EXISTS dc_orders",
		"DROP TABLE IF EXISTS dc_pair",
		"DROP TABLE IF EXISTS dc_sites",
		"DROP TABLE IF EXISTS dc_regions",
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
		"CREATE INDEX dc_customers_lower_name_idx ON dc_customers ((lower(name)))",
		"CREATE VIEW dc_active_customers AS SELECT * FROM dc_customers",
		"CREATE TABLE dc_pair (a INT NOT NULL, b INT NOT NULL, PRIMARY KEY (a, b))",
		`CREATE TABLE dc_regions (
			country VARCHAR(255) NOT NULL,
			code    VARCHAR(255) NOT NULL,
			PRIMARY KEY (country, code)
		)`,
		`CREATE TABLE dc_sites (
			id          INT AUTO_INCREMENT PRIMARY KEY,
			country     VARCHAR(255) NOT NULL,
			region_code VARCHAR(255) NOT NULL,
			CONSTRAINT fk_site_region FOREIGN KEY (country, region_code)
				REFERENCES dc_regions(country, code)
		)`,
		"CREATE TABLE dc_probe (i BIGINT, f DOUBLE, s TEXT, b BLOB, n TEXT, t DATETIME)",
		"INSERT INTO dc_customers (name, email) VALUES ('Alice', NULL)",
		`INSERT INTO dc_probe (i, f, s, b, n, t)
		 VALUES (7, 1.5, 'hello', X'6279746573', NULL, '2026-01-02 03:04:05')`,
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}

	t.Cleanup(func() {
		for _, stmt := range []string{
			"DROP VIEW IF EXISTS dc_active_customers",
			"DROP TABLE IF EXISTS dc_orders",
			"DROP TABLE IF EXISTS dc_pair",
			"DROP TABLE IF EXISTS dc_sites",
			"DROP TABLE IF EXISTS dc_regions",
			"DROP TABLE IF EXISTS dc_customers",
			"DROP TABLE IF EXISTS dc_probe",
		} {
			queryExec(ctx, writer, stmt) //nolint:errcheck
		}
	})

	return conformanceFixture{
		client:       mysqlClient(t),
		dialect:      db.DialectMySQL,
		placeholders: [3]string{"?", "?", "?"},
	}
}

func TestMySQL_TableStats(t *testing.T) {
	writer := mysqlWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_stats_test",
		"CREATE TABLE dc_stats_test (id INT AUTO_INCREMENT PRIMARY KEY, val VARCHAR(255))",
		"INSERT INTO dc_stats_test (val) VALUES ('hello')",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_stats_test") //nolint:errcheck
	})

	client := mysqlClient(t)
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

func TestMySQL_TableSizes(t *testing.T) {
	writer := mysqlWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP VIEW IF EXISTS dc_size_view",
		"DROP TABLE IF EXISTS dc_size_big",
		"DROP TABLE IF EXISTS dc_size_small",
		"CREATE TABLE dc_size_big (id INT AUTO_INCREMENT PRIMARY KEY, val VARCHAR(1000))",
		`INSERT INTO dc_size_big (val)
		 WITH RECURSIVE gen(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM gen WHERE x < 900)
		 SELECT REPEAT('x', 500) FROM gen`,
		"ANALYZE TABLE dc_size_big",
		"CREATE TABLE dc_size_small (id INT AUTO_INCREMENT PRIMARY KEY, val VARCHAR(255))",
		"CREATE VIEW dc_size_view AS SELECT * FROM dc_size_big",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP VIEW IF EXISTS dc_size_view")   //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_size_big")   //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_size_small") //nolint:errcheck
	})

	client := mysqlClient(t)
	sp, ok := client.(db.TableSizesProvider)
	if !ok {
		t.Fatal("mysqlClient does not implement TableSizesProvider")
	}

	sizes, err := sp.TableSizes(ctx)
	if err != nil {
		t.Fatalf("TableSizes: %v", err)
	}
	big, ok := sizes["dc_size_big"]
	if !ok {
		t.Fatalf("TableSizes missing dc_size_big: %v", sizes)
	}
	small, ok := sizes["dc_size_small"]
	if !ok {
		t.Fatalf("TableSizes missing dc_size_small: %v", sizes)
	}
	if big <= small {
		t.Errorf("TableSizes dc_size_big = %d, want > dc_size_small = %d", big, small)
	}
	if _, ok := sizes["dc_size_view"]; ok {
		t.Errorf("TableSizes includes view dc_size_view = %d, want absent", sizes["dc_size_view"])
	}
}

func TestMySQL_ServerInfo(t *testing.T) {
	client := mysqlClient(t)
	provider, ok := client.(db.ServerInfoProvider)
	if !ok {
		t.Fatal("mysqlClient does not implement ServerInfoProvider")
	}
	info, err := provider.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if info.Version == "" {
		t.Error("Version is empty")
	}
	if info.Variant != "MySQL" && info.Variant != "MariaDB" {
		t.Errorf("Variant = %q, want MySQL or MariaDB", info.Variant)
	}
	if info.Database == "" {
		t.Error("Database is empty")
	}
	for _, want := range []string{"time_zone", "max_connections"} {
		found := false
		for _, setting := range info.Settings {
			if strings.EqualFold(setting.Name, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("Settings missing %s", want)
		}
	}
}
