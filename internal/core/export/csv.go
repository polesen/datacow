package export

import (
	"encoding/csv"
	"fmt"
	"io"

	"github.com/polesen/datacow/internal/core/db"
)

// csvWriter writes a header then one record per row. Setting comma to a tab
// produces TSV from the same code; both are quoted by encoding/csv's rules.
type csvWriter struct {
	w     *csv.Writer
	names []string
}

func newCSVWriter(w io.Writer, comma rune) *csvWriter {
	cw := csv.NewWriter(w)
	cw.Comma = comma
	return &csvWriter{w: cw}
}

func (c *csvWriter) Columns(cols []db.Column) error {
	c.names = make([]string, len(cols))
	for i, col := range cols {
		c.names[i] = col.Name
	}
	return c.w.Write(c.names)
}

func (c *csvWriter) Row(row map[string]any) error {
	record := make([]string, len(c.names))
	for i, col := range c.names {
		record[i] = csvValue(row[col])
	}
	return c.w.Write(record)
}

// Finish flushes buffered records and reports the first write error.
func (c *csvWriter) Finish() error {
	c.w.Flush()
	return c.w.Error()
}

// csvValue renders one cell. Values are written as-is, so text that looks like a
// spreadsheet formula keeps its leading =, +, -, or @. Neutralising it would
// change the data for every reader to protect one of them.
func csvValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}
