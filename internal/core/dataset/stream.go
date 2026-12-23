package dataset

import (
	"context"
	"errors"
	"fmt"

	"github.com/polesen/datacow/internal/core/db"
)

// streamPageSize is the fallback page size for clients that cannot stream.
// Real drivers stream one query row by row, so production never pages.
const streamPageSize = 500

// RowSink receives a streamed dataset. Columns is called once before any row;
// Row is called once per row in query order.
type RowSink interface {
	Columns(cols []db.Column) error
	Row(row map[string]any) error
}

// Stream delivers every row matching opts to sink, skipping the COUNT query.
// When the client can stream, one query is opened and its rows are read as
// they arrive; the limit is a bound LIMIT argument, never interpolated.
// Clients without streaming fall back to paginated queries, which re-execute
// per page. opts.Page and opts.PageSize are ignored. limit caps the rows
// delivered; nil means no cap. progress may be nil.
func (e *Executor) Stream(ctx context.Context, ds Dataset, opts QueryOptions, limit *int, sink RowSink, progress ProgressFunc) error {
	if limit != nil && *limit < 0 {
		return fmt.Errorf("stream: negative limit")
	}
	if streamer, ok := e.client.(db.RowStreamer); ok {
		handled, err := e.streamOnce(ctx, streamer, ds, opts, limit, sink, progress)
		if handled {
			return err
		}
	}
	return e.streamPaged(ctx, ds, opts, limit, sink, progress)
}

// streamOnce runs the single-query path. handled is false only when the
// streamer reports it cannot stream, so the caller falls back to paging.
func (e *Executor) streamOnce(ctx context.Context, streamer db.RowStreamer, ds Dataset, opts QueryOptions, limit *int, sink RowSink, progress ProgressFunc) (handled bool, err error) {
	emitProgress(progress, Progress{Phase: PhaseQuerying, Rows: 0})
	prep, err := e.prepare(ctx, ds, opts)
	if err != nil {
		return true, err
	}

	args := make([]any, len(prep.args), len(prep.args)+1)
	copy(args, prep.args)
	selectSQL := "SELECT " + prep.selectCols + " FROM " + prep.from + prep.where + prep.order
	if limit != nil {
		selectSQL += " LIMIT " + e.client.Placeholder(len(args)+1)
		args = append(args, *limit)
	}

	stream, err := streamer.QueryStream(ctx, selectSQL, args...)
	if err != nil {
		if errors.Is(err, db.ErrStreamUnsupported) {
			return false, nil
		}
		return true, err
	}
	// Closing releases the pooled connection the stream holds. A close
	// error surfaces only when nothing failed first.
	defer func() {
		if cerr := stream.Close(); cerr != nil && err == nil {
			err = cerr
		}
		handled = true
	}()

	if err := sink.Columns(prep.resultCols); err != nil {
		return true, err
	}

	var delivered int64
	for {
		emitProgress(progress, Progress{Phase: PhaseQuerying, Rows: delivered})
		if !stream.Next() {
			break
		}
		if limit != nil && delivered >= int64(*limit) {
			break
		}
		emitProgress(progress, Progress{Phase: PhaseWriting, Rows: delivered + 1})
		if err := ctx.Err(); err != nil {
			return true, err
		}
		if err := sink.Row(stream.Row()); err != nil {
			return true, err
		}
		delivered++
	}
	if err := stream.Err(); err != nil {
		return true, fmt.Errorf("stream: %w", err)
	}
	return true, nil
}

// streamPaged is the fallback for clients that cannot stream: it pages
// through Query with SkipCount, so the cost follows the rows delivered.
func (e *Executor) streamPaged(ctx context.Context, ds Dataset, opts QueryOptions, limit *int, sink RowSink, progress ProgressFunc) error {
	opts.SkipCount = true
	opts.OnlyCount = false
	opts.PageSize = streamPageSize
	if limit != nil && *limit < opts.PageSize {
		opts.PageSize = *limit
	}

	delivered := 0
	for page := 1; ; page++ {
		opts.Page = page
		emitProgress(progress, Progress{Phase: PhaseQuerying, Rows: int64(delivered)})
		result, err := e.Query(ctx, ds, opts)
		if err != nil {
			return fmt.Errorf("stream page %d: %w", page, err)
		}
		if page == 1 {
			if err := sink.Columns(result.Columns); err != nil {
				return err
			}
		}
		for _, row := range result.Rows {
			if limit != nil && delivered >= *limit {
				return nil
			}
			emitProgress(progress, Progress{Phase: PhaseWriting, Rows: int64(delivered + 1)})
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := sink.Row(row); err != nil {
				return err
			}
			delivered++
		}
		if limit != nil && delivered >= *limit {
			return nil
		}
		if !result.HasMore {
			return nil
		}
	}
}
