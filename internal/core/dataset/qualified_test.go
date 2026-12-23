package dataset_test

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

// mysqlServerOnlyInfo derives a no-database DSN and the named database from
// TEST_MYSQL_DSN, in either native or mysql:// URL form.
func mysqlServerOnlyInfo(t *testing.T) (string, string) {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	if strings.HasPrefix(dsn, "mysql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("parse TEST_MYSQL_DSN: %v", err)
		}
		dbName := strings.TrimPrefix(u.Path, "/")
		u.Path = "/"
		return u.String(), dbName
	}
	i := strings.Index(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	rest := dsn[i+len("@tcp("):]
	j := strings.Index(rest, ")")
	if j < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	tail := strings.TrimPrefix(rest[j+1:], "/")
	dbName, params, _ := strings.Cut(tail, "?")
	if params != "" {
		params = "?" + params
	}
	return dsn[:i+len("@tcp(")+j+1] + "/" + params, dbName
}

func connectDatasetDSN(t *testing.T, dsn string, writable bool) db.Client {
	t.Helper()
	connect := db.Connect
	if writable {
		connect = db.ConnectWritable
	}
	client, err := connect(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := client.Ping(context.Background()); err != nil {
		_ = client.Close()
		t.Fatalf("not reachable: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestExecutorQualifiedTableMySQLServerOnly(t *testing.T) {
	serverDSN, dbName := mysqlServerOnlyInfo(t)
	if dbName == "" {
		t.Fatal("TEST_MYSQL_DSN carries no database name")
	}
	writer := connectDatasetDSN(t, os.Getenv("TEST_MYSQL_DSN"), true)
	ctx := context.Background()
	for _, stmt := range []string{
		"DROP TABLE IF EXISTS ds_srv_products",
		`CREATE TABLE ds_srv_products (
			id    INT AUTO_INCREMENT PRIMARY KEY,
			name  VARCHAR(255) NOT NULL
		)`,
		"INSERT INTO ds_srv_products (name) VALUES ('Apple'), ('Banana')",
	} {
		if _, err := writer.Query(ctx, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		writer.Query(ctx, "DROP TABLE IF EXISTS ds_srv_products") //nolint:errcheck
	})

	client := connectDatasetDSN(t, serverDSN, false)
	ex := dataset.NewExecutor(client)
	qualified := dbName + ".ds_srv_products"

	cols, err := ex.Columns(ctx, dataset.Dataset{Name: qualified, Table: qualified})
	if err != nil {
		t.Fatalf("Columns(%s): %v", qualified, err)
	}
	if len(cols) != 2 {
		t.Fatalf("Columns(%s) = %+v, want two columns", qualified, cols)
	}

	result, err := ex.Query(ctx, dataset.Dataset{Name: qualified, Table: qualified},
		dataset.QueryOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("Query(%s): %v", qualified, err)
	}
	if result.TotalRows == nil || *result.TotalRows != 2 || len(result.Rows) != 2 {
		t.Errorf("Query(%s) = total %v, %d rows, want two rows", qualified, result.TotalRows, len(result.Rows))
	}

	// A SQL dataset runs its qualified SQL verbatim under the subquery wrap;
	// the server-only client has no default database, so a bare name would fail.
	sqlDS := dataset.Dataset{
		Name: "qualified_sql",
		SQL:  "SELECT id, name FROM " + qualified,
	}
	result, err = ex.Query(ctx, sqlDS, dataset.QueryOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("Query SQL dataset: %v", err)
	}
	if result.TotalRows == nil || *result.TotalRows != 2 {
		t.Errorf("SQL dataset total = %v, want 2", result.TotalRows)
	}

	// When the seeded sample database is present, a SQL dataset can join
	// across databases with fully qualified names.
	if rows, err := client.Query(ctx, "SELECT email FROM datacow_sample.users LIMIT 1"); err == nil && len(rows) > 0 {
		crossDS := dataset.Dataset{
			Name: "cross_db",
			SQL: "SELECT u.email AS email, p.name AS name " +
				"FROM datacow_sample.users u JOIN " + qualified + " p ON p.id = 1",
		}
		result, err = ex.Query(ctx, crossDS, dataset.QueryOptions{Page: 1, PageSize: 10})
		if err != nil {
			t.Fatalf("cross-db SQL dataset: %v", err)
		}
		if len(result.Rows) == 0 {
			t.Error("cross-db SQL dataset returned no rows")
		}
	}
}

func TestExecutorQualifiedTablePostgres(t *testing.T) {
	client := pgClient(t)
	ctx := context.Background()
	for _, stmt := range []string{
		"DROP SCHEMA IF EXISTS dc_ds_srv CASCADE",
		"CREATE SCHEMA dc_ds_srv",
		`CREATE TABLE dc_ds_srv.ds_widgets (id SERIAL PRIMARY KEY, label TEXT NOT NULL)`,
		"INSERT INTO dc_ds_srv.ds_widgets (label) VALUES ('one'), ('two')",
	} {
		if _, err := client.Query(ctx, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		client.Query(ctx, "DROP SCHEMA IF EXISTS dc_ds_srv CASCADE") //nolint:errcheck
	})

	ex := dataset.NewExecutor(client)
	qualified := "dc_ds_srv.ds_widgets"
	result, err := ex.Query(ctx, dataset.Dataset{Name: qualified, Table: qualified},
		dataset.QueryOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("Query(%s): %v", qualified, err)
	}
	if result.TotalRows == nil || *result.TotalRows != 2 || len(result.Rows) != 2 {
		t.Errorf("Query(%s) = total %v, %d rows, want two rows", qualified, result.TotalRows, len(result.Rows))
	}
}

func TestExecutorInvalidQualifiedTableNames(t *testing.T) {
	client := sqliteClient(t)
	ctx := context.Background()
	ex := dataset.NewExecutor(client)

	for _, name := range []string{"a.b.c", "db..table", ".table", "db.", "db.bad-name", "bad-name.table", "db.table; DROP TABLE ds_products"} {
		ds := dataset.Dataset{Name: name, Table: name}
		if _, err := ex.Columns(ctx, ds); err == nil || !strings.Contains(err.Error(), "invalid table name") {
			t.Errorf("Columns(%q) err = %v, want an invalid table name error", name, err)
		}
		if _, err := ex.Query(ctx, ds, dataset.QueryOptions{Page: 1, PageSize: 10}); err == nil {
			t.Errorf("Query(%q) succeeded, want an error", name)
		}
	}

	// SQLite has no schema level to qualify with.
	ds := dataset.Dataset{Name: "main.ds_products", Table: "main.ds_products"}
	if _, err := ex.Columns(ctx, ds); err == nil || !strings.Contains(err.Error(), "not supported for sqlite") {
		t.Errorf("Columns(main.ds_products) err = %v, want a sqlite rejection", err)
	}

	// A bare name still works on SQLite.
	if _, err := ex.Columns(ctx, dataset.Dataset{Name: "ds_products", Table: "ds_products"}); err != nil {
		t.Errorf("Columns(ds_products) on sqlite: %v", err)
	}
}
