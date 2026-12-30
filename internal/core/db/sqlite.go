package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var (
	_ Client              = (*sqliteClient)(nil)
	_ Introspector        = (*sqliteClient)(nil)
	_ TableSizesProvider  = (*sqliteClient)(nil)
	_ QueryColumnProvider = (*sqliteClient)(nil)
	_ RowStreamer         = (*sqliteClient)(nil)
	_ ServerInfoProvider  = (*sqliteClient)(nil)
)

// ErrSQLiteMemory rejects in-memory databases. The driver opens one database
// per pooled connection, and the executor runs COUNT and data queries
// concurrently, so an in-memory database would silently answer from two
// different databases. A file path has no such split.
var ErrSQLiteMemory = errors.New("sqlite: in-memory databases are not supported; use a file path")

// sqlitePragmas returns the DSN pragmas, which the driver applies to every
// pooled connection. A PRAGMA executed once after opening would only reach the
// first connection.
func sqlitePragmas(readOnly bool) string {
	if readOnly {
		return "_pragma=query_only(1)&_pragma=busy_timeout(5000)"
	}
	return "_pragma=busy_timeout(5000)"
}

type sqliteClient struct {
	db *sql.DB
}

func newSQLiteClient(raw string, readOnly bool) (Client, error) {
	dsn, err := sqliteDSN(raw, readOnly)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	return &sqliteClient{db: db}, nil
}

func sqliteDSN(raw string, readOnly bool) (string, error) {
	spec := raw
	native := strings.HasPrefix(spec, "file:")
	if !native {
		spec = strings.TrimPrefix(spec, "sqlite:")
		spec = strings.TrimPrefix(spec, "//")
		native = strings.HasPrefix(spec, "file:")
	}
	if spec == "" {
		return "", errors.New("sqlite: empty path")
	}

	if native {
		if isSQLiteMemoryURI(spec) {
			return "", ErrSQLiteMemory
		}
		path, err := sqliteURIPath(spec)
		if err != nil {
			return "", fmt.Errorf("sqlite: %w", err)
		}
		if !strings.Contains(spec, "mode=rwc") {
			if err := statSQLiteFile(path); err != nil {
				return "", err
			}
		}
		sep := "?"
		if strings.Contains(spec, "?") {
			sep = "&"
		}
		return spec + sep + sqlitePragmas(readOnly), nil
	}

	if spec == ":memory:" {
		return "", ErrSQLiteMemory
	}
	if err := statSQLiteFile(spec); err != nil {
		return "", err
	}
	return sqliteFileURI(spec) + "?" + sqlitePragmas(readOnly), nil
}

// sqliteFileURI builds a file: URI without turning a relative path into a host.
func sqliteFileURI(path string) string {
	p := filepath.ToSlash(path)
	if len(p) >= 2 && p[1] == ':' {
		p = "/" + p // Windows drive letter
	}
	escaped := (&url.URL{Path: p}).EscapedPath()
	if strings.HasPrefix(p, "/") {
		return "file://" + escaped
	}
	return "file:" + escaped
}

func sqliteURIPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	p := u.Opaque
	if p == "" {
		p = u.Path
	}
	return url.PathUnescape(p)
}

func isSQLiteMemoryURI(uri string) bool {
	if strings.Contains(uri, "mode=memory") {
		return true
	}
	p, err := sqliteURIPath(uri)
	return err == nil && p == ":memory:"
}

func statSQLiteFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("sqlite: no such file: %s", path)
		}
		return fmt.Errorf("sqlite: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("sqlite: not a file: %s", path)
	}
	return nil
}

func (c *sqliteClient) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

// ListTables reads pragma_table_list, which separates real tables from the
// shadow tables FTS5 creates.
func (c *sqliteClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT name, type
		FROM pragma_table_list
		WHERE schema = 'main'
		  AND type IN ('table', 'view', 'virtual')
		  AND name NOT LIKE 'sqlite_%'
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var entries []TableEntry
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return nil, err
		}
		t := KindTable
		if kind == "view" {
			t = KindView
		}
		entries = append(entries, TableEntry{Name: name, Kind: t})
	}
	return entries, rows.Err()
}

