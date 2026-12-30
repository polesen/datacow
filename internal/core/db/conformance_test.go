package db_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/schema"
)

// conformanceFixture is a database that already holds the conformance schema.
// The suite only reads, so a client whose connections are read-only can take
// part.
type conformanceFixture struct {
	client       db.Client
	dialect      db.Dialect
	placeholders [3]string
}

// conformanceTablePrefix scopes catalog comparisons to the tables this suite
// owns. Other packages share the test database, and their DDL can land between
// two catalog reads.
const conformanceTablePrefix = "dc_"

func runClientConformance(t *testing.T, f conformanceFixture) {
	t.Helper()
	ctx := context.Background()
	client := f.client

	t.Run("Dialect", func(t *testing.T) {
		if got := client.Dialect(); got != f.dialect {
			t.Errorf("Dialect() = %q, want %q", got, f.dialect)
		}
	})

	t.Run("ListTables", func(t *testing.T) {
		entries, err := client.ListTables(ctx)
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		names := tableEntryNames(entries)
		assertContains(t, names, "dc_customers")
		assertContains(t, names, "dc_orders")
		got := findTableEntry(entries, "dc_customers")
		if got == nil || got.Kind != db.KindTable {
			t.Errorf("dc_customers: got %+v, want KindTable", got)
		}
	})

	t.Run("ListTables_View", func(t *testing.T) {
		entries, err := client.ListTables(ctx)
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		got := findTableEntry(entries, "dc_active_customers")
		if got == nil || got.Kind != db.KindView {
			t.Errorf("dc_active_customers: got %+v, want KindView", got)
		}
	})

	t.Run("Indexes", func(t *testing.T) {
		idx, err := client.Indexes(ctx, "dc_customers")
		if err != nil {
			t.Fatalf("Indexes: %v", err)
		}
		var found *db.Index
		for i := range idx {
			if idx[i].Name == "dc_customers_email_idx" {
				found = &idx[i]
			}
		}
		if found == nil {
			t.Fatalf("dc_customers_email_idx not in %+v", idx)
		}
		if !found.Unique {
			t.Error("expected unique index")
		}
		if len(found.Columns) != 1 || found.Columns[0] != "email" {
			t.Errorf("columns: got %v, want [email]", found.Columns)
		}
	})

	t.Run("Describe", func(t *testing.T) {
		cols, err := client.Describe(ctx, "dc_customers")
		if err != nil {
			t.Fatalf("Describe: %v", err)
		}
		if len(cols) != 3 {
			t.Fatalf("expected 3 columns, got %d", len(cols))
		}
		assertColumn(t, cols[0], "id", false)
		assertColumn(t, cols[1], "name", false)
		assertColumn(t, cols[2], "email", true)
		for _, c := range cols {
			if c.Type == "" {
				t.Errorf("column %q has an empty type", c.Name)
			}
		}
	})

	t.Run("ForeignKeys", func(t *testing.T) {
		fks, err := client.ForeignKeys(ctx, "dc_orders")
		if err != nil {
			t.Fatalf("ForeignKeys: %v", err)
		}
		if len(fks) != 1 {
			t.Fatalf("expected 1 FK, got %d", len(fks))
		}
		if fks[0].Column != "customer_id" {
			t.Errorf("FK column: got %q, want %q", fks[0].Column, "customer_id")
		}
		if fks[0].ReferencedTable != "dc_customers" {
			t.Errorf("FK referenced table: got %q, want %q", fks[0].ReferencedTable, "dc_customers")
		}
		if fks[0].ReferencedColumn != "id" {
			t.Errorf("FK referenced column: got %q, want %q", fks[0].ReferencedColumn, "id")
		}
	})

	t.Run("IntrospectSchema", func(t *testing.T) {
		introspector, ok := client.(db.Introspector)
		if !ok {
			t.Fatal("client does not implement Introspector")
		}
		schemas, err := introspector.IntrospectSchema(ctx)
		if err != nil {
			t.Fatalf("IntrospectSchema: %v", err)
		}
		entries, err := client.ListTables(ctx)
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		schemasByName := make(map[string]db.TableSchema, len(schemas))
		for _, s := range schemas {
			if strings.HasPrefix(s.Name, conformanceTablePrefix) {
				schemasByName[s.Name] = s
			}
		}
		entriesByName := make(map[string]db.TableEntry, len(entries))
		for _, e := range entries {
			if strings.HasPrefix(e.Name, conformanceTablePrefix) {
				entriesByName[e.Name] = e
			}
		}
		if len(schemasByName) != len(entriesByName) {
			t.Fatalf("introspected %d fixtures, listed %d", len(schemasByName), len(entriesByName))
		}
		for name, e := range entriesByName {
			s, ok := schemasByName[name]
			if !ok {
				t.Errorf("%s listed but not introspected", name)
				continue
			}
			if s.Kind != e.Kind {
				t.Errorf("%s kind: got %s, want %s", name, s.Kind, e.Kind)
			}

			cols, err := client.Describe(ctx, name)
			if err != nil {
				t.Fatalf("Describe(%s): %v", name, err)
			}
			if !slices.Equal(s.Columns, cols) {
				t.Errorf("%s columns: got %+v, want %+v", name, s.Columns, cols)
			}

			fks, err := client.ForeignKeys(ctx, name)
			if err != nil {
				t.Fatalf("ForeignKeys(%s): %v", name, err)
			}
			if !slices.Equal(s.ForeignKeys, fks) {
				t.Errorf("%s foreign keys: got %+v, want %+v", name, s.ForeignKeys, fks)
			}

			if e.Kind == db.KindView {
				if len(s.Indexes) != 0 {
					t.Errorf("%s is a view but has %d indexes", name, len(s.Indexes))
				}
				continue
			}

			idxs, err := client.Indexes(ctx, name)
			if err != nil {
				t.Fatalf("Indexes(%s): %v", name, err)
			}
			if !sameIndexes(s.Indexes, idxs) {
				t.Errorf("%s indexes: got %+v, want %+v", name, s.Indexes, idxs)
			}
		}
	})

	t.Run("PrimaryKeyColumns", func(t *testing.T) {
		for table, want := range map[string][]string{
			"dc_customers": {"id"},
			"dc_pair":      {"a", "b"},
		} {
			got, err := client.PrimaryKeyColumns(ctx, table)
			if err != nil {
				t.Fatalf("PrimaryKeyColumns(%s): %v", table, err)
			}
			if !slices.Equal(got, want) {
				t.Errorf("PrimaryKeyColumns(%s) = %v, want %v", table, got, want)
			}
		}
	})

	t.Run("ServerInfo", func(t *testing.T) {
		provider, ok := client.(db.ServerInfoProvider)
		if !ok {
			t.Fatal("client does not implement ServerInfoProvider")
		}
		info, err := provider.ServerInfo(ctx)
		if err != nil {
			t.Fatalf("ServerInfo: %v", err)
		}
		if info.Version == "" {
			t.Error("ServerInfo Version is empty")
		}
		if info.Database == "" {
			t.Error("ServerInfo Database is empty")
		}
	})

	// LoadTable lives here rather than in the schema package so every driver's
	// assertion runs against this suite's fixture. A separate fixture in that
	// package would create and drop tables in the shared test database while
	// this suite enumerates it.
	t.Run("LoadTable", func(t *testing.T) {
		customers, err := schema.LoadTable(ctx, client, "dc_customers")
		if err != nil {
			t.Fatalf("LoadTable(dc_customers): %v", err)
		}
		if customers.Kind != db.KindTable || len(customers.Columns) != 3 {
			t.Errorf("dc_customers = %+v", customers.Table)
		}
		if !slices.Equal(customers.PrimaryKey, []string{"id"}) {
			t.Errorf("dc_customers primary key = %v, want [id]", customers.PrimaryKey)
		}
		foundIndex := false
		for _, idx := range customers.Indexes {
			if idx.Name == "dc_customers_email_idx" && idx.Unique && slices.Equal(idx.Columns, []string{"email"}) {
				foundIndex = true
			}
		}
		if !foundIndex {
			t.Errorf("dc_customers_email_idx missing from %+v", customers.Indexes)
		}

		orders, err := schema.LoadTable(ctx, client, "dc_orders")
		if err != nil {
			t.Fatalf("LoadTable(dc_orders): %v", err)
		}
		wantFK := db.ForeignKey{Column: "customer_id", ReferencedTable: "dc_customers", ReferencedColumn: "id"}
		if len(orders.ForeignKeys) != 1 || orders.ForeignKeys[0] != wantFK {
			t.Errorf("dc_orders foreign keys = %+v, want [%+v]", orders.ForeignKeys, wantFK)
		}

		if pair, err := schema.LoadTable(ctx, client, "dc_pair"); err != nil {
			t.Fatalf("LoadTable(dc_pair): %v", err)
		} else if !slices.Equal(pair.PrimaryKey, []string{"a", "b"}) {
			t.Errorf("dc_pair primary key = %v, want [a b]", pair.PrimaryKey)
		}

		if probe, err := schema.LoadTable(ctx, client, "dc_probe"); err != nil {
			t.Fatalf("LoadTable(dc_probe): %v", err)
		} else if len(probe.PrimaryKey) != 0 {
			t.Errorf("dc_probe primary key = %v, want none", probe.PrimaryKey)
		}

		if view, err := schema.LoadTable(ctx, client, "dc_active_customers"); err != nil {
			t.Fatalf("LoadTable(view): %v", err)
		} else if view.Kind != db.KindView || len(view.Indexes) != 0 {
			t.Errorf("view = %+v, want kind view and no indexes", view.Table)
		}

		if _, err := schema.LoadTable(ctx, client, "dc_missing"); err == nil {
			t.Error("LoadTable(dc_missing) succeeded, want an error")
		}
	})

	t.Run("Placeholder", func(t *testing.T) {
		for i, want := range f.placeholders {
			if got := client.Placeholder(i + 1); got != want {
				t.Errorf("Placeholder(%d) = %q, want %q", i+1, got, want)
			}
		}
	})

	t.Run("QueryColumnNames", func(t *testing.T) {
		provider, ok := client.(db.QueryColumnProvider)
		if !ok {
			t.Fatal("client does not implement QueryColumnProvider")
		}
		const query = "SELECT name, email FROM dc_customers"
		names, err := provider.QueryColumnNames(ctx, query)
		if err != nil {
			t.Fatalf("QueryColumnNames: %v", err)
		}
		if !slices.Equal(names, []string{"name", "email"}) {
			t.Errorf("names = %v, want [name email]", names)
		}
		// An empty result still reports the columns, unlike a query that reads rows.
		names, err = provider.QueryColumnNames(ctx, query+" WHERE name = "+client.Placeholder(1), "Nobody")
		if err != nil {
			t.Fatalf("QueryColumnNames empty: %v", err)
		}
		if !slices.Equal(names, []string{"name", "email"}) {
			t.Errorf("names on empty result = %v, want [name email]", names)
		}
	})

	t.Run("Query", func(t *testing.T) {
		rows, err := client.Query(ctx, "SELECT name, email FROM dc_customers WHERE name = "+client.Placeholder(1), "Alice")
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("expected 1 row, got %d", len(rows))
		}
		if got := valueString(rows[0]["name"]); got != "Alice" {
			t.Errorf("name: got %v, want Alice", rows[0]["name"])
		}
		if rows[0]["email"] != nil {
			t.Errorf("email: got %v, want nil", rows[0]["email"])
		}
	})

	t.Run("Query_Empty", func(t *testing.T) {
		rows, err := client.Query(ctx, "SELECT name FROM dc_customers WHERE name = "+client.Placeholder(1), "Nobody")
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if len(rows) != 0 {
			t.Errorf("expected no rows, got %d", len(rows))
		}
	})

	t.Run("Query_Types", func(t *testing.T) {
		rows, err := client.Query(ctx, "SELECT i, f, s, b, n, t FROM dc_probe")
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("expected 1 row, got %d", len(rows))
		}
		row := rows[0]
		if got, ok := row["i"].(int64); !ok || got != 7 {
			t.Errorf("i: got %T %v, want int64 7", row["i"], row["i"])
		}
		if got, ok := row["f"].(float64); !ok || got != 1.5 {
			t.Errorf("f: got %T %v, want float64 1.5", row["f"], row["f"])
		}
		if got := valueString(row["s"]); got != "hello" {
			t.Errorf("s: got %T %v, want hello", row["s"], row["s"])
		}
		if got, ok := row["b"].([]byte); !ok || string(got) != "bytes" {
			t.Errorf("b: got %T %v, want []byte bytes", row["b"], row["b"])
		}
		if row["n"] != nil {
			t.Errorf("n: got %v, want nil", row["n"])
		}
		if _, ok := row["t"].(time.Time); !ok {
			t.Errorf("t: got %T %v, want time.Time", row["t"], row["t"])
		}
	})
}

// Postgres returns string for text; MySQL returns []byte for VARCHAR and TEXT.
func valueString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(v)
	}
}

// sameIndexes compares index metadata, ignoring nil versus empty slices.
func sameIndexes(a, b []db.Index) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Unique != b[i].Unique || !slices.Equal(a[i].Columns, b[i].Columns) {
			return false
		}
	}
	return true
}
