package db_test

import (
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestSplitQualifiedTable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		schema    string
		table     string
		qualified bool
	}{
		{name: "orders", table: "orders"},
		{name: "datacow_sample.users", schema: "datacow_sample", table: "users", qualified: true},
		{name: "dc_srvtest.dc_widgets", schema: "dc_srvtest", table: "dc_widgets", qualified: true},
		{name: "", table: ""},
		{name: ".users", table: ".users"},
		{name: "datacow_sample.", table: "datacow_sample."},
		{name: "a.b.c", table: "a.b.c"},
		{name: ".", table: "."},
	} {
		schema, table, qualified := db.SplitQualifiedTable(tc.name)
		if schema != tc.schema || table != tc.table || qualified != tc.qualified {
			t.Errorf("SplitQualifiedTable(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.name, schema, table, qualified, tc.schema, tc.table, tc.qualified)
		}
	}
}

func TestJoinQualifiedTable(t *testing.T) {
	for _, tc := range []struct {
		schema string
		table  string
		want   string
	}{
		{schema: "datacow_sample", table: "users", want: "datacow_sample.users"},
		{schema: "", table: "users", want: "users"},
		{schema: "public", table: "orders", want: "public.orders"},
	} {
		if got := db.JoinQualifiedTable(tc.schema, tc.table); got != tc.want {
			t.Errorf("JoinQualifiedTable(%q, %q) = %q, want %q", tc.schema, tc.table, got, tc.want)
		}
	}
}
