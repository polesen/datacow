package db

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

var (
	_ Client              = (*postgresClient)(nil)
	_ Introspector        = (*postgresClient)(nil)
	_ StatsProvider       = (*postgresClient)(nil)
	_ TableSizesProvider  = (*postgresClient)(nil)
	_ QueryColumnProvider = (*postgresClient)(nil)
	_ RowStreamer         = (*postgresClient)(nil)
	_ ServerInfoProvider  = (*postgresClient)(nil)
)

type postgresClient struct {
	db *sql.DB
}

func newPostgresClient(dsn string, params connectParams) (Client, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres DSN: %w", err)
	}
	if params.cred.user != nil && cfg.User == "" {
		cfg.User = *params.cred.user
	}
	if params.cred.password != nil {
		cfg.Password = *params.cred.password
	}
	// An absent database name would otherwise fall back to a database named
	// after the user at connect time; server-only URLs land on postgres.
	if cfg.Database == "" {
		cfg.Database = "postgres"
	}
	if params.tls != nil {
		if err := applyTLS(cfg, params.tls); err != nil {
			return nil, err
		}
	}
	var opts []stdlib.OptionOpenDB
	if params.readOnly {
		// Run after the startup packet so a DSN option or PGOPTIONS value
		// cannot turn the session writable again. Every pooled connection is
		// guarded before database/sql hands it to a caller.
		opts = append(opts, stdlib.OptionAfterConnect(func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET default_transaction_read_only = on")
			return err
		}))
	}
	return &postgresClient{db: stdlib.OpenDB(*cfg, opts...)}, nil
}

func pgTableKey(schema string, table string) string {
	if schema == "public" {
		return table
	}
	return JoinQualifiedTable(schema, table)
}

func pgReferencedName(refSchema string, refTable string) string {
	if refSchema == "public" || refSchema == "" {
		return refTable
	}
	return JoinQualifiedTable(refSchema, refTable)
}

func pgSplitTable(table string) (schema string, tbl string) {
	schema, tbl, qualified := SplitQualifiedTable(table)
	if !qualified {
		return "public", table
	}
	return schema, tbl
}

func (c *postgresClient) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

// applyTLS makes the tls block authoritative. pgx stores both the sslmode
// downgrade entries and any additional hosts in Fallbacks, so rebuild one entry
// per host carrying our TLS config instead of dropping failover with them.
func applyTLS(cfg *pgx.ConnConfig, t *TLSConfig) error {
	primary, err := t.build(cfg.Host)
	if err != nil {
		return err
	}

	type hostPort struct {
		host string
		port uint16
	}
	seen := map[hostPort]bool{{host: cfg.Host, port: cfg.Port}: true}
	var hosts []hostPort
	for _, fb := range cfg.Fallbacks {
		hp := hostPort{host: fb.Host, port: fb.Port}
		if seen[hp] {
			continue
		}
		seen[hp] = true
		hosts = append(hosts, hp)
	}

	cfg.TLSConfig = primary
	cfg.Fallbacks = nil
	for _, hp := range hosts {
		tlsConfig, err := t.build(hp.host)
		if err != nil {
			return err
		}
		cfg.Fallbacks = append(cfg.Fallbacks, &pgconn.FallbackConfig{
			Host:      hp.host,
			Port:      hp.port,
			TLSConfig: tlsConfig,
		})
	}
	return nil
}

func (c *postgresClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT table_schema, table_name, table_type
		FROM information_schema.tables
		WHERE table_schema <> 'information_schema'
		  AND table_schema NOT LIKE 'pg_%'
		  AND table_type IN ('BASE TABLE', 'VIEW')
		ORDER BY table_schema, table_name
	`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var entries []TableEntry
	for rows.Next() {
		var schema, name, tableType string
		if err := rows.Scan(&schema, &name, &tableType); err != nil {
			return nil, err
		}
		kind := KindTable
		if tableType == "VIEW" {
			kind = KindView
		}
		entries = append(entries, TableEntry{Name: pgTableKey(schema, name), Kind: kind})
	}
	return entries, rows.Err()
}

// IntrospectSchema returns every table's metadata in four catalog queries: one
// for the table list and one each for columns, foreign keys and indexes. The
// results match the per-table methods without their per-table round trips; the
// FK query uses pg_constraint because the information_schema form is far
// slower at scale.
func (c *postgresClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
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

func (c *postgresClient) introspectColumns(ctx context.Context) (map[string][]Column, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT table_schema, table_name, column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema <> 'information_schema'
		  AND table_schema NOT LIKE 'pg_%'
		ORDER BY table_schema, table_name, ordinal_position
	`)
	if err != nil {
		return nil, fmt.Errorf("introspect columns: %w", err)
	}
	defer func() { _ = rows.Close() }()

	cols := map[string][]Column{}
	for rows.Next() {
		var schema, table string
		var col Column
		var isNullable string
		if err := rows.Scan(&schema, &table, &col.Name, &col.Type, &isNullable); err != nil {
			return nil, err
		}
		col.Nullable = isNullable == "YES"
		key := pgTableKey(schema, table)
		cols[key] = append(cols[key], col)
	}
	return cols, rows.Err()
}

