package export_test

import (
	"encoding/csv"
	"os"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/export"
)

// writeRows exports rows in one format and returns the file contents.
func writeRows(t *testing.T, rows []map[string]any, format export.Format, name string) string {
	t.Helper()
	path := exportOnce(t, rows, format, name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TSV uses the CSV writer with a tab delimiter, so tabs, newlines, quotes, and
// the delimiter itself are quoted while commas are left alone.
func TestTSVExportEscaping(t *testing.T) {
	values := []string{
		"plain",
		"with\t tab",
		"line\nbreak",
		`with "quote"`,
		"comma, stays",
		"=1+1",
	}

	rows := make([]map[string]any, len(values))
	for i, value := range values {
		rows[i] = map[string]any{"id": i, "value": value}
	}
	data := writeRows(t, rows, export.FormatTSV, "escape.tsv")

	if !strings.HasPrefix(data, "id\tvalue\n") {
		t.Fatalf("header:\n%q", data)
	}
	if !strings.Contains(data, "4\tcomma, stays\n") {
		t.Errorf("a comma should not be quoted in TSV:\n%q", data)
	}
	if !strings.Contains(data, "1\t\"with\t tab\"\n") {
		t.Errorf("a tab should be quoted:\n%q", data)
	}

	reader := csv.NewReader(strings.NewReader(data))
	reader.Comma = '\t'
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("read tsv: %v", err)
	}
	if len(records) != len(values)+1 {
		t.Fatalf("records = %d, want %d", len(records), len(values)+1)
	}
	for i, value := range values {
		if records[i+1][1] != value {
			t.Errorf("row %d = %q, want %q", i, records[i+1][1], value)
		}
	}
}

// The TUI export writes values as they are, so a formula-like prefix survives
// the round trip. Neutralising it would change the data for every reader.
func TestCSVExportPreservesFormulaPrefixes(t *testing.T) {
	values := []string{"=1+1", "+1", "-1", "@ref"}

	rows := make([]map[string]any, len(values))
	for i, value := range values {
		rows[i] = map[string]any{"id": i, "value": value}
	}
	data := writeRows(t, rows, export.FormatCSV, "formula.csv")

	for _, value := range values {
		want := value + "\n"
		if !strings.Contains(data, want) {
			t.Errorf("value %q not preserved:\n%q", value, data)
		}
	}
}

func TestCSVExportNilAndBytes(t *testing.T) {
	rows := []map[string]any{
		{"id": 1, "value": nil},
		{"id": 2, "value": []byte("bytes \u2713")},
	}
	data := writeRows(t, rows, export.FormatCSV, "values.csv")
	if !strings.Contains(data, "1,\n") {
		t.Errorf("nil should write an empty cell:\n%q", data)
	}
	if !strings.Contains(data, "2,bytes \u2713\n") {
		t.Errorf("[]byte should write its text:\n%q", data)
	}
}
