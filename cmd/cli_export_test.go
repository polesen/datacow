package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/export"
)

// assertJSONLines reads data as one JSON object per line and checks the count.
func assertJSONLines(t *testing.T, data []byte, want int) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	got := 0
	for {
		var row map[string]any
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("line %d is not JSON: %v\n%s", got+1, err, data)
		}
		got++
	}
	if got != want {
		t.Fatalf("json lines = %d, want %d\n%s", got, want, data)
	}
}

// noTempSiblings fails when an export leaves its write-temp file in dir.
func noTempSiblings(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", filepath.Join(dir, entry.Name()))
		}
	}
}

// AC: an interrupted --export removes the partial file and exits non-zero.
func TestAC_CLI05_InterruptedExportRemovesPartialFile(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)

	path := filepath.Join(t.TempDir(), "interrupted.csv")
	const previous = "previous export\n"
	if err := os.WriteFile(path, []byte(previous), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	exportProgressHook = func(int) { cancel() }
	t.Cleanup(func() { exportProgressHook = nil })

	var out, errOut bytes.Buffer
	root := newRootCommand()
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{
		"query", "events", "--export", path, "--sort", "id",
		"--config", configPath, "--connection-string", dsn,
	})

	err := root.ExecuteContext(ctx)
	if err == nil {
		t.Fatal("expected the interrupted export to fail")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if code := exitCode(err); code != exitRuntime {
		t.Fatalf("exit code = %d, want %d", code, exitRuntime)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("existing destination was removed: %v", readErr)
	}
	if string(data) != previous {
		t.Fatalf("destination = %q, want the previous bytes untouched", data)
	}
	noTempSiblings(t, filepath.Dir(path))
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing", out.String())
	}
	if strings.Contains(errOut.String(), "exported") {
		t.Fatalf("progress line on stderr: %q", errOut.String())
	}
}

// AC: CSV from the CLI is byte-identical to the TUI exporter for the same
// dataset and filters.
func TestAC_CLI06_CSVParityWithExporter(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)

	args := []string{
		"query", "notes", "-o", "csv",
		"--filter", "id>=2", "--filter", "id<=9", "--sort", "id",
		"--config", configPath, "--connection-string", dsn,
	}
	stdout, stderr, err := runCLI(t, args...)
	if err != nil {
		t.Fatalf("query: %v\n%s", err, stderr)
	}

	client, err := db.Connect(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	opts := dataset.QueryOptions{
		Filters: []dataset.Filter{
			{Column: "id", Operator: ">=", Value: "2"},
			{Column: "id", Operator: "<=", Value: "9"},
		},
		Sort: []dataset.Sort{{Column: "id"}},
	}
	path := filepath.Join(t.TempDir(), "tui.csv")
	exporter := export.NewExporter(dataset.NewExecutor(client))
	if err := exporter.Export(context.Background(), dataset.Dataset{Name: "notes", Table: "notes"}, opts, export.FormatCSV, path, nil); err != nil {
		t.Fatalf("exporter: %v", err)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal([]byte(stdout), want) {
		t.Fatalf("csv differs\ncli:      %q\nexporter: %q", stdout, want)
	}
	if !strings.Contains(stdout, `"with ""quote"""`) {
		t.Fatalf("parity fixture did not exercise quoting:\n%s", stdout)
	}
}

func TestQueryCSVAndTSVToStdout(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)
	base := []string{"query", "notes", "--sort", "id", "--config", configPath, "--connection-string", dsn}

	t.Run("csv", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"-o", "csv"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		records, err := csv.NewReader(strings.NewReader(stdout)).ReadAll()
		if err != nil {
			t.Fatalf("read csv: %v", err)
		}
		if len(records) != 11 {
			t.Fatalf("records = %d, want header + 10 rows", len(records))
		}
		if got := records[6][1]; got != "=1+1" {
			t.Errorf("formula-like value = %q, want it preserved", got)
		}
	})

	t.Run("uppercase format", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"-o", "CSV", "--limit", "1"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if !strings.HasPrefix(stdout, "id,body\n") {
			t.Fatalf("uppercase format did not produce csv:\n%s", stdout)
		}
	})

	t.Run("tsv", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"-o", "tsv"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		reader := csv.NewReader(strings.NewReader(stdout))
		reader.Comma = '\t'
		records, err := reader.ReadAll()
		if err != nil {
			t.Fatalf("read tsv: %v", err)
		}
		if len(records) != 11 {
			t.Fatalf("records = %d, want header + 10 rows", len(records))
		}
		if got := records[5][1]; got != "tab\tsep" {
			t.Errorf("tab value = %q", got)
		}
		if got := records[4][1]; got != "line\nbreak" {
			t.Errorf("newline value = %q", got)
		}
	})

	t.Run("xlsx to stdout is binary", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"-o", "xlsx", "--limit", "1"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if !strings.HasPrefix(stdout, "PK") {
			t.Fatalf("stdout does not look like a workbook: %q", stdout[:min(len(stdout), 8)])
		}
	})
}

