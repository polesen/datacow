package db_test

import (
	"context"
	"testing"
)

func TestPostgres_ListTablesDescription(t *testing.T) {
	writer := postgresWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_desc_pg",
		"DROP TABLE IF EXISTS dc_desc_pg_plain",
		"CREATE TABLE dc_desc_pg (id INT)",
		"COMMENT ON TABLE dc_desc_pg IS 'Postgres catalog description'",
		"CREATE TABLE dc_desc_pg_plain (id INT)",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_desc_pg")       //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_desc_pg_plain") //nolint:errcheck
	})

	entries, err := postgresClient(t).ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	got := findTableEntry(entries, "dc_desc_pg")
	if got == nil {
		t.Fatalf("ListTables missing dc_desc_pg: %v", tableEntryNames(entries))
	}
	if got.Description != "Postgres catalog description" {
		t.Errorf("dc_desc_pg description = %q, want %q", got.Description, "Postgres catalog description")
	}
	plain := findTableEntry(entries, "dc_desc_pg_plain")
	if plain == nil {
		t.Fatalf("ListTables missing dc_desc_pg_plain: %v", tableEntryNames(entries))
	}
	if plain.Description != "" {
		t.Errorf("dc_desc_pg_plain description = %q, want empty", plain.Description)
	}
}

func TestMySQL_ListTablesDescription(t *testing.T) {
	writer := mysqlWritableClient(t)
	ctx := context.Background()

	for _, stmt := range []string{
		"DROP TABLE IF EXISTS dc_desc_my",
		"DROP TABLE IF EXISTS dc_desc_my_plain",
		"CREATE TABLE dc_desc_my (id INT) COMMENT='MySQL catalog description'",
		"CREATE TABLE dc_desc_my_plain (id INT)",
	} {
		if _, err := queryExec(ctx, writer, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}
	t.Cleanup(func() {
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_desc_my")       //nolint:errcheck
		queryExec(ctx, writer, "DROP TABLE IF EXISTS dc_desc_my_plain") //nolint:errcheck
	})

	entries, err := mysqlClient(t).ListTables(ctx)
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	got := findTableEntry(entries, "dc_desc_my")
	if got == nil {
		t.Fatalf("ListTables missing dc_desc_my: %v", tableEntryNames(entries))
	}
	if got.Description != "MySQL catalog description" {
		t.Errorf("dc_desc_my description = %q, want %q", got.Description, "MySQL catalog description")
	}
	plain := findTableEntry(entries, "dc_desc_my_plain")
	if plain == nil {
		t.Fatalf("ListTables missing dc_desc_my_plain: %v", tableEntryNames(entries))
	}
	if plain.Description != "" {
		t.Errorf("dc_desc_my_plain description = %q, want empty", plain.Description)
	}
}
