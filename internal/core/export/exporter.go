package export

import (
	"context"
	"fmt"
	"io"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

// progressEvery is how many rows are written between progress callbacks.
const progressEvery = 500

type Format string

const (
	FormatCSV   Format = "csv"
	FormatTSV   Format = "tsv"
	FormatExcel Format = "xlsx"
)

// ParseFormat validates an export format name.
func ParseFormat(name string) (Format, error) {
	switch Format(name) {
	case FormatCSV, FormatTSV, FormatExcel:
		return Format(name), nil
	default:
		return "", fmt.Errorf("unknown export format %q (use csv, tsv, or xlsx)", name)
	}
}

// writer renders a dataset stream. Finish writes any format framing and must be
// called once after the last row.
type writer interface {
	dataset.RowSink
	Finish() error
}

type Exporter struct {
	executor *dataset.Executor
}

func NewExporter(executor *dataset.Executor) *Exporter {
	return &Exporter{executor: executor}
}

// Export writes all rows matching opts to path. progressFn receives the running
// row count while the export runs and once at the end; pass nil to skip progress
// reporting. A failed export removes the partial file.
func (e *Exporter) Export(ctx context.Context, ds dataset.Dataset, opts dataset.QueryOptions, format Format, path string, progressFn func(int)) error {
	return e.ExportFile(ctx, ds, opts, format, path, nil, progressFn)
}

// ExportFile is Export with a row limit. It writes through WriteFileAtomic, so
// a failure or a cancel leaves an existing destination untouched and two
// overlapping exports cannot mix their rows in one file.
func (e *Exporter) ExportFile(ctx context.Context, ds dataset.Dataset, opts dataset.QueryOptions, format Format, path string, limit *int, progressFn func(int)) error {
	if _, err := ParseFormat(string(format)); err != nil {
		return err
	}
	return WriteFileAtomic(path, func(w io.Writer) error {
		return e.ExportTo(ctx, ds, opts, format, w, limit, progressFn)
	})
}

// ExportTo writes every row matching opts to w. limit caps the row count; nil
// means no cap. It owns no file and leaves the writer open, so a caller can
// direct one format to stdout or a file.
func (e *Exporter) ExportTo(ctx context.Context, ds dataset.Dataset, opts dataset.QueryOptions, format Format, w io.Writer, limit *int, progressFn func(int)) error {
	sink, err := newWriter(format, w)
	if err != nil {
		return err
	}
	progress := &countingSink{ctx: ctx, sink: sink, progressFn: progressFn}
	if err := e.executor.Stream(ctx, ds, opts, limit, progress); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if progressFn != nil {
		progressFn(progress.rows)
	}
	return sink.Finish()
}

// newWriter picks the sink for a format. CSV and TSV share one implementation.
func newWriter(format Format, w io.Writer) (writer, error) {
	switch format {
	case FormatCSV:
		return newCSVWriter(w, ','), nil
	case FormatTSV:
		return newCSVWriter(w, '\t'), nil
	case FormatExcel:
		return newExcelWriter(w), nil
	default:
		return nil, fmt.Errorf("unknown format %q", format)
	}
}

// countingSink counts rows for progress and stops the export when the context is
// cancelled, so an interrupted export does not write the rest of the rows.
type countingSink struct {
	ctx        context.Context
	sink       writer
	progressFn func(int)
	rows       int
}

func (c *countingSink) Columns(cols []db.Column) error {
	return c.sink.Columns(cols)
}

func (c *countingSink) Row(row map[string]any) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	if err := c.sink.Row(row); err != nil {
		return err
	}
	c.rows++
	if c.progressFn != nil && c.rows%progressEvery == 0 {
		c.progressFn(c.rows)
	}
	return nil
}