// A file format is never capped on a terminal; a truncated CSV would be a
// broken file.
func TestQueryCSVOnTerminalHasNoCap(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, true)

	stdout, stderr, err := runCLI(t, "query", "events", "-o", "csv",
		"--config", configPath, "--connection-string", dsn)
	if err != nil {
		t.Fatalf("query: %v\n%s", err, stderr)
	}
	if lines := strings.Count(stdout, "\n"); lines != 1201 {
		t.Fatalf("lines = %d, want header + 1200 rows", lines)
	}
}

func TestQueryExportFile(t *testing.T) {
	dsn, configPath := writeCLIFixture(t)
	setTerminal(t, false)
	base := []string{"query", "users", "--sort", "id", "--config", configPath, "--connection-string", dsn}

	t.Run("xlsx read back", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "users.xlsx")
		stdout, stderr, err := runCLI(t, append([]string{"--export", path, "--columns", "id,name", "--limit", "2"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want nothing", stdout)
		}
		f, err := excelize.OpenFile(path)
		if err != nil {
			t.Fatalf("open xlsx: %v", err)
		}
		defer func() { _ = f.Close() }()
		rows, err := f.GetRows(f.GetSheetName(0))
		if err != nil {
			t.Fatalf("read rows: %v", err)
		}
		want := [][]string{{"id", "name"}, {"1", "Alice"}, {"2", "Bob"}}
		if len(rows) != len(want) {
			t.Fatalf("rows = %v, want %v", rows, want)
		}
		for i := range want {
			if strings.Join(rows[i], "|") != strings.Join(want[i], "|") {
				t.Errorf("row %d = %v, want %v", i, rows[i], want[i])
			}
		}
	})

	t.Run("csv extension", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "users.csv")
		_, stderr, err := runCLI(t, append([]string{"--export", path}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "id,name,city,email\n") {
			t.Fatalf("csv header:\n%s", data)
		}
		if !strings.Contains(string(data), "\n1,Alice,東京,alice@example.com\n") {
			t.Fatalf("csv row:\n%s", data)
		}
		noTempSiblings(t, filepath.Dir(path))
	})

	t.Run("tsv extension", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "users.tsv")
		_, stderr, err := runCLI(t, append([]string{"--export", path}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "id\tname\tcity\temail\n") {
			t.Fatalf("tsv header:\n%q", data)
		}
	})

	t.Run("explicit format wins over extension", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "users.out")
		_, stderr, err := runCLI(t, append([]string{"--export", path, "-o", "csv", "--limit", "1"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "id,name,city,email\n") {
			t.Fatalf("file is not csv:\n%s", data)
		}
	})

	t.Run("empty path is usage", func(t *testing.T) {
		stdout, stderr, err := runCLI(t, append([]string{"--export", ""}, base...)...)
		if err == nil {
			t.Fatal("expected a usage error")
		}
		if code := exitCode(err); code != exitUsage {
			t.Fatalf("exit code = %d, want %d", code, exitUsage)
		}
		if !strings.Contains(stderr, "empty path") {
			t.Fatalf("stderr:\n%s", stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want nothing", stdout)
		}
	})

	t.Run("unknown extension is usage", func(t *testing.T) {
		_, stderr, err := runCLI(t, append([]string{"--export", "out.dat"}, base...)...)
		if err == nil {
			t.Fatal("expected a usage error")
		}
		if code := exitCode(err); code != exitUsage {
			t.Fatalf("exit code = %d, want %d", code, exitUsage)
		}
		if !strings.Contains(stderr, "cannot infer") {
			t.Fatalf("stderr:\n%s", stderr)
		}
		if !strings.Contains(stderr, "table, json, jsonl, csv, tsv, or xlsx") {
			t.Fatalf("stderr does not list the formats:\n%s", stderr)
		}
	})

	t.Run("table format", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "users.txt")
		stdout, stderr, err := runCLI(t, append([]string{"--export", path, "-o", "table", "--limit", "2"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want nothing", stdout)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "id  name") {
			t.Fatalf("not a table:\n%s", data)
		}
		if !strings.Contains(string(data), "Alice") {
			t.Fatalf("table has no rows:\n%s", data)
		}
		noTempSiblings(t, filepath.Dir(path))
	})

	// The user command that prompted this fix: a JSONL file named by --export,
	// with -o choosing the format.
	t.Run("jsonl explicit format", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out-file.jsonl")
		stdout, stderr, err := runCLI(t, append([]string{
			"--columns", "id,email", "--limit", "1", "--export", path, "-o", "jsonl",
		}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want nothing", stdout)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		assertJSONLines(t, data, 1)
		noTempSiblings(t, filepath.Dir(path))
	})

	t.Run("jsonl inferred", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out.jsonl")
		_, stderr, err := runCLI(t, append([]string{"--export", path, "--limit", "2"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		assertJSONLines(t, data, 2)
	})

	t.Run("json inferred", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out.json")
		_, stderr, err := runCLI(t, append([]string{"--export", path, "--limit", "2"}, base...)...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var rows []map[string]any
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatalf("not a JSON array: %v\n%s", err, data)
		}
		if len(rows) != 2 {
			t.Fatalf("rows = %d, want 2", len(rows))
		}
	})

	t.Run("failed render export keeps destination", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "out.jsonl")
		previous := "previous export\n"
		if err := os.WriteFile(path, []byte(previous), 0o644); err != nil {
			t.Fatal(err)
		}
		_, stderr, err := runCLI(t, "query", "broken", "--export", path, "-o", "jsonl",
			"--config", configPath, "--connection-string", dsn)
		if err == nil {
			t.Fatal("expected the query to fail")
		}
		if code := exitCode(err); code != exitRuntime {
			t.Fatalf("exit code = %d, want %d", code, exitRuntime)
		}
		if !strings.Contains(stderr, "no_such_table") {
			t.Fatalf("stderr:\n%s", stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("destination was removed: %v", err)
		}
		if string(data) != previous {
			t.Fatalf("destination = %q, want the previous bytes", data)
		}
		noTempSiblings(t, dir)
	})

	t.Run("unknown format is usage", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out.csv")
		_, _, err := runCLI(t, append([]string{"--export", path, "-o", "yaml"}, base...)...)
		if err == nil || exitCode(err) != exitUsage {
			t.Fatalf("err = %v, want usage", err)
		}
	})
}

