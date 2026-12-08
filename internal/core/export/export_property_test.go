package export_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/quick"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/xuri/excelize/v2"
)

// exportClient is a db.Client backed by an in-memory result set.
type exportClient struct {
	columns []db.Column
	rows    []map[string]any
}

func (c *exportClient) Ping(context.Context) error                          { return nil }
func (c *exportClient) Close() error                                        { return nil }
func (c *exportClient) ListTables(context.Context) ([]db.TableEntry, error) { return nil, nil }
func (c *exportClient) Describe(context.Context, string) ([]db.Column, error) {
	return c.columns, nil
}

func (c *exportClient) ForeignKeys(context.Context, string) ([]db.ForeignKey, error) {
	return nil, nil
}

func (c *exportClient) Indexes(context.Context, string) ([]db.Index, error) {
	return nil, nil
}

func (c *exportClient) PrimaryKeyColumns(context.Context, string) ([]string, error) {
	return nil, nil
}
func (c *exportClient) Placeholder(n int) string { return fmt.Sprintf("$%d", n) }
func (c *exportClient) Dialect() db.Dialect      { return db.DialectPostgres }

func (c *exportClient) Query(_ context.Context, sql string, args ...any) ([]map[string]any, error) {
	if strings.Contains(sql, "COUNT(*)") {
		return []map[string]any{{"_dc_count": int64(len(c.rows))}}, nil
	}
	limit, offset := window(args)
	if offset > len(c.rows) {
		offset = len(c.rows)
	}
	end := offset + limit
	if end > len(c.rows) {
		end = len(c.rows)
	}
	return c.rows[offset:end], nil
}

func window(args []any) (limit, offset int) {
	if len(args) < 2 {
		return 0, 0
	}
	limit, _ = args[len(args)-2].(int)
	offset, _ = args[len(args)-1].(int)
	return limit, offset
}

func exportOnce(t *testing.T, rows []map[string]any, format export.Format, name string) string {
	t.Helper()
	client := &exportClient{
		columns: []db.Column{{Name: "id"}, {Name: "value"}},
		rows:    rows,
	}
	exp := export.NewExporter(dataset.NewExecutor(client))
	path := filepath.Join(t.TempDir(), name)
	if err := exp.Export(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{}, format, path, nil); err != nil {
		t.Fatalf("Export: %v", err)
	}
	return path
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	return records
}

func TestCSVExportRoundTrip(t *testing.T) {
	values := []string{
		"alpha",
		"with, comma",
		`with "quote"`,
		"line\nbreak",
		"line\r\nbreak",
		"unicode ✓",
		"=1+1",
		" + 2",
		"- 3",
		"@ 4",
		"",
		"  spaced  ",
	}

	for i, value := range values {
		records := readCSV(t, exportOnce(t,
			[]map[string]any{{"id": i, "value": value}},
			export.FormatCSV,
			"roundtrip.csv",
		))
		if len(records) != 2 {
			t.Fatalf("value %q: expected header + 1 row, got %d records", value, len(records))
		}
		want := strings.ReplaceAll(value, "\r\n", "\n")
		if records[1][1] != want {
			t.Errorf("value %q: read back %q", value, records[1][1])
		}
	}
}

func TestCSVExportProperty(t *testing.T) {
	property := func(raw string) bool {
		// The CSV reader normalizes \r\n to \n; drop \r from the generated input
		// so this property stays about quoting, commas and newlines.
		value := "dc" + strings.ReplaceAll(raw, "\r", "")
		records := readCSV(t, exportOnce(t,
			[]map[string]any{{"id": 0, "value": value}},
			export.FormatCSV,
			"property.csv",
		))
		return len(records) == 2 && records[1][1] == value
	}

	if err := quick.Check(property, &quick.Config{MaxCount: 200}); err != nil {
		t.Error(err)
	}
}

func TestExcelExportRoundTrip(t *testing.T) {
	values := []string{
		"alpha",
		"with, comma",
		`with "quote"`,
		"line\nbreak",
		"unicode ✓",
		"  spaced  ",
	}

	rows := make([]map[string]any, len(values))
	for i, value := range values {
		rows[i] = map[string]any{"id": i, "value": value}
	}
	path := exportOnce(t, rows, export.FormatExcel, "roundtrip.xlsx")

	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatalf("open xlsx: %v", err)
	}
	defer func() { _ = f.Close() }()
	got, err := f.GetRows(f.GetSheetName(0))
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	if len(got) != len(values)+1 {
		t.Fatalf("expected header + %d rows, got %d", len(values), len(got))
	}
	if got[0][1] != "value" {
		t.Errorf("header: got %q", got[0][1])
	}
	for i, value := range values {
		if got[i+1][1] != value {
			t.Errorf("row %d: got %q, want %q", i+1, got[i+1][1], value)
		}
	}
}

func TestCSVExportPaginatesAllRows(t *testing.T) {
	const rowCount = 1203
	rows := make([]map[string]any, rowCount)
	for i := range rows {
		rows[i] = map[string]any{"id": i, "value": i}
	}

	records := readCSV(t, exportOnce(t, rows, export.FormatCSV, "pages.csv"))
	if len(records) != rowCount+1 {
		t.Fatalf("expected %d records, got %d", rowCount+1, len(records))
	}
	if records[1][0] != "0" {
		t.Errorf("first data row: got %q", records[1][0])
	}
	if records[len(records)-1][0] != fmt.Sprintf("%d", rowCount-1) {
		t.Errorf("last data row: got %q", records[len(records)-1][0])
	}
}
