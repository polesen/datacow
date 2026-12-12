package dataset

import (
	"context"
	"fmt"

	"github.com/polesen/datacow/internal/core/db"
)

// streamPageSize is the number of rows fetched per page while streaming. It is
// larger than the TUI page size because no one is watching a page at a time.
const streamPageSize = 500

// RowSink receives a streamed dataset. Columns is called once before any row;
// Row is called once per row in query order.
type RowSink interface {
	Columns(cols []db.Column) error
	Row(row map[string]any) error
}

// Stream pages through the dataset and feeds every row to sink. It skips the
// COUNT query and stops when the executor reports no further page, so the cost
// follows the rows delivered rather than the size of the table.
//
// Stream owns pagination: opts.Page and opts.PageSize are ignored. limit caps
// the number of rows delivered; nil means no cap.
func (e *Executor) Stream(ctx context.Context, ds Dataset, opts QueryOptions, limit *int, sink RowSink) error {
	if limit != nil && *limit < 0 {
		return fmt.Errorf("stream: negative limit")
	}
	opts.SkipCount = true
	opts.OnlyCount = false
	opts.PageSize = streamPageSize
	if limit != nil && *limit < opts.PageSize {
		opts.PageSize = *limit
	}

	delivered := 0
	for page := 1; ; page++ {
		opts.Page = page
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
