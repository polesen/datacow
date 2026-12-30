package db

import (
	"context"
	"errors"
	"time"
)

// Dialect identifies the SQL dialect used by a Client. It drives per-vendor
// behaviour in higher-level code (keyword completions, identifier quoting, …).
type Dialect string

const (
	DialectPostgres Dialect = "postgres"
	DialectMySQL    Dialect = "mysql"
	DialectSQLite   Dialect = "sqlite"
	DialectMSSQL    Dialect = "mssql"
	DialectOracle   Dialect = "oracle"
)

// Client is the interface all database drivers must implement.
// Each driver (postgres, mysql, sqlite, ...) lives in its own file in this package.
type Client interface {
	// Ping verifies the connection is alive.
	Ping(ctx context.Context) error

	// ListTables returns all tables and views in the default schema.
	ListTables(ctx context.Context) ([]TableEntry, error)

	// Describe returns column metadata for a table.
	Describe(ctx context.Context, table string) ([]Column, error)

	// ForeignKeys returns FK relationships originating from a table.
	ForeignKeys(ctx context.Context, table string) ([]ForeignKey, error)

	// Indexes returns all indexes on a table.
	Indexes(ctx context.Context, table string) ([]Index, error)

	// PrimaryKeyColumns returns the primary-key columns in key order, or nil
	// when the table has no primary key.
	PrimaryKeyColumns(ctx context.Context, table string) ([]string, error)

	// Query executes a SQL SELECT and returns rows as generic maps.
	Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error)

	// Placeholder returns the SQL parameter placeholder for argument position n (1-based).
	// PostgreSQL uses $1, $2, … — MySQL uses ? for every position.
	Placeholder(n int) string

	// Dialect reports the SQL dialect of this client.
	Dialect() Dialect

	// Close releases the connection.
	Close() error
}

// TableKind classifies an object returned by ListTables.
type TableKind string

const (
	KindTable TableKind = "table"
	KindView  TableKind = "view"
)

// TableEntry is a single row returned by ListTables.
type TableEntry struct {
	Name string
	Kind TableKind
	// Description is the catalog comment for the table or view.
	// An empty string means the catalog carries none.
	Description string
}

// Column describes a single column in a table.
type Column struct {
	Name     string
	Type     string
	Nullable bool
}

// ForeignKey describes a FK relationship from a column in one table to another.
type ForeignKey struct {
	Column           string
	ReferencedTable  string
	ReferencedColumn string
}

// Index describes a single index on a table.
type Index struct {
	Name       string
	Columns    []string
	Unique     bool
	Type       string // index type (btree/gin/fulltext/...); "" = unknown
	Visible    *bool  // nil = unknown
	Expression string // functional-index expression; "" = none or unknown
	Partial    *bool  // nil = unknown; non-nil true = partial index
	Predicate  string // partial-index predicate; "" = none or unknown
}

// TableSchema holds the complete catalog metadata for one table or view.
type TableSchema struct {
	Name        string
	Kind        TableKind
	Columns     []Column
	ForeignKeys []ForeignKey
	Indexes     []Index
}

// ErrColumnNamesUnsupported reports that a client cannot report a query's
// column names. A wrapper such as LoggingClient returns it when the client it
// wraps does not implement QueryColumnProvider, so callers can fall back.
var ErrColumnNamesUnsupported = errors.New("query column names not supported")

// ErrServerInfoUnsupported reports that a client cannot report server info.
// A wrapper returns it when the client it wraps does not implement
// ServerInfoProvider, so callers can fall back.
var ErrServerInfoUnsupported = errors.New("server info not available for this database")

// ErrTableDetailUnsupported reports that a client cannot report table detail.
// A wrapper returns it when the client it wraps does not implement
// TableDetailProvider, so callers can fall back.
var ErrTableDetailUnsupported = errors.New("table detail not available for this database")

// QueryColumnProvider is an optional interface drivers can implement to report
// the column names a query returns, in order, without reading its rows. Callers
// must type-assert the Client to QueryColumnProvider before calling.
type QueryColumnProvider interface {
	QueryColumnNames(ctx context.Context, query string, args ...any) ([]string, error)
}

