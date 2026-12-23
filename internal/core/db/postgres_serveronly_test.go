package db_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func connectPostgresDSN(t *testing.T, dsn string) db.Client {
	t.Helper()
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

func TestPostgresServerOnly(t *testing.T) {
	writer := postgresWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		`DROP TABLE IF EXISTS public.dc_srv_parent`,
		`DROP SCHEMA IF EXISTS dc_srvtest CASCADE`,
		`CREATE SCHEMA dc_srvtest`,
		`CREATE TABLE public.dc_srv_parent (id SERIAL PRIMARY KEY, label TEXT NOT NULL)`,
		`CREATE TABLE dc_srvtest.dc_widgets (id SERIAL PRIMARY KEY, label TEXT NOT NULL)`,
		`CREATE TABLE dc_srvtest.dc_parts (
			id        SERIAL PRIMARY KEY,
			widget_id INT NOT NULL REFERENCES dc_srvtest.dc_widgets(id),
			note      TEXT
		)`,
		`CREATE TABLE dc_srvtest.dc_links (
			id       SERIAL PRIMARY KEY,
			parent_id INT NOT NULL REFERENCES public.dc_srv_parent(id)
		)`,
		`CREATE INDEX dc_srvtest_parts_widget_idx ON dc_srvtest.dc_parts(widget_id)`,
		`INSERT INTO public.dc_srv_parent (label) VALUES ('one')`,
		`INSERT INTO dc_srvtest.dc_widgets (label) VALUES ('widget')`,
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP SCHEMA IF EXISTS dc_srvtest CASCADE")  //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS public.dc_srv_parent") //nolint:errcheck
	})

	client := postgresClient(t)

	entries, err := client.ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	names := tableEntryNames(entries)
	assertContains(t, names, "dc_srvtest.dc_widgets")
	assertContains(t, names, "dc_srvtest.dc_parts")
	assertContains(t, names, "dc_srv_parent")
	for _, name := range names {
		schema, _, qualified := db.SplitQualifiedTable(name)
		if qualified && (schema == "information_schema" || strings.HasPrefix(schema, "pg_")) {
			t.Errorf("ListTables returned system-schema table %q", name)
		}
		if name == "public.dc_srv_parent" {
			t.Error("public table was qualified, want the bare name")
		}
	}
	if slices.Contains(names, "dc_widgets") {
		t.Error("ListTables returned a bare non-public fixture name")
	}

	cols, err := client.Describe(ctx, "dc_srvtest.dc_widgets")
	if err != nil {
		t.Fatalf("Describe qualified: %v", err)
	}
	if len(cols) != 2 || cols[0].Name != "id" || cols[1].Name != "label" {
		t.Errorf("Describe(dc_srvtest.dc_widgets) = %+v, want [id label]", cols)
	}
	// A bare name still means public.
	if cols, err = client.Describe(ctx, "dc_srv_parent"); err != nil || len(cols) != 2 {
		t.Errorf("Describe bare dc_srv_parent = %+v, %v, want two columns", cols, err)
	}

	fks, err := client.ForeignKeys(ctx, "dc_srvtest.dc_parts")
	if err != nil {
		t.Fatalf("ForeignKeys qualified: %v", err)
	}
	wantFK := db.ForeignKey{Column: "widget_id", ReferencedTable: "dc_srvtest.dc_widgets", ReferencedColumn: "id"}
	if len(fks) != 1 || fks[0] != wantFK {
		t.Errorf("ForeignKeys(dc_srvtest.dc_parts) = %+v, want [%+v]", fks, wantFK)
	}
	fks, err = client.ForeignKeys(ctx, "dc_srvtest.dc_links")
	if err != nil {
		t.Fatalf("ForeignKeys to public: %v", err)
	}
	wantPublicFK := db.ForeignKey{Column: "parent_id", ReferencedTable: "dc_srv_parent", ReferencedColumn: "id"}
	if len(fks) != 1 || fks[0] != wantPublicFK {
		t.Errorf("ForeignKeys(dc_srvtest.dc_links) = %+v, want [%+v]", fks, wantPublicFK)
	}

	pk, err := client.PrimaryKeyColumns(ctx, "dc_srvtest.dc_parts")
	if err != nil {
		t.Fatalf("PrimaryKeyColumns qualified: %v", err)
	}
	if !slices.Equal(pk, []string{"id"}) {
		t.Errorf("PrimaryKeyColumns(dc_srvtest.dc_parts) = %v, want [id]", pk)
	}

	idxs, err := client.Indexes(ctx, "dc_srvtest.dc_parts")
	if err != nil {
		t.Fatalf("Indexes qualified: %v", err)
	}
	foundIndex := false
	for _, idx := range idxs {
		if idx.Name == "dc_srvtest_parts_widget_idx" && slices.Equal(idx.Columns, []string{"widget_id"}) {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Errorf("dc_srvtest_parts_widget_idx missing from %+v", idxs)
	}

	sp, ok := client.(db.StatsProvider)
	if !ok {
		t.Fatal("postgres client does not implement StatsProvider")
	}
	stats, err := sp.TableStats(ctx, "dc_srvtest.dc_widgets")
	if err != nil {
		t.Fatalf("TableStats qualified: %v", err)
	}
	if stats.TotalBytes == nil {
		t.Error("TableStats TotalBytes is nil for a qualified table")
	}

	introspector, ok := client.(db.Introspector)
	if !ok {
		t.Fatal("postgres client does not implement Introspector")
	}
	schemas, err := introspector.IntrospectSchema(ctx)
	if err != nil {
		t.Fatalf("IntrospectSchema: %v", err)
	}
	var parts *db.TableSchema
	for i := range schemas {
		if schemas[i].Name == "dc_srvtest.dc_parts" {
			parts = &schemas[i]
			break
		}
	}
	if parts == nil {
		t.Fatal("IntrospectSchema has no dc_srvtest.dc_parts entry")
	}
	if len(parts.Columns) != 3 {
		t.Errorf("dc_srvtest.dc_parts columns = %+v, want three columns", parts.Columns)
	}
	if len(parts.ForeignKeys) != 1 || parts.ForeignKeys[0] != wantFK {
		t.Errorf("dc_srvtest.dc_parts foreign keys = %+v, want [%+v]", parts.ForeignKeys, wantFK)
	}
	foundIndex = false
	for _, idx := range parts.Indexes {
		if idx.Name == "dc_srvtest_parts_widget_idx" {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Errorf("dc_srvtest.dc_parts indexes = %+v, want dc_srvtest_parts_widget_idx", parts.Indexes)
	}

	// A server-only URL lands on the postgres database.
	serverDSN := postgresServerOnlyDSN(t)
	if insp := db.Inspect(serverDSN, db.ConnectOptions{}); insp.Database != "postgres" {
		t.Errorf("Inspect(server-only) Database = %q, want postgres", insp.Database)
	}
	serverClient := connectPostgresDSN(t, serverDSN)
	rows, err := serverClient.Query(ctx, "SELECT current_database() AS db")
	if err != nil {
		t.Fatalf("server-only current_database: %v", err)
	}
	if len(rows) != 1 || rows[0]["db"] != "postgres" {
		t.Errorf("server-only current_database = %+v, want one postgres row", rows)
	}
	if _, err := serverClient.ListTables(ctx); err != nil {
		t.Errorf("server-only ListTables: %v", err)
	}
}
