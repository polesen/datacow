package db

// assembleTables returns one TableSchema per entry, in entry order. Views carry
// no indexes, matching what the per-table methods produce.
func assembleTables(entries []TableEntry, cols map[string][]Column, fks map[string][]ForeignKey, idxs map[string][]Index) []TableSchema {
	tables := make([]TableSchema, 0, len(entries))
	for _, e := range entries {
		t := TableSchema{
			Name:        e.Name,
			Kind:        e.Kind,
			Columns:     cols[e.Name],
			ForeignKeys: fks[e.Name],
		}
		if e.Kind != KindView {
			t.Indexes = idxs[e.Name]
		}
		tables = append(tables, t)
	}
	return tables
}

// indexBuilder groups bulk index rows into Index values in row order, so the
// result keeps the per-table Indexes ordering: by name, then column order.
// A row without a column name still registers the index; that happens for
// expression indexes, whose column name SQLite reports as NULL.
type indexBuilder struct {
	parts map[indexKey]*indexPart
	order []indexKey
}

type indexKey struct {
	table string
	name  string
}

type indexPart struct {
	unique     bool
	cols       []string
	typ        string
	visible    *bool
	expression string
	partial    *bool
	predicate  string
}

func (b *indexBuilder) add(table, name string, unique bool, column string) {
	b.addDetail(table, Index{Name: name, Unique: unique}, column)
}

func (b *indexBuilder) addDetail(table string, idx Index, column string) {
	if b.parts == nil {
		b.parts = map[indexKey]*indexPart{}
	}
	k := indexKey{table: table, name: idx.Name}
	p, ok := b.parts[k]
	if !ok {
		p = &indexPart{unique: idx.Unique, typ: idx.Type, visible: idx.Visible, expression: idx.Expression, partial: idx.Partial, predicate: idx.Predicate}
		b.parts[k] = p
		b.order = append(b.order, k)
	}
	if column != "" {
		p.cols = append(p.cols, column)
	}
}

// byTable returns the indexes grouped by table, in the order the rows arrived.
func (b *indexBuilder) byTable() map[string][]Index {
	out := map[string][]Index{}
	for _, k := range b.order {
		p := b.parts[k]
		out[k.table] = append(out[k.table], Index{Name: k.name, Columns: p.cols, Unique: p.unique, Type: p.typ, Visible: p.visible, Expression: p.expression, Partial: p.partial, Predicate: p.predicate})
	}
	return out
}
