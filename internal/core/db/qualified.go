package db

import "strings"

// SplitQualifiedTable splits a table name of the form "schema.table" on its
// single dot. A name without exactly one dot, or with an empty segment, is
// returned as a bare table name with qualified false.
func SplitQualifiedTable(name string) (schema string, table string, qualified bool) {
	if strings.Count(name, ".") != 1 {
		return "", name, false
	}
	schema, table, _ = strings.Cut(name, ".")
	if schema == "" || table == "" {
		return "", name, false
	}
	return schema, table, true
}

// JoinQualifiedTable forms the "schema.table" name for a table in a schema.
// An empty schema returns the bare table name.
func JoinQualifiedTable(schema string, table string) string {
	if schema == "" {
		return table
	}
	return schema + "." + table
}
