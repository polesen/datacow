package dataset

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/polesen/datacow/internal/core/db"
)

// identRe matches safe SQL identifiers: letters, digits, underscore, starting with letter/underscore.
var identRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// validOperators is the closed set of allowed filter operators.
var validOperators = map[string]string{
	"=":    "=",
	"like": "LIKE",
	">":    ">",
	"<":    "<",
	">=":   ">=",
	"<=":   "<=",
}

// Executor runs parameterized queries against a dataset.
type Executor struct {
	client db.Client
}

// NewExecutor returns an Executor backed by the given client.
func NewExecutor(client db.Client) *Executor {
	return &Executor{client: client}
}

// ApplyPreset seeds opts from a perspective's preset, then overlays the given
// filters, sorts and columns. A provided filter replaces the preset filter on
// the same column and keeps the rest; non-empty sorts and columns replace the
// preset selection. A dataset with no preset leaves opts unchanged.
func ApplyPreset(opts *QueryOptions, ds Dataset, filters []Filter, sorts []Sort, columns []string) {
	if ds.Preset == nil {
		return
	}
	if len(columns) == 0 {
		opts.Columns = ds.Preset.Columns
	} else {
		opts.Columns = columns
	}
	if len(sorts) == 0 {
		opts.Sort = ds.Preset.Sort
	} else {
		opts.Sort = sorts
	}
	if len(filters) == 0 {
		opts.Filters = ds.Preset.Filters
		return
	}
	replaced := make(map[string]bool, len(filters))
	for _, f := range filters {
		replaced[f.Column] = true
	}
	merged := make([]Filter, 0, len(ds.Preset.Filters)+len(filters))
	for _, f := range ds.Preset.Filters {
		if !replaced[f.Column] {
			merged = append(merged, f)
		}
	}
	opts.Filters = append(merged, filters...)
}

type preparedQuery struct {
	resultCols []db.Column
	from       string
	where      string
	order      string
	selectCols string
	args       []any
}

func (e *Executor) prepare(ctx context.Context, ds Dataset, opts QueryOptions) (preparedQuery, error) {
	cols, err := e.Columns(ctx, ds)
	if err != nil {
		return preparedQuery{}, fmt.Errorf("resolve columns: %w", err)
	}

	colSet := make(map[string]bool, len(cols))
	for _, c := range cols {
		colSet[c.Name] = true
	}

	if err := e.validateOptions(opts, colSet); err != nil {
		return preparedQuery{}, err
	}

	// Project cols to the requested subset, preserving order.
	resultCols := cols
	if len(opts.Columns) > 0 {
		colByName := make(map[string]db.Column, len(cols))
		for _, c := range cols {
			colByName[c.Name] = c
		}
		resultCols = make([]db.Column, len(opts.Columns))
		for i, name := range opts.Columns {
			resultCols[i] = colByName[name]
		}
	}

	from, varArgs, err := e.from(ds)
	if err != nil {
		return preparedQuery{}, err
	}
	where, filterArgs := e.buildWhere(opts.Filters, len(varArgs)+1)
	args := make([]any, 0, len(varArgs)+len(filterArgs))
	args = append(args, varArgs...)
	args = append(args, filterArgs...)

	order := ""
	if len(opts.Sort) > 0 {
		parts := make([]string, len(opts.Sort))
		for i, s := range opts.Sort {
			dir := "ASC"
			if s.Desc {
				dir = "DESC"
			}
			parts[i] = s.Column + " " + dir
		}
		order = " ORDER BY " + strings.Join(parts, ", ")
	}

	return preparedQuery{
		resultCols: resultCols,
		from:       from,
		where:      where,
		order:      order,
		selectCols: e.buildSelectList(opts.Columns),
		args:       args,
	}, nil
}

