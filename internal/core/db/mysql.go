package db

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

var (
	_ Client              = (*mysqlClient)(nil)
	_ Introspector        = (*mysqlClient)(nil)
	_ StatsProvider       = (*mysqlClient)(nil)
	_ TableSizesProvider  = (*mysqlClient)(nil)
	_ QueryColumnProvider = (*mysqlClient)(nil)
	_ RowStreamer         = (*mysqlClient)(nil)
	_ ServerInfoProvider  = (*mysqlClient)(nil)
	_ TableDetailProvider = (*mysqlClient)(nil)
)

type mysqlClient struct {
	db         *sql.DB
	serverOnly bool
	dbName     string
}

// normalizeMySQLNativeDSN inserts the slash ParseDSN requires before the
// database name when a native @tcp DSN carries none, so
// "user@tcp(host:3306)" and "user@tcp(host:3306)?params" connect server-only.
func normalizeMySQLNativeDSN(dsn string) string {
	i := strings.Index(dsn, "@tcp(")
	if i < 0 {
		return dsn
	}
	rest := dsn[i+len("@tcp("):]
	j := strings.Index(rest, ")")
	if j < 0 {
		return dsn
	}
	tail := rest[j+1:]
	if strings.HasPrefix(tail, "/") {
		return dsn
	}
	if tail == "" {
		return dsn + "/"
	}
	if strings.HasPrefix(tail, "?") {
		return dsn[:i+len("@tcp(")+j+1] + "/" + tail
	}
	return dsn
}

