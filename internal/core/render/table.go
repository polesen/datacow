package render

import (
	"io"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

var _ dataset.RowSink = (*tableWriter)(nil)

// tableWriter buffers rows so it can pad every column to its widest cell. It
// pads by display width rather than rune count, which keeps CJK and emoji cells
// aligned.
type tableWriter struct {
	w     io.Writer
	names []string
	rows  []map[string]any
	done  bool
}

func (t *tableWriter) Columns(cols []db.Column) error {
	t.names = make([]string, len(cols))
	for i, c := range cols {
		t.names[i] = c.Name
	}
	return nil
}

func (t *tableWriter) Row(row map[string]any) error {
	t.rows = append(t.rows, row)
	return nil
}

func (t *tableWriter) Finish() error {
	if t.done {
		return nil
	}
	t.done = true

	names := keysFor(t.names, t.rows)
	if len(names) == 0 {
		return nil
	}

	cells := make([][]string, len(t.rows))
	for r, row := range t.rows {
		cells[r] = make([]string, len(names))
		for c, name := range names {
			value, ok := row[name]
			if !ok {
				continue
			}
			cells[r][c] = textValue(value)
		}
	}
	return WriteTable(t.w, names, cells)
}

// WriteTable writes headers and rows as a width-aligned table. It is the only
// table layout in the codebase: the dataset writer above and the schema
// commands both go through it. Each cell is escaped so one value stays on one
// line and columns keep their alignment.
func WriteTable(w io.Writer, headers []string, rows [][]string) error {
	if len(headers) == 0 {
		return nil
	}

	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = runewidth.StringWidth(header)
	}
	cells := make([][]string, len(rows))
	for r, row := range rows {
		cells[r] = make([]string, len(headers))
		for c := 0; c < len(headers) && c < len(row); c++ {
			cells[r][c] = escapeCell(row[c])
			widths[c] = max(widths[c], runewidth.StringWidth(cells[r][c]))
		}
	}

	var b strings.Builder
	writeLine(&b, headers, widths)
	separators := make([]string, len(headers))
	for i, width := range widths {
		separators[i] = strings.Repeat("-", width)
	}
	writeLine(&b, separators, widths)
	for _, row := range cells {
		writeLine(&b, row, widths)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// escapeCell keeps one value on one line so the table stays aligned.
func escapeCell(s string) string {
	if !strings.ContainsAny(s, "\n\r\t") {
		return s
	}
	return strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s)
}

// writeLine pads each cell to its column width and trims the trailing spaces.
func writeLine(b *strings.Builder, cells []string, widths []int) {
	parts := make([]string, len(cells))
	for i, cell := range cells {
		parts[i] = cell + strings.Repeat(" ", widths[i]-runewidth.StringWidth(cell))
	}
	b.WriteString(strings.TrimRight(strings.Join(parts, "  "), " "))
	b.WriteByte('\n')
}
