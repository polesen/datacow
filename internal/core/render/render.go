// Package render writes dataset rows to stdout-friendly formats without any
// terminal or TUI dependency.
package render

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/polesen/datacow/internal/core/dataset"
)

// Format identifies an output format.
type Format string

const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"
	FormatJSONL Format = "jsonl"
)

// ParseFormat validates an output format name.
func ParseFormat(name string) (Format, error) {
	switch Format(name) {
	case FormatTable, FormatJSON, FormatJSONL:
		return Format(name), nil
	default:
		return "", fmt.Errorf("unknown output format %q (use table, json, or jsonl)", name)
	}
}

// Writer renders a dataset stream. Finish flushes any format framing and must
// be called once after the last row.
type Writer interface {
	dataset.RowSink
	Finish() error
}

// New returns a Writer for format.
func New(format Format, w io.Writer) (Writer, error) {
	switch format {
	case FormatTable:
		return &tableWriter{w: w}, nil
	case FormatJSON:
		return &jsonWriter{w: w}, nil
	case FormatJSONL:
		return &jsonlWriter{w: w}, nil
	default:
		return nil, fmt.Errorf("unknown output format %q", format)
	}
}

// JSONValue converts a database value into one encoding/json represents with
// the type the data actually has. Bytes that are not UTF-8 would otherwise be
// base64-encoded by encoding/json anyway; doing it here keeps the rule visible.
func JSONValue(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.Format(time.RFC3339)
	case []byte:
		if utf8.Valid(x) {
			return string(x)
		}
		return base64.StdEncoding.EncodeToString(x)
	default:
		return v
	}
}

// textValue renders a value for a table cell.
func textValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case time.Time:
		return x.Format(time.RFC3339)
	case []byte:
		if utf8.Valid(x) {
			return string(x)
		}
		return base64.StdEncoding.EncodeToString(x)
	case string:
		return x
	default:
		return fmt.Sprint(x)
	}
}

// keysFor returns the column names to use, falling back to the sorted union of
// row keys when the driver reported no column metadata.
func keysFor(names []string, rows []map[string]any) []string {
	if len(names) > 0 {
		return names
	}
	seen := make(map[string]bool)
	var out []string
	for _, row := range rows {
		for k := range row {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}

// writeObject writes one JSON object with keys in the given order. encoding/json
// sorts map keys, so ordered output needs the object assembled by hand.
func writeObject(w io.Writer, keys []string, row map[string]any) error {
	buf := make([]byte, 0, 64)
	buf = append(buf, '{')
	for i, key := range keys {
		if i > 0 {
			buf = append(buf, ',')
		}
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return err
		}
		encodedValue, err := json.Marshal(JSONValue(row[key]))
		if err != nil {
			return fmt.Errorf("encode column %q: %w", key, err)
		}
		buf = append(buf, encodedKey...)
		buf = append(buf, ':')
		buf = append(buf, encodedValue...)
	}
	buf = append(buf, '}')
	_, err := w.Write(buf)
	return err
}
