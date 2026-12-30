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

func TestPostgres_TableDetailAndIndexes(t *testing.T) {
	writer := postgresWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_detail_part CASCADE",
		"DROP TABLE IF EXISTS dc_detail_pg CASCADE",
		"CREATE TABLE dc_detail_pg (id INT, body TEXT, n INT)",
		"CREATE INDEX dc_detail_expr_idx ON dc_detail_pg ((lower(body)))",
		"CREATE INDEX dc_detail_partial_idx ON dc_detail_pg (n) WHERE n > 0",
		"CREATE INDEX dc_detail_gin_idx ON dc_detail_pg USING gin (to_tsvector('english', body))",
		"CREATE TABLE dc_detail_part (id INT, d DATE NOT NULL) PARTITION BY RANGE (d)",
		"CREATE TABLE dc_detail_part_2024 PARTITION OF dc_detail_part FOR VALUES FROM ('2024-01-01') TO ('2025-01-01')",
		"CREATE TABLE dc_detail_part_rest PARTITION OF dc_detail_part FOR VALUES FROM ('2025-01-01') TO (MAXVALUE)",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		for _, stmt := range []string{
			"DROP TABLE IF EXISTS dc_detail_part CASCADE",
			"DROP TABLE IF EXISTS dc_detail_pg CASCADE",
		} {
			if _, err := queryExec(ctx, writer, stmt); err != nil {
				t.Errorf("cleanup %q: %v", stmt, err)
			}
		}
	})

	client := postgresClient(t)
	provider, ok := client.(db.TableDetailProvider)
	if !ok {
		t.Fatal("postgresClient does not implement TableDetailProvider")
	}

	info, err := provider.TableDetail(ctx, "dc_detail_part")
	if err != nil {
		t.Fatalf("TableDetail partitioned: %v", err)
	}
	if info.AccessMethod != "" {
		t.Errorf("AccessMethod = %q, want empty for partitioned parent", info.AccessMethod)
	}
	if info.Partitioning == nil {
		t.Fatal("Partitioning nil, want RANGE partitioning")
	}
	if info.Partitioning.Method != "RANGE" {
		t.Errorf("Method = %q, want RANGE", info.Partitioning.Method)
	}
	if info.Partitioning.Expression == "" {
		t.Error("Partitioning.Expression empty, want key column/expression")
	}
	gotParts := map[string]string{}
	for _, p := range info.Partitioning.Partitions {
		gotParts[p.Name] = p.Description
		if p.TotalBytes == nil {
			t.Errorf("partition %s TotalBytes nil, want non-nil", p.Name)
		}
	}
	if _, ok := gotParts["dc_detail_part_2024"]; !ok {
		t.Errorf("partitions = %v, want dc_detail_part_2024 present", gotParts)
	}
	if _, ok := gotParts["dc_detail_part_rest"]; !ok {
		t.Errorf("partitions = %v, want dc_detail_part_rest present", gotParts)
	}

	plain, err := provider.TableDetail(ctx, "dc_detail_pg")
	if err != nil {
		t.Fatalf("TableDetail plain: %v", err)
	}
	if plain.AccessMethod != "heap" {
		t.Errorf("AccessMethod = %q, want heap", plain.AccessMethod)
	}
	if plain.Partitioning != nil {
		t.Errorf("Partitioning = %+v, want nil for plain table", plain.Partitioning)
	}

	sp, ok := client.(db.StatsProvider)
	if !ok {
		t.Fatal("postgresClient does not implement StatsProvider")
	}
	stats, err := sp.TableStats(ctx, "dc_detail_part")
	if err != nil {
		t.Fatalf("TableStats partitioned parent: %v", err)
	}
	if stats.TotalBytes == nil {
		t.Error("partitioned parent TotalBytes nil, want non-nil")
	}

	idxs, err := client.Indexes(ctx, "dc_detail_pg")
	if err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	byName := map[string]db.Index{}
	for _, ix := range idxs {
		byName[ix.Name] = ix
	}
	if ginIx, ok := byName["dc_detail_gin_idx"]; !ok {
		t.Errorf("Indexes missing gin index: %v", byName)
	} else if ginIx.Type != "gin" {
		t.Errorf("gin index Type = %q, want gin", ginIx.Type)
	}
	if exprIx, ok := byName["dc_detail_expr_idx"]; !ok {
		t.Errorf("Indexes missing expression index: %v", byName)
	} else {
		if exprIx.Expression == "" {
			t.Error("expression index Expression empty, want lower(body)")
		}
		if len(exprIx.Columns) != 0 {
			t.Errorf("expression index Columns = %v, want empty", exprIx.Columns)
		}
	}
	if partIx, ok := byName["dc_detail_partial_idx"]; !ok {
		t.Errorf("Indexes missing partial index: %v", byName)
	} else {
		if partIx.Partial == nil || !*partIx.Partial {
			t.Errorf("partial index Partial = %v, want true pointer", partIx.Partial)
		}
		if partIx.Predicate == "" {
			t.Error("partial index Predicate empty, want n > 0")
		}
	}

	introspector, ok := client.(db.Introspector)
	if !ok {
		t.Fatal("postgresClient does not implement Introspector")
	}
	schemas, err := introspector.IntrospectSchema(ctx)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	found := false
	for _, s := range schemas {
		if s.Name != "dc_detail_pg" {
			continue
		}
		found = true
		for _, ix := range s.Indexes {
			if ix.Name == "dc_detail_gin_idx" && ix.Type != "gin" {
				t.Errorf("bulk gin Type = %q, want gin", ix.Type)
			}
			if ix.Name == "dc_detail_expr_idx" && ix.Expression == "" {
				t.Error("bulk expression index Expression empty")
			}
			if ix.Name == "dc_detail_partial_idx" && (ix.Partial == nil || !*ix.Partial) {
				t.Errorf("bulk partial Partial = %v, want true", ix.Partial)
			}
		}
	}
	if !found {
		t.Fatal("IntrospectSchema missing dc_detail_pg")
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