// IntrospectSchema returns every table's metadata in four catalog queries: one
// for the table list and one each for columns, foreign keys and indexes.
func (c *sqliteClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
	entries, err := c.ListTables(ctx)
	if err != nil {
		return nil, err
	}
	cols, err := c.introspectColumns(ctx)
	if err != nil {
		return nil, err
	}
	fks, err := c.introspectForeignKeys(ctx)
	if err != nil {
		return nil, err
	}
	idxs, err := c.introspectIndexes(ctx)
	if err != nil {
		return nil, err
	}
	return assembleTables(entries, cols, fks, idxs), nil
}

func (c *sqliteClient) introspectColumns(ctx context.Context) (map[string][]Column, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT m.name AS table_name, p.name AS column_name, p.type AS data_type,
		       p."notnull" AS not_null, p.pk AS pk
		FROM pragma_table_list m
		JOIN pragma_table_info(m.name) p
		WHERE m.schema = 'main'
		  AND m.type IN ('table', 'view', 'virtual')
		  AND m.name NOT LIKE 'sqlite_%'
		ORDER BY m.name, p.cid
	`)
	if err != nil {
		return nil, fmt.Errorf("introspect columns: %w", err)
	}
	defer func() { _ = rows.Close() }()

	cols := map[string][]Column{}
	for rows.Next() {
		var table string
		var col Column
		var notNull, pk int
		if err := rows.Scan(&table, &col.Name, &col.Type, &notNull, &pk); err != nil {
			return nil, err
		}
		// A rowid alias reports notnull=0 but a primary key is never NULL.
		col.Nullable = notNull == 0 && pk == 0
		cols[table] = append(cols[table], col)
	}
	return cols, rows.Err()
}

func (c *sqliteClient) introspectForeignKeys(ctx context.Context) (map[string][]ForeignKey, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT m.name AS table_name, f."from" AS from_col,
		       f."table" AS ref_table, f."to" AS ref_col
		FROM pragma_table_list m
		JOIN pragma_foreign_key_list(m.name) f
		WHERE m.schema = 'main'
		  AND m.type IN ('table', 'view', 'virtual')
		  AND m.name NOT LIKE 'sqlite_%'
		ORDER BY m.name, f.id, f.seq
	`)
	if err != nil {
		return nil, fmt.Errorf("introspect foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()

	fks := map[string][]ForeignKey{}
	for rows.Next() {
		var table string
		var fk ForeignKey
		if err := rows.Scan(&table, &fk.Column, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fks[table] = append(fks[table], fk)
	}
	return fks, rows.Err()
}

func (c *sqliteClient) introspectIndexes(ctx context.Context) (map[string][]Index, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT m.name AS table_name, il.name AS index_name,
		       il."unique" AS is_unique, ii.name AS column_name, il.partial AS is_partial
		FROM pragma_table_list m
		JOIN pragma_index_list(m.name) il
		JOIN pragma_index_info(il.name) ii
		WHERE m.schema = 'main'
		  AND m.type IN ('table', 'virtual')
		  AND m.name NOT LIKE 'sqlite_%'
		ORDER BY m.name, il.name, ii.seqno
	`)
	if err != nil {
		return nil, fmt.Errorf("introspect indexes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	b := &indexBuilder{}
	for rows.Next() {
		var table, name string
		var unique bool
		// An expression index reports a NULL column name.
		var column sql.NullString
		var isPartial bool
		if err := rows.Scan(&table, &name, &unique, &column, &isPartial); err != nil {
			return nil, err
		}
		partial := isPartial
		b.addDetail(table, Index{Name: name, Unique: unique, Partial: &partial}, column.String)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return b.byTable(), nil
}

func (c *sqliteClient) Describe(ctx context.Context, table string) ([]Column, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT name, type, "notnull", pk
		FROM pragma_table_info(?)
		ORDER BY cid
	`, table)
	if err != nil {
		return nil, fmt.Errorf("describe %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var columns []Column
	for rows.Next() {
		var col Column
		var notNull, pk int
		if err := rows.Scan(&col.Name, &col.Type, &notNull, &pk); err != nil {
			return nil, err
		}
		// A rowid alias reports notnull=0 but a primary key is never NULL.
		col.Nullable = notNull == 0 && pk == 0
		columns = append(columns, col)
	}
	return columns, rows.Err()
}

func (c *sqliteClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT "from", "table", "to"
		FROM pragma_foreign_key_list(?)
		ORDER BY id, seq
	`, table)
	if err != nil {
		return nil, fmt.Errorf("foreign keys %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var fks []ForeignKey
	for rows.Next() {
		var fk ForeignKey
		if err := rows.Scan(&fk.Column, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fks = append(fks, fk)
	}
	return fks, rows.Err()
}

func (c *sqliteClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT name, "unique", partial
		FROM pragma_index_list(?)
		ORDER BY name
	`, table)
	if err != nil {
		return nil, fmt.Errorf("indexes %s: %w", table, err)
	}

	type partial struct {
		name      string
		unique    bool
		isPartial bool
	}
	var parts []partial
	for rows.Next() {
		var p partial
		if err := rows.Scan(&p.name, &p.unique, &p.isPartial); err != nil {
			_ = rows.Close()
			return nil, err
		}
		parts = append(parts, p)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}

	out := make([]Index, 0, len(parts))
	for _, p := range parts {
		cols, err := c.indexColumns(ctx, p.name)
		if err != nil {
			return nil, err
		}
		isPartial := p.isPartial
		out = append(out, Index{Name: p.name, Columns: cols, Unique: p.unique, Partial: &isPartial})
	}
	return out, nil
}

func (c *sqliteClient) indexColumns(ctx context.Context, name string) ([]string, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT name
		FROM pragma_index_info(?)
		ORDER BY seqno
	`, name)
	if err != nil {
		return nil, fmt.Errorf("index columns %s: %w", name, err)
	}
	defer func() { _ = rows.Close() }()

	var cols []string
	for rows.Next() {
		// An expression index reports a NULL column name.
		var col sql.NullString
		if err := rows.Scan(&col); err != nil {
			return nil, err
		}
		if col.Valid {
			cols = append(cols, col.String)
		}
	}
	return cols, rows.Err()
}

// PrimaryKeyColumns reads pragma_table_info because INTEGER PRIMARY KEY has no
// index row to inspect.
func (c *sqliteClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT name
		FROM pragma_table_info(?)
		WHERE pk > 0
		ORDER BY pk
	`, table)
	if err != nil {
		return nil, fmt.Errorf("primary key %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var cols []string
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return nil, err
		}
		cols = append(cols, col)
	}
	return cols, rows.Err()
}

func (c *sqliteClient) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	stream, err := c.QueryStream(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	return collectStream(stream)
}

func (c *sqliteClient) QueryStream(ctx context.Context, query string, args ...any) (RowStream, error) {
	rows, err := queryContext(ctx, c.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	return newSQLRowStream(rows)
}

func (c *sqliteClient) QueryColumnNames(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := queryContext(ctx, c.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query columns: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return rows.Columns()
}

// TableSizes sums dbstat page sizes per table, including index pages: an
// index page row in dbstat carries the index name, so the objects relation
// maps every index name from pragma_index_list to its table. Views are
// absent: their size is unknown. Keys match ListTables exactly.
func (c *sqliteClient) TableSizes(ctx context.Context) (map[string]int64, error) {
	rows, err := queryContext(ctx, c.db, `
		WITH objects AS (
			SELECT m.name AS table_name, m.name AS object_name
			FROM pragma_table_list m
			WHERE m.schema = 'main'
			  AND m.type IN ('table', 'virtual')
			  AND m.name NOT LIKE 'sqlite_%'
			UNION ALL
			SELECT m.name, il.name
			FROM pragma_table_list m
			JOIN pragma_index_list(m.name) il
			WHERE m.schema = 'main'
			  AND m.type IN ('table', 'virtual')
			  AND m.name NOT LIKE 'sqlite_%'
		)
		SELECT o.table_name, COALESCE(SUM(d.pgsize), 0)
		FROM objects o
		LEFT JOIN dbstat d ON d.name = o.object_name
		GROUP BY o.table_name
		ORDER BY o.table_name
	`)
	if err != nil {
		return nil, fmt.Errorf("table sizes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	sizes := make(map[string]int64)
	for rows.Next() {
		var name string
		var size int64
		if err := rows.Scan(&name, &size); err != nil {
			return nil, fmt.Errorf("table sizes: %w", err)
		}
		sizes[name] = size
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("table sizes: %w", err)
	}
	return sizes, nil
}

func (c *sqliteClient) Placeholder(_ int) string { return "?" }

func (c *sqliteClient) Dialect() Dialect { return DialectSQLite }

func (c *sqliteClient) Close() error {
	return c.db.Close()
}

// ServerInfo reads the database file and the compiled-in defaults with
// read-form pragmas only. Every query is a static string, so nothing here
// can change pragma state on the read-only connection.
func (c *sqliteClient) ServerInfo(ctx context.Context) (ServerInfo, error) {
	info := ServerInfo{Variant: "SQLite"}

	version, err := sqliteScalarPragma(ctx, c.db, `SELECT sqlite_version()`)
	if err != nil {
		return ServerInfo{}, fmt.Errorf("server info version: %w", err)
	}
	info.Version = version

	file, err := sqliteScalarPragma(ctx, c.db, `
		SELECT file FROM pragma_database_list WHERE name = 'main'
	`)
	if err != nil {
		return ServerInfo{}, fmt.Errorf("server info database: %w", err)
	}
	info.Database = file

	encoding, err := sqliteScalarPragma(ctx, c.db, `PRAGMA encoding`)
	if err != nil {
		return ServerInfo{}, fmt.Errorf("server info encoding: %w", err)
	}
	info.Encoding = encoding

	var settings []ServerSetting
	settingsOK := true
	compileRows, err := queryContext(ctx, c.db, `SELECT compile_options FROM pragma_compile_options`)
	if err != nil {
		settingsOK = false
	} else {
		defer func() { _ = compileRows.Close() }()
		for compileRows.Next() {
			var option string
			if err := compileRows.Scan(&option); err != nil {
				settingsOK = false
				break
			}
			settings = append(settings, ServerSetting{Name: option, Scope: SettingScopeCompile})
		}
		if settingsOK && compileRows.Err() != nil {
			settingsOK = false
		}
		_ = compileRows.Close()
	}

	if settingsOK {
		settings = append(settings, ServerSetting{Name: "encoding", Value: encoding, Scope: SettingScopeDatabase})
		for _, pragma := range []struct {
			name  string
			query sqliteReadQuery
		}{
			{name: "page_size", query: `PRAGMA page_size`},
			{name: "page_count", query: `PRAGMA page_count`},
			{name: "journal_mode", query: `PRAGMA journal_mode`},
			{name: "user_version", query: `PRAGMA user_version`},
			{name: "application_id", query: `PRAGMA application_id`},
		} {
			value, err := sqliteScalarPragma(ctx, c.db, pragma.query)
			if err != nil {
				settingsOK = false
				break
			}
			settings = append(settings, ServerSetting{Name: pragma.name, Value: value, Scope: SettingScopeDatabase})
		}
	}
	if settingsOK {
		sortServerSettings(settings)
		info.Settings = settings
	}

	moduleRows, err := queryContext(ctx, c.db, `SELECT name FROM pragma_module_list WHERE name NOT LIKE 'pragma_%'`)
	if err == nil {
		defer func() { _ = moduleRows.Close() }()
		var extensions []ServerExtension
		failed := false
		for moduleRows.Next() {
			var name string
			if err := moduleRows.Scan(&name); err != nil {
				failed = true
				break
			}
			extensions = append(extensions, ServerExtension{Name: name})
		}
		if !failed && moduleRows.Err() != nil {
			failed = true
		}
		_ = moduleRows.Close()
		if !failed {
			sortServerExtensions(extensions)
			info.Extensions = extensions
		}
	}
	return info, nil
}

type sqliteReadQuery string

func sqliteScalarPragma(ctx context.Context, db *sql.DB, query sqliteReadQuery) (string, error) {
	rows, err := queryContext(ctx, db, string(query))
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return "", rows.Err()
	}
	var value any
	if err := rows.Scan(&value); err != nil {
		return "", err
	}
	return serverSettingValue(value), nil
}
