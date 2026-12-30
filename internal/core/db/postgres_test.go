package db_test

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/db"
)

func postgresClient(t *testing.T) db.Client {
	t.Helper()
	return connectPostgres(t, db.Connect)
}

func postgresWritableClient(t *testing.T) db.Client {
	t.Helper()
	return connectPostgres(t, db.ConnectWritable)
}

func connectPostgres(t *testing.T, connect func(string) (db.Client, error)) db.Client {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	client, err := connect(dsn)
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

func TestPostgres_ReadOnly(t *testing.T) {
	assertPostgresReadOnly(t, postgresClient(t))
}

func TestPostgres_ReadOnlyOverridesDSNOptions(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	q := u.Query()
	q.Set("options", "-c default_transaction_read_only=off")
	// pgx follows libpq, which does not decode "+" as a space.
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")

	client, err := db.Connect(u.String())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	assertPostgresReadOnly(t, client)
}

func assertPostgresReadOnly(t *testing.T, client db.Client) {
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
			writer := postgresWritableClient(t)
			writer.Query(ctx, "DROP TABLE IF EXISTS "+table) //nolint:errcheck
		})
		t.Fatal("CREATE TABLE succeeded on a read-only connection")
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "read only") && !strings.Contains(msg, "read-only") {
		t.Errorf("error = %q, want a read-only rejection", err)
	}
}

func TestPostgres_Conformance(t *testing.T) {
	runClientConformance(t, postgresConformanceFixture(t))
}

func postgresConformanceFixture(t *testing.T) conformanceFixture {
	t.Helper()
	writer := postgresWritableClient(t)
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
		`CREATE TABLE dc_regions (
			country TEXT NOT NULL,
			code    TEXT NOT NULL,
			PRIMARY KEY (country, code)
		)`,
		`CREATE TABLE dc_sites (
			id          SERIAL PRIMARY KEY,
			country     TEXT NOT NULL,
			region_code TEXT NOT NULL,
			CONSTRAINT fk_site_region FOREIGN KEY (country, region_code)
				REFERENCES dc_regions(country, code)
		)`,
		"CREATE TABLE dc_probe (i BIGINT, f DOUBLE PRECISION, s TEXT, b BYTEA, n TEXT, t TIMESTAMP)",
		"INSERT INTO dc_customers (name, email) VALUES ('Alice', NULL)",
		`INSERT INTO dc_probe (i, f, s, b, n, t)
		 VALUES (7, 1.5, 'hello', '\x6279746573', NULL, '2026-01-02 03:04:05')`,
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
		client:       postgresClient(t),
		dialect:      db.DialectPostgres,
		placeholders: [3]string{"$1", "$2", "$3"},
	}
}

func TestPostgres_TableStats(t *testing.T) {
	writer := postgresWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_stats_test",
		`CREATE TABLE dc_stats_test (id SERIAL PRIMARY KEY, val TEXT)`,
		"INSERT INTO dc_stats_test (val) VALUES ('hello')",
		"ANALYZE dc_stats_test",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_stats_test") //nolint:errcheck
	})

	client := postgresClient(t)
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

func TestPostgres_TableSizes(t *testing.T) {
	writer := postgresWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP VIEW IF EXISTS dc_size_view",
		"DROP TABLE IF EXISTS dc_size_big",
		"DROP TABLE IF EXISTS dc_size_small",
		`CREATE TABLE dc_size_big (id SERIAL PRIMARY KEY, val TEXT)`,
		`INSERT INTO dc_size_big (val)
		 SELECT repeat('x', 500) FROM generate_series(1, 200)`,
		"CREATE TABLE dc_size_small (id SERIAL PRIMARY KEY, val TEXT)",
		"CREATE VIEW dc_size_view AS SELECT * FROM dc_size_big",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP VIEW IF EXISTS dc_size_view")   //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_size_big")   //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_size_small") //nolint:errcheck
	})

	client := postgresClient(t)
	sp, ok := client.(db.TableSizesProvider)
	if !ok {
		t.Fatal("postgresClient does not implement TableSizesProvider")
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

func TestPostgres_ServerInfo(t *testing.T) {
	client := postgresClient(t)
	provider, ok := client.(db.ServerInfoProvider)
	if !ok {
		t.Fatal("postgresClient does not implement ServerInfoProvider")
	}
	info, err := provider.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if info.Version == "" {
		t.Error("Version is empty")
	}
	if info.Variant != "PostgreSQL" {
		t.Errorf("Variant = %q, want PostgreSQL", info.Variant)
	}
	if info.Database == "" {
		t.Error("Database is empty")
	}
	if info.Encoding == "" {
		t.Error("Encoding is empty")
	}
	foundExtension := false
	for _, ext := range info.Extensions {
		if ext.Name == "plpgsql" {
			foundExtension = true
		}
	}
	if !foundExtension {
		t.Errorf("Extensions missing plpgsql: %+v", info.Extensions)
	}
	for _, want := range []string{"server_version", "max_connections"} {
		found := false
		for _, setting := range info.Settings {
			if setting.Name == want && setting.Scope == db.SettingScopeServer {
				found = true
			}
		}
		if !found {
			t.Errorf("Settings missing %s (server scope)", want)
		}
	}
	if got := info.Summary(); got == "" || strings.Contains(got, "user "+info.CurrentUser) {
		t.Errorf("Summary = %q, want non-empty without the current user", got)
	}
}
