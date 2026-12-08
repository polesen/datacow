package db

import (
	"context"
	"database/sql"
	"sync"
	"time"
)

type sqlRecorderKey struct{}

// sqlRecorder collects the SQL a driver sends during one QueryLog entry.
type sqlRecorder struct {
	mu         sync.Mutex
	statements []QueryStatement
}

// recordQuery returns a func that finishes the statement. It is a no-op when
// ctx carries no recorder.
func recordQuery(ctx context.Context, sql string, args []any) func() {
	r, ok := ctx.Value(sqlRecorderKey{}).(*sqlRecorder)
	if !ok || r == nil {
		return func() {}
	}
	start := time.Now()
	// Copy args: the writer goroutine serializes this statement after the
	// caller's query returned, and the caller may reuse its slice.
	args = append([]any{}, args...)
	return func() {
		r.mu.Lock()
		r.statements = append(r.statements, QueryStatement{
			SQL:      sql,
			Args:     args,
			Duration: time.Since(start),
		})
		r.mu.Unlock()
	}
}

func (r *sqlRecorder) snapshot() []QueryStatement {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]QueryStatement, len(r.statements))
	copy(out, r.statements)
	return out
}

// queryContext records the statement and its duration, then runs it.
func queryContext(ctx context.Context, db *sql.DB, sql string, args ...any) (*sql.Rows, error) {
	finish := recordQuery(ctx, sql, args)
	rows, err := db.QueryContext(ctx, sql, args...)
	finish()
	return rows, err
}

// queryRowContext records the statement and the time to obtain the row handle.
func queryRowContext(ctx context.Context, db *sql.DB, sql string, args ...any) *sql.Row {
	finish := recordQuery(ctx, sql, args)
	row := db.QueryRowContext(ctx, sql, args...)
	finish()
	return row
}