func (c *postgresClient) introspectForeignKeys(ctx context.Context) (map[string][]ForeignKey, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT n.nspname AS table_schema, rel.relname AS table_name, a.attname AS column_name,
		       rn.nspname AS ref_schema, ref.relname AS ref_table, ra.attname AS ref_col
		FROM pg_constraint con
		JOIN pg_class rel ON rel.oid = con.conrelid
		JOIN pg_namespace n ON n.oid = rel.relnamespace
		JOIN pg_class ref ON ref.oid = con.confrelid
		JOIN pg_namespace rn ON rn.oid = ref.relnamespace
		JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN LATERAL unnest(con.confkey) WITH ORDINALITY AS rk(attnum, ord) ON rk.ord = k.ord
		JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.attnum
		JOIN pg_attribute ra ON ra.attrelid = con.confrelid AND ra.attnum = rk.attnum
		WHERE con.contype = 'f'
		  AND n.nspname <> 'information_schema'
		  AND n.nspname NOT LIKE 'pg_%'
		ORDER BY n.nspname, rel.relname, a.attname
	`)
	if err != nil {
		return nil, fmt.Errorf("introspect foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()

	fks := map[string][]ForeignKey{}
	for rows.Next() {
		var schema, table, refSchema string
		var fk ForeignKey
		if err := rows.Scan(&schema, &table, &fk.Column, &refSchema, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fk.ReferencedTable = pgReferencedName(refSchema, fk.ReferencedTable)
		key := pgTableKey(schema, table)
		fks[key] = append(fks[key], fk)
	}
	return fks, rows.Err()
}

func (c *postgresClient) introspectIndexes(ctx context.Context) (map[string][]Index, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT n.nspname AS table_schema, t.relname AS table_name, i.relname AS index_name,
		       ix.indisunique AS is_unique, a.attname AS column_name
		FROM pg_class t
		JOIN pg_namespace n ON n.oid = t.relnamespace
		JOIN pg_index ix ON ix.indrelid = t.oid
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(ix.indkey)
		WHERE n.nspname <> 'information_schema'
		  AND n.nspname NOT LIKE 'pg_%'
		ORDER BY n.nspname, t.relname, i.relname, array_position(ix.indkey, a.attnum)
	`)
	if err != nil {
		return nil, fmt.Errorf("introspect indexes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	b := &indexBuilder{}
	for rows.Next() {
		var schema, table, name, column string
		var unique bool
		if err := rows.Scan(&schema, &table, &name, &unique, &column); err != nil {
			return nil, err
		}
		b.add(pgTableKey(schema, table), name, unique, column)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return b.byTable(), nil
}

func (c *postgresClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	schema, tbl := pgSplitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT
			i.relname                       AS index_name,
			ix.indisunique                  AS is_unique,
			a.attname                       AS column_name,
			array_position(ix.indkey, a.attnum) AS ord
		FROM pg_class t
		JOIN pg_namespace n  ON n.oid = t.relnamespace
		JOIN pg_index ix     ON ix.indrelid = t.oid
		JOIN pg_class i      ON i.oid = ix.indexrelid
		JOIN pg_attribute a  ON a.attrelid = t.oid AND a.attnum = ANY(ix.indkey)
		WHERE n.nspname = $1
		  AND t.relname = $2
		ORDER BY i.relname, ord
	`, schema, tbl)
	if err != nil {
		return nil, fmt.Errorf("indexes %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	type partial struct {
		unique bool
		cols   []string
	}
	byName := map[string]*partial{}
	var order []string
	for rows.Next() {
		var name, col string
		var unique bool
		var ord int
		if err := rows.Scan(&name, &unique, &col, &ord); err != nil {
			return nil, err
		}
		p, ok := byName[name]
		if !ok {
			p = &partial{unique: unique}
			byName[name] = p
			order = append(order, name)
		}
		p.cols = append(p.cols, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Index, 0, len(order))
	for _, name := range order {
		p := byName[name]
		out = append(out, Index{Name: name, Columns: p.cols, Unique: p.unique})
	}
	return out, nil
}

func (c *postgresClient) Describe(ctx context.Context, table string) ([]Column, error) {
	schema, tbl := pgSplitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = $1
		  AND table_name = $2
		ORDER BY ordinal_position
	`, schema, tbl)
	if err != nil {
		return nil, fmt.Errorf("describe %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var columns []Column
	for rows.Next() {
		var col Column
		var isNullable string
		if err := rows.Scan(&col.Name, &col.Type, &isNullable); err != nil {
			return nil, err
		}
		col.Nullable = isNullable == "YES"
		columns = append(columns, col)
	}
	return columns, rows.Err()
}

func (c *postgresClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	schema, tbl := pgSplitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT a.attname AS column_name,
		       rn.nspname AS ref_schema,
		       ref.relname AS referenced_table,
		       ra.attname AS referenced_column
		FROM pg_constraint con
		JOIN pg_class rel ON rel.oid = con.conrelid
		JOIN pg_namespace n ON n.oid = rel.relnamespace
		JOIN pg_class ref ON ref.oid = con.confrelid
		JOIN pg_namespace rn ON rn.oid = ref.relnamespace
		JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN LATERAL unnest(con.confkey) WITH ORDINALITY AS rk(attnum, ord) ON rk.ord = k.ord
		JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.attnum
		JOIN pg_attribute ra ON ra.attrelid = con.confrelid AND ra.attnum = rk.attnum
		WHERE con.contype = 'f'
		  AND n.nspname = $1
		  AND rel.relname = $2
		ORDER BY a.attname
	`, schema, tbl)
	if err != nil {
		return nil, fmt.Errorf("foreign keys %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var fks []ForeignKey
	for rows.Next() {
		var fk ForeignKey
		var refSchema string
		if err := rows.Scan(&fk.Column, &refSchema, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fk.ReferencedTable = pgReferencedName(refSchema, fk.ReferencedTable)
		fks = append(fks, fk)
	}
	return fks, rows.Err()
}

func (c *postgresClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	schema, tbl := pgSplitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT kcu.column_name
		FROM information_schema.table_constraints AS tc
		JOIN information_schema.key_column_usage AS kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema    = kcu.table_schema
			AND tc.table_name      = kcu.table_name
		WHERE tc.constraint_type = 'PRIMARY KEY'
		  AND tc.table_schema    = $1
		  AND tc.table_name      = $2
		ORDER BY kcu.ordinal_position
	`, schema, tbl)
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

func (c *postgresClient) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	stream, err := c.QueryStream(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	return collectStream(stream)
}

func (c *postgresClient) QueryStream(ctx context.Context, query string, args ...any) (RowStream, error) {
	rows, err := queryContext(ctx, c.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	return newSQLRowStream(rows)
}

func (c *postgresClient) QueryColumnNames(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := queryContext(ctx, c.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query columns: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return rows.Columns()
}

func (c *postgresClient) Placeholder(n int) string {
	return "$" + strconv.Itoa(n)
}

func (c *postgresClient) Dialect() Dialect { return DialectPostgres }

func (c *postgresClient) Close() error {
	return c.db.Close()
}

func (c *postgresClient) TableStats(ctx context.Context, table string) (TableStats, error) {
	schema, tbl := pgSplitTable(table)
	row := queryRowContext(ctx, c.db, `
		SELECT
			c.reltuples::bigint                    AS row_estimate,
			pg_total_relation_size(c.oid)          AS total_bytes,
			pg_relation_size(c.oid)                AS table_bytes,
			pg_indexes_size(c.oid)                 AS index_bytes,
			obj_description(c.oid, 'pg_class')     AS description,
			s.last_autovacuum,
			s.last_autoanalyze
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_stat_user_tables s ON s.relid = c.oid
		WHERE n.nspname = $1
		  AND c.relname = $2
		  AND c.relkind = 'r'
	`, schema, tbl)

	var rowEst int64
	var totalBytes, tableBytes, indexBytes int64
	var description sql.NullString
	var lastVacuumed, lastAnalyzed sql.NullTime

	if err := row.Scan(&rowEst, &totalBytes, &tableBytes, &indexBytes,
		&description, &lastVacuumed, &lastAnalyzed); err != nil {
		if err == sql.ErrNoRows {
			return TableStats{}, fmt.Errorf("table not found: %s", table)
		}
		return TableStats{}, fmt.Errorf("table stats %s: %w", table, err)
	}

	var stats TableStats

	if rowEst >= 0 {
		stats.RowEstimate = &rowEst
	}
	stats.TotalBytes = &totalBytes
	stats.TableBytes = &tableBytes
	stats.IndexBytes = &indexBytes
	if description.Valid {
		stats.Description = description.String
	}
	if lastVacuumed.Valid {
		t := lastVacuumed.Time.In(time.UTC)
		stats.LastVacuumed = &t
	}
	if lastAnalyzed.Valid {
		t := lastAnalyzed.Time.In(time.UTC)
		stats.LastAnalyzed = &t
	}
	return stats, nil
}

// TableSizes returns pg_total_relation_size for every table and partitioned
// table in one catalog query. Views are absent: their size is unknown.
// Keys match ListTables exactly (public unqualified, else schema.table).
func (c *postgresClient) TableSizes(ctx context.Context) (map[string]int64, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT n.nspname, c.relname, pg_total_relation_size(c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p')
		  AND n.nspname <> 'information_schema'
		  AND n.nspname NOT LIKE 'pg_%'
		ORDER BY n.nspname, c.relname
	`)
	if err != nil {
		return nil, fmt.Errorf("table sizes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	sizes := make(map[string]int64)
	for rows.Next() {
		var schema, name string
		var size int64
		if err := rows.Scan(&schema, &name, &size); err != nil {
			return nil, fmt.Errorf("table sizes: %w", err)
		}
		sizes[pgTableKey(schema, name)] = size
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("table sizes: %w", err)
	}
	return sizes, nil
}

// ServerInfo reads the server's own catalog rows. Every query is a static
// string and read-only safe.
func (c *postgresClient) ServerInfo(ctx context.Context) (ServerInfo, error) {
	info := ServerInfo{Variant: "PostgreSQL"}

	row := queryRowContext(ctx, c.db, `
		SELECT
			(SELECT setting FROM pg_settings WHERE name = 'server_version'),
			current_database(),
			current_user::text,
			(SELECT setting FROM pg_settings WHERE name = 'TimeZone')
	`)
	var version, database, user, timezone sql.NullString
	if err := row.Scan(&version, &database, &user, &timezone); err != nil {
		return ServerInfo{}, fmt.Errorf("server info: %w", err)
	}
	info.Version = version.String
	info.Database = database.String
	info.CurrentUser = user.String
	info.TimeZone = timezone.String

	encRow := queryRowContext(ctx, c.db, `
		SELECT pg_encoding_to_char(d.encoding), d.datcollate
		FROM pg_database d
		WHERE d.datname = current_database()
	`)
	var encoding, collation sql.NullString
	if err := encRow.Scan(&encoding, &collation); err != nil {
		return ServerInfo{}, fmt.Errorf("server info encoding: %w", err)
	}
	info.Encoding = encoding.String
	info.Collation = collation.String

	extRows, err := queryContext(ctx, c.db, `
		SELECT e.extname, e.extversion, coalesce(obj_description(e.oid, 'pg_extension'), '')
		FROM pg_extension e
		ORDER BY e.extname
	`)
	if err != nil {
		return ServerInfo{}, fmt.Errorf("server info extensions: %w", err)
	}
	defer func() { _ = extRows.Close() }()
	for extRows.Next() {
		var ext ServerExtension
		if err := extRows.Scan(&ext.Name, &ext.Version, &ext.Description); err != nil {
			return ServerInfo{}, fmt.Errorf("server info extensions: %w", err)
		}
		info.Extensions = append(info.Extensions, ext)
	}
	if err := extRows.Err(); err != nil {
		return ServerInfo{}, fmt.Errorf("server info extensions: %w", err)
	}
	_ = extRows.Close()

	setRows, err := queryContext(ctx, c.db, `
		SELECT name, setting, coalesce(unit, '')
		FROM pg_settings
		ORDER BY name
	`)
	if err != nil {
		return ServerInfo{}, fmt.Errorf("server info settings: %w", err)
	}
	defer func() { _ = setRows.Close() }()
	for setRows.Next() {
		setting := ServerSetting{Scope: SettingScopeServer}
		if err := setRows.Scan(&setting.Name, &setting.Value, &setting.Unit); err != nil {
			return ServerInfo{}, fmt.Errorf("server info settings: %w", err)
		}
		info.Settings = append(info.Settings, setting)
	}
	if err := setRows.Err(); err != nil {
		return ServerInfo{}, fmt.Errorf("server info settings: %w", err)
	}
	return info, nil
}