// Query executes the dataset with the given options and returns a paginated result.
// Column names in filters and sort are validated against the dataset schema to prevent injection.
// Filter values are always passed as query parameters — never interpolated.
func (e *Executor) Query(ctx context.Context, ds Dataset, opts QueryOptions) (*QueryResult, error) {
	if opts.SkipCount && opts.OnlyCount {
		return nil, fmt.Errorf("SkipCount and OnlyCount are mutually exclusive")
	}

	prep, err := e.prepare(ctx, ds, opts)
	if err != nil {
		return nil, err
	}
	resultCols := prep.resultCols
	from := prep.from
	where := prep.where
	order := prep.order
	args := prep.args

	page := opts.Page
	if page < 1 {
		page = 1
	}
	pageSize := opts.PageSize
	if pageSize < 1 {
		pageSize = 50
	}

	offset := (page - 1) * pageSize
	countSQL := "SELECT COUNT(*) AS _dc_count FROM " + from + where

	if opts.OnlyCount {
		countRows, err := e.client.Query(ctx, countSQL, args...)
		if err != nil {
			return nil, fmt.Errorf("count: %w", err)
		}
		total := extractCount(countRows)
		totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))
		if totalPages < 1 {
			totalPages = 1
		}
		return &QueryResult{
			Columns:    resultCols,
			Rows:       nil,
			Page:       page,
			PageSize:   pageSize,
			TotalRows:  &total,
			TotalPages: &totalPages,
		}, nil
	}

	n := len(args) + 1
	limitSQL := " LIMIT " + e.client.Placeholder(n) + " OFFSET " + e.client.Placeholder(n+1)
	dataSQL := "SELECT " + prep.selectCols + " FROM " + from + where + order + limitSQL

	if opts.SkipCount {
		// Fetch one extra row to detect whether another page exists.
		dataArgs := make([]any, 0, len(args)+2)
		dataArgs = append(dataArgs, args...)
		dataArgs = append(dataArgs, pageSize+1, offset)
		rows, err := e.client.Query(ctx, dataSQL, dataArgs...)
		if err != nil {
			return nil, fmt.Errorf("query: %w", err)
		}
		hasMore := len(rows) > pageSize
		if hasMore {
			rows = rows[:pageSize]
		}
		return &QueryResult{
			Columns:  resultCols,
			Rows:     rows,
			Page:     page,
			PageSize: pageSize,
			HasMore:  hasMore,
			// TotalRows, TotalPages: nil
		}, nil
	}

	// Default: run COUNT and data queries concurrently — they are independent.
	type countResult struct {
		total int64
		err   error
	}
	countCh := make(chan countResult, 1)
	go func() {
		countRows, err := e.client.Query(ctx, countSQL, args...)
		if err != nil {
			countCh <- countResult{err: fmt.Errorf("count: %w", err)}
			return
		}
		countCh <- countResult{total: extractCount(countRows)}
	}()

	dataArgs := make([]any, 0, len(args)+2)
	dataArgs = append(dataArgs, args...)
	dataArgs = append(dataArgs, pageSize, offset)
	rows, err := e.client.Query(ctx, dataSQL, dataArgs...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}

	cr := <-countCh
	if cr.err != nil {
		return nil, cr.err
	}

	total := cr.total
	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if totalPages < 1 {
		totalPages = 1
	}
	hasMore := page < totalPages

	return &QueryResult{
		Columns:    resultCols,
		Rows:       rows,
		Page:       page,
		PageSize:   pageSize,
		TotalRows:  &total,
		TotalPages: &totalPages,
		HasMore:    hasMore,
	}, nil
}

// Count returns how many rows the filter set matches. Column names are
// validated against the dataset schema with the same rules as Query, and filter
// values are passed as parameters.
func (e *Executor) Count(ctx context.Context, ds Dataset, filters []Filter) (int64, error) {
	cols, err := e.Columns(ctx, ds)
	if err != nil {
		return 0, fmt.Errorf("resolve columns: %w", err)
	}

	colSet := make(map[string]bool, len(cols))
	for _, c := range cols {
		colSet[c.Name] = true
	}
	if err := e.validateOptions(QueryOptions{Filters: filters}, colSet); err != nil {
		return 0, err
	}

	from, varArgs, err := e.from(ds)
	if err != nil {
		return 0, err
	}
	where, filterArgs := e.buildWhere(filters, len(varArgs)+1)
	args := make([]any, 0, len(varArgs)+len(filterArgs))
	args = append(args, varArgs...)
	args = append(args, filterArgs...)
	countSQL := "SELECT COUNT(*) AS _dc_count FROM " + from + where
	rows, err := e.client.Query(ctx, countSQL, args...)
	if err != nil {
		return 0, fmt.Errorf("count: %w", err)
	}
	return extractCount(rows), nil
}

// DistinctValues returns up to limit distinct non-null values for a column,
// sorted for a stable suggestion list. The column must pass identRe and exist
// in the dataset schema; the limit is bound as a parameter.
func (e *Executor) DistinctValues(ctx context.Context, ds Dataset, column string, limit int) ([]string, error) {
	cols, err := e.Columns(ctx, ds)
	if err != nil {
		return nil, fmt.Errorf("resolve columns: %w", err)
	}

	if !identRe.MatchString(column) {
		return nil, fmt.Errorf("invalid column name %q", column)
	}
	found := false
	for _, c := range cols {
		if c.Name == column {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("unknown column %q", column)
	}

	if limit <= 0 {
		limit = 20
	}

	from, varArgs, err := e.from(ds)
	if err != nil {
		return nil, err
	}
	query := "SELECT DISTINCT " + column + " AS _dc_value FROM " + from +
		" WHERE " + column + " IS NOT NULL ORDER BY " + column +
		" LIMIT " + e.client.Placeholder(len(varArgs)+1)
	args := make([]any, 0, len(varArgs)+1)
	args = append(args, varArgs...)
	args = append(args, limit)
	rows, err := e.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("distinct values: %w", err)
	}

	values := make([]string, 0, len(rows))
	for _, row := range rows {
		raw, ok := row["_dc_value"]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case string:
			values = append(values, v)
		case []byte:
			values = append(values, string(v))
		default:
			values = append(values, fmt.Sprint(v))
		}
	}
	return values, nil
}

