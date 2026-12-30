package schema

import (
	"context"
	"errors"
	"fmt"

	"github.com/polesen/datacow/internal/core/db"
)

// InboundFK describes an FK that points at this table from elsewhere.
type InboundFK struct {
	FromTable  string // referencing table
	FromColumn string // column in the referencing table that holds the FK
	ToColumn   string // the column in *this* table that is being referenced
}

// Table holds the complete schema for a single table or view.
type Table struct {
	Name         string
	Kind         db.TableKind
	Columns      []db.Column
	ForeignKeys  []db.ForeignKey
	ReferencedBy []InboundFK
	Indexes      []db.Index
}

// TableDetail is one table's catalog metadata plus its primary key, in key
// order. PrimaryKey is nil when the table has no primary key. Detail holds
// static per-table facts (engine, partitioning, ...) when the client
// implements db.TableDetailProvider; it is the zero value otherwise and for views.
type TableDetail struct {
	Table
	PrimaryKey []string
	Detail     db.TableDetailInfo
}

// LoadTable returns the schema for one table through the per-table catalog
// methods, without reading every other table. The isolation is deliberate: a
// driver can report a database as healthy while an unrelated object is broken
// (SQLite keeps a view whose base table was dropped), and the bulk catalog read
// that Load uses joins over every table, so it would fail on that sibling.
// ListTables validates the name, then Describe, ForeignKeys, Indexes for a
// non-view, and PrimaryKeyColumns answer for it alone, plus TableDetail for a
// non-view when the client implements db.TableDetailProvider. Those calls are
// the price of isolation; Load keeps the bulk path for the whole database.
func LoadTable(ctx context.Context, client db.Client, name string) (TableDetail, error) {
	entries, err := client.ListTables(ctx)
	if err != nil {
		return TableDetail{}, err
	}
	for _, e := range entries {
		if e.Name != name {
			continue
		}
		cols, err := client.Describe(ctx, name)
		if err != nil {
			return TableDetail{}, err
		}
		fks, err := client.ForeignKeys(ctx, name)
		if err != nil {
			return TableDetail{}, err
		}
		var indexes []db.Index
		if e.Kind != db.KindView {
			if indexes, err = client.Indexes(ctx, name); err != nil {
				return TableDetail{}, err
			}
		}
		pk, err := client.PrimaryKeyColumns(ctx, name)
		if err != nil {
			return TableDetail{}, err
		}
		var detail db.TableDetailInfo
		if e.Kind != db.KindView {
			if provider, ok := client.(db.TableDetailProvider); ok {
				detail, err = provider.TableDetail(ctx, name)
				if errors.Is(err, db.ErrTableDetailUnsupported) {
					// A wrapper claims the provider even when the driver it
					// wraps has no table detail; that means absent, not failure.
					detail = db.TableDetailInfo{}
					err = nil
				}
				if err != nil {
					return TableDetail{}, err
				}
			}
		}
		return TableDetail{
			Table:      Table{Name: e.Name, Kind: e.Kind, Columns: cols, ForeignKeys: fks, Indexes: indexes},
			PrimaryKey: pk,
			Detail:     detail,
		}, nil
	}
	return TableDetail{}, fmt.Errorf("table %q not found in the catalog", name)
}

// Load returns schema information for every table in the database. A client
// that implements db.Introspector answers in a fixed number of catalog queries;
// otherwise Load falls back to the per-table methods.
func Load(ctx context.Context, client db.Client) ([]Table, error) {
	if introspector, ok := client.(db.Introspector); ok {
		schemas, err := introspector.IntrospectSchema(ctx)
		if err != nil {
			return nil, err
		}
		tables := make([]Table, 0, len(schemas))
		for _, s := range schemas {
			tables = append(tables, Table{
				Name:        s.Name,
				Kind:        s.Kind,
				Columns:     s.Columns,
				ForeignKeys: s.ForeignKeys,
				Indexes:     s.Indexes,
			})
		}
		return withReferencedBy(tables), nil
	}

	entries, err := client.ListTables(ctx)
	if err != nil {
		return nil, err
	}

	tables := make([]Table, 0, len(entries))
	for _, e := range entries {
		cols, err := client.Describe(ctx, e.Name)
		if err != nil {
			return nil, err
		}
		fks, err := client.ForeignKeys(ctx, e.Name)
		if err != nil {
			return nil, err
		}
		var indexes []db.Index
		if e.Kind != db.KindView {
			idxs, err := client.Indexes(ctx, e.Name)
			if err != nil {
				return nil, err
			}
			indexes = idxs
		}
		tables = append(tables, Table{
			Name:        e.Name,
			Kind:        e.Kind,
			Columns:     cols,
			ForeignKeys: fks,
			Indexes:     indexes,
		})
	}

	return withReferencedBy(tables), nil
}

// withReferencedBy fills ReferencedBy from every table's outgoing FKs.
func withReferencedBy(tables []Table) []Table {
	refByMap := make(map[string][]InboundFK, len(tables))
	for _, t := range tables {
		for _, fk := range t.ForeignKeys {
			refByMap[fk.ReferencedTable] = append(refByMap[fk.ReferencedTable], InboundFK{
				FromTable:  t.Name,
				FromColumn: fk.Column,
				ToColumn:   fk.ReferencedColumn,
			})
		}
	}
	for i := range tables {
		tables[i].ReferencedBy = refByMap[tables[i].Name]
	}
	return tables
}
