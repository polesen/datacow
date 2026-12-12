package render

import (
	"io"
	"sort"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

var (
	_ dataset.RowSink = (*jsonWriter)(nil)
	_ dataset.RowSink = (*jsonlWriter)(nil)
)

// jsonWriter writes a single array of row objects.
type jsonWriter struct {
	w     io.Writer
	names []string
	wrote bool
	done  bool
}

func (j *jsonWriter) Columns(cols []db.Column) error {
	j.names = make([]string, len(cols))
	for i, c := range cols {
		j.names[i] = c.Name
	}
	return nil
}

func (j *jsonWriter) Row(row map[string]any) error {
	keys := j.keys(row)
	prefix := "[\n  "
	if j.wrote {
		prefix = ",\n  "
	}
	j.wrote = true
	if _, err := io.WriteString(j.w, prefix); err != nil {
		return err
	}
	return writeObject(j.w, keys, row)
}

func (j *jsonWriter) keys(row map[string]any) []string {
	if len(j.names) > 0 {
		return j.names
	}
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (j *jsonWriter) Finish() error {
	if j.done {
		return nil
	}
	j.done = true
	if !j.wrote {
		_, err := io.WriteString(j.w, "[]\n")
		return err
	}
	_, err := io.WriteString(j.w, "\n]\n")
	return err
}

// jsonlWriter writes one JSON object per line.
type jsonlWriter struct {
	w     io.Writer
	names []string
}

func (j *jsonlWriter) Columns(cols []db.Column) error {
	j.names = make([]string, len(cols))
	for i, c := range cols {
		j.names[i] = c.Name
	}
	return nil
}

func (j *jsonlWriter) Row(row map[string]any) error {
	keys := j.names
	if len(keys) == 0 {
		keys = make([]string, 0, len(row))
		for k := range row {
			keys = append(keys, k)
		}
		sort.Strings(keys)
	}
	if err := writeObject(j.w, keys, row); err != nil {
		return err
	}
	_, err := io.WriteString(j.w, "\n")
	return err
}

func (j *jsonlWriter) Finish() error { return nil }