func (e *Executor) validateTableName(name string) error {
	parts := strings.Split(name, ".")
	if len(parts) > 2 {
		return fmt.Errorf("invalid table name %q", name)
	}
	for _, part := range parts {
		if !identRe.MatchString(part) {
			return fmt.Errorf("invalid table name %q", name)
		}
	}
	if len(parts) == 2 && e.client.Dialect() == db.DialectSQLite {
		return fmt.Errorf("qualified table name %q is not supported for sqlite", name)
	}
	return nil
}

// Columns returns column metadata for the dataset.
// For table datasets it uses Describe. For SQL datasets it asks the driver for
// the query's column names, which keeps their order; clients that cannot report
// names fall back to the map keys of one probe row, sorted for stability. SQL
// datasets carry no type or nullability, so those fields stay zero.
func (e *Executor) Columns(ctx context.Context, ds Dataset) ([]db.Column, error) {
	if ds.Table != "" {
		if err := e.validateTableName(ds.Table); err != nil {
			return nil, err
		}
		return e.client.Describe(ctx, ds.Table)
	}
	sql, args, err := substituteVariables(ds.SQL, ds.Variables, ds.Params, e.client.Placeholder)
	if err != nil {
		return nil, err
	}
	probe := "SELECT * FROM (" + subquerySQL(sql) + "\n) AS _dc_schema LIMIT 1"
	if provider, ok := e.client.(db.QueryColumnProvider); ok {
		names, err := provider.QueryColumnNames(ctx, probe, args...)
		if err == nil {
			return columnsFromNames(names), nil
		}
		if !errors.Is(err, db.ErrColumnNamesUnsupported) {
			return nil, fmt.Errorf("schema probe: %w", err)
		}
	}
	// LIMIT 1 is the minimum needed; LIMIT 0 always returns empty with no key metadata.
	rows, err := e.client.Query(ctx, probe, args...)
	if err != nil {
		return nil, fmt.Errorf("schema probe: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(rows[0]))
	for name := range rows[0] {
		names = append(names, name)
	}
	sort.Strings(names)
	return columnsFromNames(names), nil
}

// columnsFromNames builds unnamed column metadata in the given order.
func columnsFromNames(names []string) []db.Column {
	cols := make([]db.Column, len(names))
	for i, name := range names {
		cols[i] = db.Column{Name: name}
	}
	return cols
}

// from returns the FROM target and the dataset-variable args for a dataset.
func (e *Executor) from(ds Dataset) (string, []any, error) {
	if ds.Table != "" {
		if err := e.validateTableName(ds.Table); err != nil {
			return "", nil, err
		}
		return ds.Table, nil, nil
	}
	sql, args, err := substituteVariables(ds.SQL, ds.Variables, ds.Params, e.client.Placeholder)
	if err != nil {
		return "", nil, err
	}
	return "(" + subquerySQL(sql) + "\n) AS _dc_dataset", args, nil
}

// subquerySQL prepares dataset SQL for embedding as a subquery. One trailing
// statement terminator and everything after it that is only whitespace or
// comments are dropped, because copied SQL usually ends with one and the
// wrapper cannot contain it. A terminator followed by another statement is
// left in place and still fails at the database. A trailing line comment with
// no terminator is left in place; the wrapper's newline before the closing
// paren keeps it from swallowing the rest of the generated SQL.
func subquerySQL(sql string) string {
	trimmed := strings.TrimSpace(sql)
	if semi := trailingTerminator(trimmed); semi >= 0 {
		return strings.TrimSpace(trimmed[:semi])
	}
	return trimmed
}

// trailingTerminator returns the index of the last statement terminator in
// sql that sits outside any string, quoted identifier, or comment and has
// only whitespace or comments after it, or -1 when there is no such
// terminator. The scan mirrors scanSQL, so a semicolon inside a single-quoted
// string never counts.
func trailingTerminator(sql string) int {
	semi := -1
	state := scanNormal
	for i := 0; i < len(sql); {
		c := sql[i]
		switch state {
		case scanNormal:
			switch c {
			case ';':
				semi = i
				i++
			case '\'':
				state = scanSingleQuote
				i++
			case '"':
				state = scanDoubleQuote
				i++
			case '-':
				if i+1 < len(sql) && sql[i+1] == '-' {
					state = scanLineComment
					i += 2
				} else {
					i++
				}
			case '/':
				if i+1 < len(sql) && sql[i+1] == '*' {
					state = scanBlockComment
					i += 2
				} else {
					i++
				}
			default:
				i++
			}
		case scanSingleQuote:
			if c == '\\' && i+1 < len(sql) {
				i += 2 // MySQL-style escape: skip the escaped byte.
			} else if c == '\'' {
				if i+1 < len(sql) && sql[i+1] == '\'' {
					i += 2 // '' is an escaped quote, stay in the string.
				} else {
					state = scanNormal
					i++
				}
			} else {
				i++
			}
		case scanDoubleQuote:
			if c == '"' {
				if i+1 < len(sql) && sql[i+1] == '"' {
					i += 2 // "" is an escaped identifier quote.
				} else {
					state = scanNormal
					i++
				}
			} else {
				i++
			}
		case scanLineComment:
			if c == '\n' {
				state = scanNormal
			}
			i++
		case scanBlockComment:
			if c == '*' && i+1 < len(sql) && sql[i+1] == '/' {
				state = scanNormal
				i += 2
			} else {
				i++
			}
		}
	}
	if semi < 0 || !onlyWhitespaceOrComments(sql[semi+1:]) {
		return -1
	}
	return semi
}

// onlyWhitespaceOrComments reports whether s holds nothing but whitespace and
// SQL comments. Any other byte in the open, including a quote that would open
// a string, makes it false.
func onlyWhitespaceOrComments(s string) bool {
	state := scanNormal
	for i := 0; i < len(s); {
		c := s[i]
		switch state {
		case scanNormal:
			switch {
			case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
				i++
			case c == '-' && i+1 < len(s) && s[i+1] == '-':
				state = scanLineComment
				i += 2
			case c == '/' && i+1 < len(s) && s[i+1] == '*':
				state = scanBlockComment
				i += 2
			default:
				return false
			}
		case scanLineComment:
			if c == '\n' {
				state = scanNormal
			}
			i++
		case scanBlockComment:
			if c == '*' && i+1 < len(s) && s[i+1] == '/' {
				state = scanNormal
				i += 2
			} else {
				i++
			}
		}
	}
	return true
}

// buildWhere builds a parameterized WHERE clause.
// startN is the 1-based index of the first placeholder.
func (e *Executor) buildWhere(filters []Filter, startN int) (string, []any) {
	if len(filters) == 0 {
		return "", nil
	}
	var parts []string
	var args []any
	n := startN
	for _, f := range filters {
		op := validOperators[strings.ToLower(f.Operator)]
		parts = append(parts, f.Column+" "+op+" "+e.client.Placeholder(n))
		args = append(args, f.Value)
		n++
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}

// validateOptions checks that all filter/sort/column names are safe identifiers
// and exist in the dataset schema.
func (e *Executor) validateOptions(opts QueryOptions, colSet map[string]bool) error {
	for _, f := range opts.Filters {
		if !identRe.MatchString(f.Column) {
			return fmt.Errorf("invalid filter column name %q", f.Column)
		}
		if !colSet[f.Column] {
			return fmt.Errorf("unknown filter column %q", f.Column)
		}
		if _, ok := validOperators[strings.ToLower(f.Operator)]; !ok {
			return fmt.Errorf("unsupported filter operator %q", f.Operator)
		}
	}
	for _, s := range opts.Sort {
		if !identRe.MatchString(s.Column) {
			return fmt.Errorf("invalid sort column name %q", s.Column)
		}
		if !colSet[s.Column] {
			return fmt.Errorf("unknown sort column %q", s.Column)
		}
	}
	for _, c := range opts.Columns {
		if !identRe.MatchString(c) {
			return fmt.Errorf("invalid column name %q", c)
		}
		if !colSet[c] {
			return fmt.Errorf("unknown column %q", c)
		}
	}
	return nil
}

// buildSelectList returns the SQL select list for the given column names.
// An empty slice returns "*".
func (e *Executor) buildSelectList(cols []string) string {
	if len(cols) == 0 {
		return "*"
	}
	return strings.Join(cols, ", ")
}

// ForeignKeys returns FK relationships for the given table.
func (e *Executor) ForeignKeys(ctx context.Context, table string) ([]db.ForeignKey, error) {
	return e.client.ForeignKeys(ctx, table)
}

// PrimaryKeyColumns returns the primary-key column names for a table.
func (e *Executor) PrimaryKeyColumns(ctx context.Context, table string) ([]string, error) {
	return e.client.PrimaryKeyColumns(ctx, table)
}

// extractCount pulls the _dc_count value from a COUNT(*) result row.
func extractCount(rows []map[string]any) int64 {
	if len(rows) == 0 {
		return 0
	}
	v := rows[0]["_dc_count"]
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case float64:
		return int64(n)
	case []byte:
		var i int64
		_, _ = fmt.Sscan(string(n), &i)
		return i
	default:
		return 0
	}
}