func newMySQLClient(dsn string, params connectParams) (Client, error) {
	cfg, err := mysql.ParseDSN(normalizeMySQLNativeDSN(dsn))
	if err != nil {
		return nil, fmt.Errorf("parse mysql DSN: %w", err)
	}
	if params.cred.user != nil && cfg.User == "" {
		cfg.User = *params.cred.user
	}
	if params.cred.password != nil {
		cfg.Passwd = *params.cred.password
	}
	if params.tls != nil {
		host, _, _ := net.SplitHostPort(cfg.Addr)
		tlsConfig, err := params.tls.build(host)
		if err != nil {
			return nil, err
		}
		cfg.TLS = tlsConfig
		// The block wins over a tls= parameter in the DSN.
		cfg.TLSConfig = ""
		cfg.AllowFallbackToPlaintext = false
	}
	// Required so datetime columns from information_schema scan into time.Time.
	cfg.ParseTime = true
	if params.readOnly {
		if cfg.Params == nil {
			cfg.Params = map[string]string{}
		}
		// Session default, applied to every pooled connection by the driver.
		cfg.Params["transaction_read_only"] = "ON"
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	return &mysqlClient{db: sql.OpenDB(connector), serverOnly: cfg.DBName == "", dbName: cfg.DBName}, nil
}

func (c *mysqlClient) tableKey(schema string, table string) string {
	if c.serverOnly {
		return JoinQualifiedTable(schema, table)
	}
	return table
}

func (c *mysqlClient) referencedName(refSchema string, refTable string) string {
	if c.serverOnly || refSchema != c.dbName {
		return JoinQualifiedTable(refSchema, refTable)
	}
	return refTable
}

func splitTable(table string) (schema string, tbl string) {
	schema, tbl, qualified := SplitQualifiedTable(table)
	if !qualified {
		return "", table
	}
	return schema, tbl
}

func (c *mysqlClient) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

func (c *mysqlClient) ListTables(ctx context.Context) ([]TableEntry, error) {
	query := `
		SELECT TABLE_NAME, TABLE_TYPE,
		       CASE WHEN TABLE_TYPE = 'VIEW' THEN '' ELSE COALESCE(TABLE_COMMENT, '') END
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE()
		  AND TABLE_TYPE IN ('BASE TABLE', 'VIEW')
		ORDER BY TABLE_NAME
	`
	if c.serverOnly {
		query = `
			SELECT TABLE_SCHEMA, TABLE_NAME, TABLE_TYPE,
			       CASE WHEN TABLE_TYPE = 'VIEW' THEN '' ELSE COALESCE(TABLE_COMMENT, '') END
			FROM information_schema.TABLES
			WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
			  AND TABLE_TYPE IN ('BASE TABLE', 'VIEW')
			ORDER BY TABLE_SCHEMA, TABLE_NAME
		`
	}
	rows, err := queryContext(ctx, c.db, query)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var entries []TableEntry
	for rows.Next() {
		var schema, name, tableType string
		var description sql.NullString
		if c.serverOnly {
			if err := rows.Scan(&schema, &name, &tableType, &description); err != nil {
				return nil, err
			}
			name = JoinQualifiedTable(schema, name)
		} else if err := rows.Scan(&name, &tableType, &description); err != nil {
			return nil, err
		}
		kind := KindTable
		if tableType == "VIEW" {
			kind = KindView
		}
		entries = append(entries, TableEntry{Name: name, Kind: kind, Description: description.String})
	}
	return entries, rows.Err()
}

// IntrospectSchema returns every table's metadata in four catalog queries: one
// for the table list and one each for columns, foreign keys and indexes.
func (c *mysqlClient) IntrospectSchema(ctx context.Context) ([]TableSchema, error) {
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

func (c *mysqlClient) introspectColumns(ctx context.Context) (map[string][]Column, error) {
	query := `
		SELECT TABLE_NAME, COLUMN_NAME, DATA_TYPE, IS_NULLABLE
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME, ORDINAL_POSITION
	`
	if c.serverOnly {
		query = `
			SELECT TABLE_SCHEMA, TABLE_NAME, COLUMN_NAME, DATA_TYPE, IS_NULLABLE
			FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
			ORDER BY TABLE_SCHEMA, TABLE_NAME, ORDINAL_POSITION
		`
	}
	rows, err := queryContext(ctx, c.db, query)
	if err != nil {
		return nil, fmt.Errorf("introspect columns: %w", err)
	}
	defer func() { _ = rows.Close() }()

	cols := map[string][]Column{}
	for rows.Next() {
		var schema, table string
		var col Column
		var isNullable string
		if c.serverOnly {
			if err := rows.Scan(&schema, &table, &col.Name, &col.Type, &isNullable); err != nil {
				return nil, err
			}
		} else if err := rows.Scan(&table, &col.Name, &col.Type, &isNullable); err != nil {
			return nil, err
		}
		col.Nullable = isNullable == "YES"
		key := c.tableKey(schema, table)
		cols[key] = append(cols[key], col)
	}
	return cols, rows.Err()
}

func (c *mysqlClient) introspectForeignKeys(ctx context.Context) (map[string][]ForeignKey, error) {
	query := `
		SELECT kcu.TABLE_NAME, kcu.COLUMN_NAME,
		       kcu.REFERENCED_TABLE_SCHEMA, kcu.REFERENCED_TABLE_NAME, kcu.REFERENCED_COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE kcu
		JOIN information_schema.TABLE_CONSTRAINTS tc
			ON tc.CONSTRAINT_NAME = kcu.CONSTRAINT_NAME
			AND tc.TABLE_SCHEMA   = kcu.TABLE_SCHEMA
			AND tc.TABLE_NAME     = kcu.TABLE_NAME
		WHERE tc.CONSTRAINT_TYPE = 'FOREIGN KEY'
		  AND kcu.TABLE_SCHEMA   = DATABASE()
		ORDER BY kcu.TABLE_NAME, kcu.COLUMN_NAME
	`
	if c.serverOnly {
		query = `
			SELECT kcu.TABLE_SCHEMA, kcu.TABLE_NAME, kcu.COLUMN_NAME,
			       kcu.REFERENCED_TABLE_SCHEMA, kcu.REFERENCED_TABLE_NAME, kcu.REFERENCED_COLUMN_NAME
			FROM information_schema.KEY_COLUMN_USAGE kcu
			JOIN information_schema.TABLE_CONSTRAINTS tc
				ON tc.CONSTRAINT_NAME = kcu.CONSTRAINT_NAME
				AND tc.TABLE_SCHEMA   = kcu.TABLE_SCHEMA
				AND tc.TABLE_NAME     = kcu.TABLE_NAME
			WHERE tc.CONSTRAINT_TYPE = 'FOREIGN KEY'
			  AND kcu.TABLE_SCHEMA   NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
			ORDER BY kcu.TABLE_SCHEMA, kcu.TABLE_NAME, kcu.COLUMN_NAME
		`
	}
	rows, err := queryContext(ctx, c.db, query)
	if err != nil {
		return nil, fmt.Errorf("introspect foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()

	fks := map[string][]ForeignKey{}
	for rows.Next() {
		var schema, table, refSchema string
		var fk ForeignKey
		if c.serverOnly {
			if err := rows.Scan(&schema, &table, &fk.Column, &refSchema, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
				return nil, err
			}
		} else if err := rows.Scan(&table, &fk.Column, &refSchema, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fk.ReferencedTable = c.referencedName(refSchema, fk.ReferencedTable)
		key := c.tableKey(schema, table)
		fks[key] = append(fks[key], fk)
	}
	return fks, rows.Err()
}

func (c *mysqlClient) introspectIndexes(ctx context.Context) (map[string][]Index, error) {
	query := `
		SELECT TABLE_NAME, INDEX_NAME, NON_UNIQUE, COLUMN_NAME, INDEX_TYPE, IS_VISIBLE, EXPRESSION
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX
	`
	if c.serverOnly {
		query = `
			SELECT TABLE_SCHEMA, TABLE_NAME, INDEX_NAME, NON_UNIQUE, COLUMN_NAME, INDEX_TYPE, IS_VISIBLE, EXPRESSION
			FROM information_schema.STATISTICS
			WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
			ORDER BY TABLE_SCHEMA, TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX
		`
	}
	rows, err := queryContext(ctx, c.db, query)
	rich := true
	if err != nil {
		// Servers without INDEX_TYPE/IS_VISIBLE/EXPRESSION in STATISTICS
		// (MariaDB, MySQL before 8.0.13) reject the richer select; fall back
		// to the original four-column query so indexes keep working there.
		rich = false
		legacy := `
			SELECT TABLE_NAME, INDEX_NAME, NON_UNIQUE, COLUMN_NAME
			FROM information_schema.STATISTICS
			WHERE TABLE_SCHEMA = DATABASE()
			ORDER BY TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX
		`
		if c.serverOnly {
			legacy = `
				SELECT TABLE_SCHEMA, TABLE_NAME, INDEX_NAME, NON_UNIQUE, COLUMN_NAME
				FROM information_schema.STATISTICS
				WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
				ORDER BY TABLE_SCHEMA, TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX
			`
		}
		rows, err = queryContext(ctx, c.db, legacy)
	}
	if err != nil {
		return nil, fmt.Errorf("introspect indexes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	b := &indexBuilder{}
	for rows.Next() {
		var schema, table, name string
		var nonUnique int
		// A functional index reports a NULL column name.
		var column sql.NullString
		var idxType sql.NullString
		var isVisible sql.NullString
		var expression sql.NullString
		if c.serverOnly {
			if rich {
				if err := rows.Scan(&schema, &table, &name, &nonUnique, &column, &idxType, &isVisible, &expression); err != nil {
					return nil, err
				}
			} else if err := rows.Scan(&schema, &table, &name, &nonUnique, &column); err != nil {
				return nil, err
			}
		} else if rich {
			if err := rows.Scan(&table, &name, &nonUnique, &column, &idxType, &isVisible, &expression); err != nil {
				return nil, err
			}
		} else if err := rows.Scan(&table, &name, &nonUnique, &column); err != nil {
			return nil, err
		}
		idx := Index{Name: name, Unique: nonUnique == 0, Type: idxType.String, Expression: expression.String}
		if isVisible.Valid {
			visible := isVisible.String == "YES"
			idx.Visible = &visible
		}
		b.addDetail(c.tableKey(schema, table), idx, column.String)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return b.byTable(), nil
}

func (c *mysqlClient) Indexes(ctx context.Context, table string) ([]Index, error) {
	schema, tbl := splitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, INDEX_TYPE, IS_VISIBLE, EXPRESSION
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE())
		  AND TABLE_NAME   = ?
		ORDER BY INDEX_NAME, SEQ_IN_INDEX
	`, schema, tbl)
	rich := true
	if err != nil {
		// See introspectIndexes: old servers and MariaDB lack the richer
		// STATISTICS columns, so retry with the original select.
		rich = false
		rows, err = queryContext(ctx, c.db, `
			SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME
			FROM information_schema.STATISTICS
			WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE())
			  AND TABLE_NAME   = ?
			ORDER BY INDEX_NAME, SEQ_IN_INDEX
		`, schema, tbl)
	}
	if err != nil {
		return nil, fmt.Errorf("indexes %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	type partial struct {
		idx  Index
		cols []string
	}
	byName := map[string]*partial{}
	var order []string
	for rows.Next() {
		var name string
		var nonUnique int
		// A functional index reports a NULL column name.
		var col sql.NullString
		var idxType sql.NullString
		var isVisible sql.NullString
		var expression sql.NullString
		if rich {
			if err := rows.Scan(&name, &nonUnique, &col, &idxType, &isVisible, &expression); err != nil {
				return nil, err
			}
		} else if err := rows.Scan(&name, &nonUnique, &col); err != nil {
			return nil, err
		}
		p, ok := byName[name]
		if !ok {
			idx := Index{Name: name, Unique: nonUnique == 0, Type: idxType.String, Expression: expression.String}
			if isVisible.Valid {
				visible := isVisible.String == "YES"
				idx.Visible = &visible
			}
			p = &partial{idx: idx}
			byName[name] = p
			order = append(order, name)
		}
		if col.Valid {
			p.cols = append(p.cols, col.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Index, 0, len(order))
	for _, name := range order {
		p := byName[name]
		p.idx.Columns = p.cols
		out = append(out, p.idx)
	}
	return out, nil
}

func (c *mysqlClient) Describe(ctx context.Context, table string) ([]Column, error) {
	schema, tbl := splitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT COLUMN_NAME, DATA_TYPE, IS_NULLABLE
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE())
		  AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION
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

func (c *mysqlClient) ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error) {
	schema, tbl := splitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT
			kcu.COLUMN_NAME,
			kcu.REFERENCED_TABLE_SCHEMA,
			kcu.REFERENCED_TABLE_NAME,
			kcu.REFERENCED_COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE kcu
		JOIN information_schema.TABLE_CONSTRAINTS tc
			ON tc.CONSTRAINT_NAME = kcu.CONSTRAINT_NAME
			AND tc.TABLE_SCHEMA   = kcu.TABLE_SCHEMA
			AND tc.TABLE_NAME     = kcu.TABLE_NAME
		WHERE tc.CONSTRAINT_TYPE = 'FOREIGN KEY'
		  AND kcu.TABLE_SCHEMA   = COALESCE(NULLIF(?, ''), DATABASE())
		  AND kcu.TABLE_NAME     = ?
		ORDER BY kcu.COLUMN_NAME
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
		fk.ReferencedTable = c.referencedName(refSchema, fk.ReferencedTable)
		fks = append(fks, fk)
	}
	return fks, rows.Err()
}

func (c *mysqlClient) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	schema, tbl := splitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA   = COALESCE(NULLIF(?, ''), DATABASE())
		  AND TABLE_NAME     = ?
		  AND CONSTRAINT_NAME = 'PRIMARY'
		ORDER BY ORDINAL_POSITION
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

func (c *mysqlClient) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	stream, err := c.QueryStream(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	return collectStream(stream)
}

func (c *mysqlClient) QueryStream(ctx context.Context, query string, args ...any) (RowStream, error) {
	rows, err := queryContext(ctx, c.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	return newSQLRowStream(rows)
}

func (c *mysqlClient) QueryColumnNames(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := queryContext(ctx, c.db, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query columns: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return rows.Columns()
}

func (c *mysqlClient) Placeholder(_ int) string {
	return "?"
}

func (c *mysqlClient) Dialect() Dialect { return DialectMySQL }

func (c *mysqlClient) Close() error {
	return c.db.Close()
}

type mysqlTablesRow struct {
	tableRows  sql.NullInt64
	dataLen    sql.NullInt64
	indexLen   sql.NullInt64
	dataFree   sql.NullInt64
	comment    sql.NullString
	createTime sql.NullTime
	updateTime sql.NullTime
	engine     sql.NullString
	autoIncr   sql.NullInt64
	rowFormat  sql.NullString
	collation  sql.NullString
}

func (c *mysqlClient) mysqlTablesRowByName(ctx context.Context, table string) (mysqlTablesRow, error) {
	schema, tbl := splitTable(table)
	row := queryRowContext(ctx, c.db, `
		SELECT
			TABLE_ROWS,
			DATA_LENGTH,
			INDEX_LENGTH,
			DATA_FREE,
			TABLE_COMMENT,
			CREATE_TIME,
			UPDATE_TIME,
			ENGINE,
			AUTO_INCREMENT,
			ROW_FORMAT,
			TABLE_COLLATION
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE())
		  AND TABLE_NAME   = ?
	`, schema, tbl)

	var r mysqlTablesRow
	if err := row.Scan(&r.tableRows, &r.dataLen, &r.indexLen, &r.dataFree,
		&r.comment, &r.createTime, &r.updateTime, &r.engine, &r.autoIncr, &r.rowFormat, &r.collation); err != nil {
		return mysqlTablesRow{}, err
	}
	return r, nil
}

func (c *mysqlClient) TableStats(ctx context.Context, table string) (TableStats, error) {
	r, err := c.mysqlTablesRowByName(ctx, table)
	if err != nil {
		if err == sql.ErrNoRows {
			return TableStats{}, fmt.Errorf("table not found: %s", table)
		}
		return TableStats{}, fmt.Errorf("table stats %s: %w", table, err)
	}

	var stats TableStats

	if r.tableRows.Valid {
		v := r.tableRows.Int64
		stats.RowEstimate = &v
	}
	if r.dataLen.Valid && r.indexLen.Valid {
		total := r.dataLen.Int64 + r.indexLen.Int64
		stats.TotalBytes = &total
		stats.TableBytes = &r.dataLen.Int64
		stats.IndexBytes = &r.indexLen.Int64
	} else if r.dataLen.Valid {
		stats.TableBytes = &r.dataLen.Int64
	} else if r.indexLen.Valid {
		stats.IndexBytes = &r.indexLen.Int64
	}
	if r.dataFree.Valid {
		stats.FreeBytes = &r.dataFree.Int64
	}
	if r.comment.Valid {
		stats.Description = r.comment.String
	}
	if r.createTime.Valid {
		t := r.createTime.Time.In(time.UTC)
		stats.CreatedAt = &t
	}
	if r.updateTime.Valid {
		t := r.updateTime.Time.In(time.UTC)
		stats.LastAnalyzed = &t
	}
	if r.engine.Valid {
		stats.Engine = r.engine.String
	}
	if r.autoIncr.Valid {
		stats.NextAutoIncr = &r.autoIncr.Int64
	}
	return stats, nil
}

func (c *mysqlClient) TableDetail(ctx context.Context, table string) (TableDetailInfo, error) {
	r, err := c.mysqlTablesRowByName(ctx, table)
	if err != nil {
		if err == sql.ErrNoRows {
			return TableDetailInfo{}, fmt.Errorf("table not found: %s", table)
		}
		return TableDetailInfo{}, fmt.Errorf("table detail %s: %w", table, err)
	}
	info := TableDetailInfo{Engine: r.engine.String, RowFormat: r.rowFormat.String, Collation: r.collation.String}

	schema, tbl := splitTable(table)
	rows, err := queryContext(ctx, c.db, `
		SELECT PARTITION_NAME, SUBPARTITION_NAME, PARTITION_METHOD, SUBPARTITION_METHOD,
		       PARTITION_EXPRESSION, SUBPARTITION_EXPRESSION, PARTITION_DESCRIPTION,
		       TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH
		FROM information_schema.PARTITIONS
		WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE())
		  AND TABLE_NAME   = ?
		ORDER BY PARTITION_ORDINAL_POSITION, SUBPARTITION_ORDINAL_POSITION
	`, schema, tbl)
	if err != nil {
		return TableDetailInfo{}, fmt.Errorf("table detail %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var partitioning *Partitioning
	for rows.Next() {
		var name, subName, method, subMethod, expr, subExpr, desc sql.NullString
		var tableRows, dataLen, indexLen sql.NullInt64
		if err := rows.Scan(&name, &subName, &method, &subMethod, &expr, &subExpr, &desc, &tableRows, &dataLen, &indexLen); err != nil {
			return TableDetailInfo{}, fmt.Errorf("table detail %s: %w", table, err)
		}
		if partitioning == nil {
			partitioning = &Partitioning{Method: method.String, Expression: expr.String, SubpartitionMethod: subMethod.String, SubpartitionExpression: subExpr.String}
		}
		part := Partition{Name: name.String, Subpartition: subName.String, Description: desc.String}
		if tableRows.Valid {
			v := tableRows.Int64
			part.RowEstimate = &v
		}
		if dataLen.Valid && indexLen.Valid {
			total := dataLen.Int64 + indexLen.Int64
			part.TotalBytes = &total
		}
		partitioning.Partitions = append(partitioning.Partitions, part)
	}
	if err := rows.Err(); err != nil {
		return TableDetailInfo{}, fmt.Errorf("table detail %s: %w", table, err)
	}
	if partitioning != nil && partitioning.Method != "" {
		info.Partitioning = partitioning
	}
	return info, nil
}

// TableSizes returns DATA_LENGTH + INDEX_LENGTH for every base table in one
// catalog query. Views are absent: their size is unknown. Keys match
// ListTables exactly (bare name, or schema.table in server-only mode).
func (c *mysqlClient) TableSizes(ctx context.Context) (map[string]int64, error) {
	query := `
		SELECT TABLE_NAME, COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE()
		  AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME
	`
	if c.serverOnly {
		query = `
			SELECT TABLE_SCHEMA, TABLE_NAME, COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)
			FROM information_schema.TABLES
			WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
			  AND TABLE_TYPE = 'BASE TABLE'
			ORDER BY TABLE_SCHEMA, TABLE_NAME
		`
	}
	rows, err := queryContext(ctx, c.db, query)
	if err != nil {
		return nil, fmt.Errorf("table sizes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	sizes := make(map[string]int64)
	for rows.Next() {
		var schema, name string
		var size int64
		if c.serverOnly {
			if err := rows.Scan(&schema, &name, &size); err != nil {
				return nil, fmt.Errorf("table sizes: %w", err)
			}
		} else if err := rows.Scan(&name, &size); err != nil {
			return nil, fmt.Errorf("table sizes: %w", err)
		}
		sizes[c.tableKey(schema, name)] = size
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("table sizes: %w", err)
	}
	return sizes, nil
}

func (c *mysqlClient) ServerInfo(ctx context.Context) (ServerInfo, error) {
	info := ServerInfo{Variant: "MySQL"}

	row := queryRowContext(ctx, c.db, `
		SELECT @@global.version, @@global.version_comment, DATABASE(), CURRENT_USER(),
			@@session.time_zone, @@system_time_zone,
			@@character_set_database, @@collation_database
	`)
	var version, comment, database, user, timezone, systemTimezone, encoding, collation sql.NullString
	if err := row.Scan(&version, &comment, &database, &user, &timezone, &systemTimezone, &encoding, &collation); err != nil {
		return ServerInfo{}, fmt.Errorf("server info: %w", err)
	}
	info.Version = version.String
	if strings.Contains(strings.ToLower(comment.String), "mariadb") {
		info.Variant = "MariaDB"
	}
	info.Database = database.String
	info.CurrentUser = user.String
	info.TimeZone = timezone.String
	info.SystemTimeZone = systemTimezone.String
	info.Encoding = encoding.String
	info.Collation = collation.String

	setRows, err := queryContext(ctx, c.db, `SHOW GLOBAL VARIABLES`)
	if err == nil {
		defer func() { _ = setRows.Close() }()
		var settings []ServerSetting
		failed := false
		for setRows.Next() {
			var name string
			var value any
			if err := setRows.Scan(&name, &value); err != nil {
				failed = true
				break
			}
			settings = append(settings, ServerSetting{
				Name:  name,
				Value: serverSettingValue(value),
				Scope: SettingScopeGlobal,
			})
		}
		if !failed && setRows.Err() != nil {
			failed = true
		}
		_ = setRows.Close()
		if !failed {
			sortServerSettings(settings)
			info.Settings = settings
		}
	}

	engines, enginesErr := c.mysqlEngineExtensions(ctx)
	plugins, pluginsErr := c.mysqlPluginExtensions(ctx)
	if enginesErr == nil && pluginsErr == nil {
		seen := map[string]bool{}
		for _, ext := range append(engines, plugins...) {
			if seen[ext.Name] {
				continue
			}
			seen[ext.Name] = true
			info.Extensions = append(info.Extensions, ext)
		}
		sortServerExtensions(info.Extensions)
	}
	return info, nil
}

func (c *mysqlClient) mysqlEngineExtensions(ctx context.Context) ([]ServerExtension, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT ENGINE, COMMENT
		FROM information_schema.ENGINES
		WHERE SUPPORT <> 'DISABLED'
	`)
	if err != nil {
		return nil, fmt.Errorf("server info extensions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ServerExtension
	for rows.Next() {
		var ext ServerExtension
		var comment sql.NullString
		if err := rows.Scan(&ext.Name, &comment); err != nil {
			return nil, fmt.Errorf("server info extensions: %w", err)
		}
		ext.Description = comment.String
		out = append(out, ext)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server info extensions: %w", err)
	}
	return out, nil
}

func (c *mysqlClient) mysqlPluginExtensions(ctx context.Context) ([]ServerExtension, error) {
	rows, err := queryContext(ctx, c.db, `
		SELECT PLUGIN_NAME, PLUGIN_VERSION, PLUGIN_DESCRIPTION
		FROM information_schema.PLUGINS
		WHERE PLUGIN_STATUS = 'ACTIVE'
	`)
	if err != nil {
		return nil, fmt.Errorf("server info extensions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ServerExtension
	for rows.Next() {
		var ext ServerExtension
		var version, description sql.NullString
		if err := rows.Scan(&ext.Name, &version, &description); err != nil {
			return nil, fmt.Errorf("server info extensions: %w", err)
		}
		ext.Version = version.String
		ext.Description = description.String
		out = append(out, ext)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server info extensions: %w", err)
	}
	return out, nil
}