// RowStream reads a query result one row at a time from a single open query.
// Row is valid only after Next returned true. Err is checked after Next
// returns false. The caller must Close the stream; until then it holds a
// pooled connection. A RowStream is used from one goroutine only.
type RowStream interface {
	Columns() []string
	Next() bool
	Row() map[string]any
	Err() error
	Close() error
}

// RowStreamer is an optional interface drivers can implement to run a query
// as a single streaming read. Callers must type-assert the Client to
// RowStreamer before calling.
type RowStreamer interface {
	QueryStream(ctx context.Context, query string, args ...any) (RowStream, error)
}

// Introspector is an optional interface drivers can implement to return the
// whole schema in a fixed number of catalog queries. Callers must type-assert
// the Client to Introspector before calling.
type Introspector interface {
	IntrospectSchema(ctx context.Context) ([]TableSchema, error)
}

// StatsProvider is an optional interface drivers can implement to return
// cheap, catalog-sourced statistics for a single table. Callers must
// type-assert the Client to StatsProvider before calling.
type StatsProvider interface {
	TableStats(ctx context.Context, table string) (TableStats, error)
}

// TableDetailProvider is an optional interface drivers can implement to
// return static per-table schema facts (storage engine, partitioning, ...).
type TableDetailProvider interface {
	TableDetail(ctx context.Context, table string) (TableDetailInfo, error)
}

// TableDetailFor returns the table detail for client, or the zero
// TableDetailInfo when the client (or the driver a wrapper wraps) does not
// implement TableDetailProvider. Other errors propagate.
func TableDetailFor(ctx context.Context, client Client, table string) (TableDetailInfo, error) {
	provider, ok := client.(TableDetailProvider)
	if !ok {
		return TableDetailInfo{}, nil
	}
	info, err := provider.TableDetail(ctx, table)
	if errors.Is(err, ErrTableDetailUnsupported) {
		return TableDetailInfo{}, nil
	}
	return info, err
}

// TableDetailInfo holds static schema facts for a single table.
// String fields are "" when unknown or not applicable for the driver.
type TableDetailInfo struct {
	Engine       string        // storage engine; "" = unknown (MySQL: InnoDB/MyISAM/...)
	RowFormat    string        // "" = unknown (MySQL: Dynamic/Fixed/...)
	Collation    string        // "" = unknown
	AccessMethod string        // "" = unknown (PostgreSQL: heap/btree-backed am name)
	Tablespace   string        // "" = unknown/default
	Partitioning *Partitioning // nil = not partitioned or unknown
}

// Partitioning describes how a table is partitioned.
type Partitioning struct {
	Method                 string
	Expression             string
	SubpartitionMethod     string
	SubpartitionExpression string
	Partitions             []Partition
}

// Partition describes one partition (or subpartition row).
type Partition struct {
	Name         string
	Subpartition string
	Description  string // partition bound expression; "" = none
	RowEstimate  *int64 // nil = unknown
	TotalBytes   *int64 // nil = unknown
}

// TableSizesProvider is an optional interface drivers can implement to return
// catalog-sourced on-disk sizes for every table in one query. Keys are the
// ListTables entry names exactly: an absent key means the size is unknown
// (views, for example), and a present 0 means a confirmed zero. Callers must
// type-assert the Client to TableSizesProvider before calling.
type TableSizesProvider interface {
	TableSizes(ctx context.Context) (map[string]int64, error)
}

// TableStats holds catalog-sourced statistics for a single table.
// Nil pointer fields mean "unknown" for this driver; a non-nil pointer to 0
// means "confirmed zero". Never use -1 as a sentinel.
type TableStats struct {
	RowEstimate  *int64     // planner/autovacuum estimate; nil = unknown
	TotalBytes   *int64     // table + indexes + TOAST/overflow; nil = unknown
	TableBytes   *int64     // data pages only; nil = unknown
	IndexBytes   *int64     // all indexes; nil = unknown
	FreeBytes    *int64     // unused/fragmented space; nil = unknown
	Description  string     // table comment or description; "" = none
	LastAnalyzed *time.Time // nil = unknown
	LastVacuumed *time.Time // nil = unknown (PostgreSQL only)
	CreatedAt    *time.Time // nil = unknown (MySQL only)
	Engine       string     // storage engine; "" = unknown (MySQL: InnoDB/MyISAM/…)
	NextAutoIncr *int64     // next AUTO_INCREMENT value; nil = unknown (MySQL only)
}
