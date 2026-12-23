package db_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func connectMySQLDSN(t *testing.T, dsn string) db.Client {
	t.Helper()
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

func TestMySQLServerOnly(t *testing.T) {
	writer := mysqlWritableClient(t)
	ctx := context.Background()
	dbName, _ := mysqlDBNameAndRest(t, os.Getenv("TEST_MYSQL_DSN"))
	if dbName == "" {
		t.Fatal("TEST_MYSQL_DSN carries no database name")
	}

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_srv_child",
		"DROP TABLE IF EXISTS dc_srv_parent",
		`CREATE TABLE dc_srv_parent (
			id    INT AUTO_INCREMENT PRIMARY KEY,
			label VARCHAR(255) NOT NULL
		)`,
		`CREATE TABLE dc_srv_child (
			id        INT AUTO_INCREMENT PRIMARY KEY,
			parent_id INT NOT NULL,
			note      VARCHAR(255),
			CONSTRAINT fk_srv_parent FOREIGN KEY (parent_id) REFERENCES dc_srv_parent(id)
		)`,
		"CREATE INDEX dc_srv_child_parent_idx ON dc_srv_child(parent_id)",
		"INSERT INTO dc_srv_parent (label) VALUES ('one')",
		"INSERT INTO dc_srv_child (parent_id, note) VALUES (1, 'first')",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_srv_child")  //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_srv_parent") //nolint:errcheck
	})

	parent := dbName + ".dc_srv_parent"
	child := dbName + ".dc_srv_child"
	client := connectMySQLDSN(t, mysqlServerOnlyDSN(t))

	entries, err := client.ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	names := tableEntryNames(entries)
	assertContains(t, names, parent)
	assertContains(t, names, child)
	for _, name := range names {
		if !strings.Contains(name, ".") {
			t.Errorf("server-only ListTables returned bare name %q", name)
		}
		for _, sys := range []string{"information_schema.", "performance_schema.", "mysql.", "sys."} {
			if strings.HasPrefix(name, sys) {
				t.Errorf("server-only ListTables returned system table %q", name)
			}
		}
	}
	if slices.Contains(names, "dc_srv_parent") {
		t.Error("server-only ListTables returned a bare fixture name")
	}

	// The seeded sample database is present only on a seeded host, so its
	// qualified names are asserted only when it answers.
	if sampleRows, err := client.Query(ctx, "SHOW TABLES FROM datacow_sample"); err == nil && len(sampleRows) > 0 {
		cols, err := client.Describe(ctx, "datacow_sample.users")
		if err == nil && len(cols) > 0 {
			assertContains(t, names, "datacow_sample.users")
		} else {
			for _, row := range sampleRows {
				for _, v := range row {
					if s, ok := v.(string); ok {
						assertContains(t, names, "datacow_sample."+s)
						goto sampleChecked
					}
					if b, ok := v.([]byte); ok {
						assertContains(t, names, "datacow_sample."+string(b))
						goto sampleChecked
					}
				}
			}
		}
	}
sampleChecked:

	cols, err := client.Describe(ctx, parent)
	if err != nil {
		t.Fatalf("Describe(%s): %v", parent, err)
	}
	if len(cols) != 2 || cols[0].Name != "id" || cols[1].Name != "label" {
		t.Errorf("Describe(%s) = %+v, want [id label]", parent, cols)
	}

	fks, err := client.ForeignKeys(ctx, child)
	if err != nil {
		t.Fatalf("ForeignKeys(%s): %v", child, err)
	}
	wantFK := db.ForeignKey{Column: "parent_id", ReferencedTable: parent, ReferencedColumn: "id"}
	if len(fks) != 1 || fks[0] != wantFK {
		t.Errorf("ForeignKeys(%s) = %+v, want [%+v]", child, fks, wantFK)
	}

	pk, err := client.PrimaryKeyColumns(ctx, child)
	if err != nil {
		t.Fatalf("PrimaryKeyColumns(%s): %v", child, err)
	}
	if !slices.Equal(pk, []string{"id"}) {
		t.Errorf("PrimaryKeyColumns(%s) = %v, want [id]", child, pk)
	}

	idxs, err := client.Indexes(ctx, child)
	if err != nil {
		t.Fatalf("Indexes(%s): %v", child, err)
	}
	foundIndex := false
	for _, idx := range idxs {
		if idx.Name == "dc_srv_child_parent_idx" && slices.Equal(idx.Columns, []string{"parent_id"}) {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Errorf("dc_srv_child_parent_idx missing from %+v", idxs)
	}

	sp, ok := client.(db.StatsProvider)
	if !ok {
		t.Fatal("server-only client does not implement StatsProvider")
	}
	stats, err := sp.TableStats(ctx, parent)
	if err != nil {
		t.Fatalf("TableStats(%s): %v", parent, err)
	}
	if stats.Engine == "" {
		t.Error("TableStats Engine is empty, want a storage engine")
	}

	introspector, ok := client.(db.Introspector)
	if !ok {
		t.Fatal("server-only client does not implement Introspector")
	}
	schemas, err := introspector.IntrospectSchema(ctx)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	var childSchema *db.TableSchema
	for i := range schemas {
		if schemas[i].Name == child {
			childSchema = &schemas[i]
			break
		}
	}
	if childSchema == nil {
		t.Fatalf("IntrospectSchema has no %s entry", child)
	}
	if len(childSchema.Columns) != 3 {
		t.Errorf("%s columns = %+v, want three columns", child, childSchema.Columns)
	}
	if len(childSchema.ForeignKeys) != 1 || childSchema.ForeignKeys[0] != wantFK {
		t.Errorf("%s foreign keys = %+v, want [%+v]", child, childSchema.ForeignKeys, wantFK)
	}
	foundIndex = false
	for _, idx := range childSchema.Indexes {
		if idx.Name == "dc_srv_child_parent_idx" {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Errorf("%s indexes = %+v, want dc_srv_child_parent_idx", child, childSchema.Indexes)
	}

	// The native form with no slash at all connects server-only too.
	noSlash := connectMySQLDSN(t, mysqlServerOnlyNativeDSNNoSlash(t))
	noSlashEntries, err := noSlash.ListTables(ctx)
	if err != nil {
		t.Fatalf("no-slash ListTables: %v", err)
	}
	assertContains(t, tableEntryNames(noSlashEntries), parent)

	// Named mode keeps bare names, and a qualified name still resolves there.
	namedEntries, err := writer.ListTables(ctx)
	if err != nil {
		t.Fatalf("named ListTables: %v", err)
	}
	assertContains(t, tableEntryNames(namedEntries), "dc_srv_parent")
	if slices.Contains(tableEntryNames(namedEntries), parent) {
		t.Error("named ListTables returned the qualified fixture name")
	}
	if _, err := writer.Describe(ctx, parent); err != nil {
		t.Errorf("named Describe(%s): %v", parent, err)
	}
}