func TestReportExport(t *testing.T) {
	previous := stderrIsTerminal
	t.Cleanup(func() { stderrIsTerminal = previous })

	var buf bytes.Buffer
	stderrIsTerminal = func() bool { return true }
	reportExport(&buf, "out.csv", 7)
	if buf.String() != "exported 7 rows to out.csv\n" {
		t.Fatalf("terminal line = %q", buf.String())
	}

	buf.Reset()
	stderrIsTerminal = func() bool { return false }
	reportExport(&buf, "out.csv", 7)
	if buf.Len() != 0 {
		t.Fatalf("piped stderr = %q, want nothing", buf.String())
	}
}

func TestExportOutputFormat(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		output    string
		outputSet bool
		want      outputFormat
		wantCode  int
	}{
		{name: "csv extension", path: "out.csv", want: outputFormat(export.FormatCSV)},
		{name: "tsv extension", path: "out.tsv", want: outputFormat(export.FormatTSV)},
		{name: "xlsx extension", path: "out.xlsx", want: outputFormat(export.FormatExcel)},
		{name: "json extension", path: "out.json", want: outputFormat("json")},
		{name: "jsonl extension", path: "out.jsonl", want: outputFormat("jsonl")},
		{name: "ndjson extension", path: "out.ndjson", want: outputFormat("jsonl")},
		{name: "uppercase extension", path: "OUT.CSV", want: outputFormat(export.FormatCSV)},
		{name: "uppercase tsv extension", path: "OUT.TSV", want: outputFormat(export.FormatTSV)},
		{name: "uppercase jsonl extension", path: "OUT.JSONL", want: outputFormat("jsonl")},
		{name: "explicit format", path: "out.dat", output: "xlsx", outputSet: true, want: outputFormat(export.FormatExcel)},
		{name: "uppercase explicit format", path: "out.dat", output: "XLSX", outputSet: true, want: outputFormat(export.FormatExcel)},
		{name: "explicit table", path: "out.dat", output: "table", outputSet: true, want: outputFormat("table")},
		{name: "explicit json", path: "out.csv", output: "json", outputSet: true, want: outputFormat("json")},
		{name: "explicit jsonl wins over extension", path: "out.csv", output: "jsonl", outputSet: true, want: outputFormat("jsonl")},
		{name: "unknown extension", path: "out.dat", wantCode: exitUsage},
		{name: "unknown format", path: "out.csv", output: "yaml", outputSet: true, wantCode: exitUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := exportOutputFormat(tt.path, tt.output, tt.outputSet)
			if tt.wantCode != 0 {
				if err == nil || exitCode(err) != tt.wantCode {
					t.Fatalf("err = %v, want exit %d", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("exportOutputFormat: %v", err)
			}
			if got != tt.want {
				t.Errorf("format = %q, want %q", got, tt.want)
			}
		})
	}
}
