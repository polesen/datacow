package db

import (
	"database/sql"
	"errors"
)

// ErrStreamUnsupported reports that a client cannot stream query results.
// A wrapper such as LoggingClient returns it when the client it wraps does
// not implement RowStreamer, so callers can fall back.
var ErrStreamUnsupported = errors.New("query streaming not supported")

var _ RowStream = (*sqlRowStream)(nil)

// sqlRowStream wraps *sql.Rows, which steps one row at a time on demand for
// every driver here. Holding it open pins one pooled connection until Close.
type sqlRowStream struct {
	rows    *sql.Rows
	cols    []string
	row     map[string]any
	scanErr error
	closed  bool
}

func newSQLRowStream(rows *sql.Rows) (*sqlRowStream, error) {
	cols, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return nil, err
	}
	return &sqlRowStream{rows: rows, cols: cols}, nil
}

func (s *sqlRowStream) Columns() []string { return s.cols }

func (s *sqlRowStream) Next() bool {
	if !s.rows.Next() {
		return false
	}
	vals := make([]any, len(s.cols))
	ptrs := make([]any, len(s.cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := s.rows.Scan(ptrs...); err != nil {
		s.scanErr = err
		return false
	}
	row := make(map[string]any, len(s.cols))
	for i, col := range s.cols {
		row[col] = vals[i]
	}
	s.row = row
	return true
}

func (s *sqlRowStream) Row() map[string]any { return s.row }

func (s *sqlRowStream) Err() error {
	if s.scanErr != nil {
		return s.scanErr
	}
	return s.rows.Err()
}

func (s *sqlRowStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.rows.Close()
}

// collectStream drains a stream and returns the rows, or nil with the
// stream error when iteration failed. An empty result stays nil, matching
// the drivers' Query.
func collectStream(stream RowStream) ([]map[string]any, error) {
	var result []map[string]any
	for stream.Next() {
		result = append(result, stream.Row())
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
