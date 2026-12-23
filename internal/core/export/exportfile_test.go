package export_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/polesen/datacow/internal/core/render"
)

// failingClient fails every query, so an export stops after the file is open.
type failingClient struct{ *exportClient }

func (failingClient) Query(context.Context, string, ...any) ([]map[string]any, error) {
	return nil, errors.New("query failed")
}

func rowsNamed(count int, prefix string) []map[string]any {
	rows := make([]map[string]any, count)
	for i := range rows {
		rows[i] = map[string]any{"id": i, "value": fmt.Sprintf("%s%d", prefix, i)}
	}
	return rows
}

// existingFile writes path with the bytes an earlier export would have left.
func existingFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != want {
		t.Fatalf("%s = %q, want %q", path, data, want)
	}
}

// noTempFile fails when the write-temp-then-rename leaves a temp file in the
// destination directory, whatever its unique suffix.
func noTempFile(t *testing.T, path string) {
	t.Helper()
	dir := filepath.Dir(path)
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

func exportFileOnce(t *testing.T, client db.Client, path string, limit *int, progressFn dataset.ProgressFunc) error {
	t.Helper()
	exporter := export.NewExporter(dataset.NewExecutor(client))
	return exporter.ExportFile(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{}, export.FormatCSV, path, limit, progressFn)
}

func exportReference(t *testing.T, rows []map[string]any) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reference.csv")
	client := &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rows}
	if err := exportFileOnce(t, client, path, nil, nil); err != nil {
		t.Fatalf("reference export: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExportFileReplacesDestinationOnSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	existingFile(t, path, "old export\n")

	client := &exportClient{
		columns: []db.Column{{Name: "id"}, {Name: "value"}},
		rows:    rowsNamed(1203, "v"),
	}
	if err := exportFileOnce(t, client, path, nil, nil); err != nil {
		t.Fatalf("ExportFile: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if !strings.HasPrefix(string(data), "id,value\n") {
		t.Fatalf("destination was not replaced:\n%s", data)
	}
	if lines := strings.Count(string(data), "\n"); lines != 1204 {
		t.Fatalf("lines = %d, want header + 1203 rows", lines)
	}
	noTempFile(t, path)
}

func TestExportFileKeepsDestinationOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	existingFile(t, path, "old export\n")

	client := failingClient{&exportClient{columns: []db.Column{{Name: "id"}}}}
	if err := exportFileOnce(t, client, path, nil, nil); err == nil {
		t.Fatal("expected the export to fail")
	}

	wantFile(t, path, "old export\n")
	noTempFile(t, path)
}

func TestExportFileKeepsDestinationOnCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	existingFile(t, path, "old export\n")

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	client := &exportClient{
		columns: []db.Column{{Name: "id"}, {Name: "value"}},
		rows:    rowsNamed(1203, "v"),
	}
	exporter := export.NewExporter(dataset.NewExecutor(client))
	err := exporter.ExportFile(ctx, dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{}, export.FormatCSV, path, nil, func(dataset.Progress) {
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	wantFile(t, path, "old export\n")
	noTempFile(t, path)
}

// Two exports to one destination in sequence: the second replaces the first,
// and neither leaves a temp file.
func TestExportFileTwiceToSameDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")

	first := &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rowsNamed(1203, "a")}
	if err := exportFileOnce(t, first, path, nil, nil); err != nil {
		t.Fatalf("first export: %v", err)
	}
	firstBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	second := &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rowsNamed(700, "b")}
	if err := exportFileOnce(t, second, path, nil, nil); err != nil {
		t.Fatalf("second export: %v", err)
	}
	secondBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("second export did not replace the first")
	}
	if lines := strings.Count(string(secondBytes), "\n"); lines != 701 {
		t.Fatalf("lines = %d, want header + 700 rows", lines)
	}
	noTempFile(t, path)
}

// startGate holds each client's first query until every client has reached it,
// so both exports have their temp files open before either can finish.
type startGate struct {
	mu        sync.Mutex
	remaining int
	open      chan struct{}
}

func newStartGate(n int) *startGate {
	return &startGate{remaining: n, open: make(chan struct{})}
}

func (g *startGate) arrive() {
	g.mu.Lock()
	g.remaining--
	if g.remaining == 0 {
		close(g.open)
	}
	g.mu.Unlock()
	<-g.open
}

type gatedClient struct {
	*exportClient
	gate *startGate
	once sync.Once
}

func (c *gatedClient) Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	c.once.Do(c.gate.arrive)
	return c.exportClient.Query(ctx, sql, args...)
}

// Two overlapping exports to the same destination each write their own temp
// file and rename it into place. The destination is last-writer-wins, but it
// must be one complete export, never a mix of both.
func TestConcurrentExportFileSameDestination(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "race.csv")

	rowsA := rowsNamed(1203, "a")
	rowsB := rowsNamed(400, "b")
	refA := exportReference(t, rowsA)
	refB := exportReference(t, rowsB)

	gate := newStartGate(2)
	clientA := &gatedClient{exportClient: &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rowsA}, gate: gate}
	clientB := &gatedClient{exportClient: &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rowsB}, gate: gate}

	ds := dataset.Dataset{Name: "t", Table: "t"}
	var (
		wg   sync.WaitGroup
		errA error
		errB error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errA = export.NewExporter(dataset.NewExecutor(clientA)).ExportFile(context.Background(), ds, dataset.QueryOptions{}, export.FormatCSV, dest, nil, nil)
	}()
	go func() {
		defer wg.Done()
		errB = export.NewExporter(dataset.NewExecutor(clientB)).ExportFile(context.Background(), ds, dataset.QueryOptions{}, export.FormatCSV, dest, nil, nil)
	}()
	wg.Wait()

	if errA != nil || errB != nil {
		t.Fatalf("exports failed: A=%v B=%v", errA, errB)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if !bytes.Equal(got, refA) && !bytes.Equal(got, refB) {
		t.Fatalf("destination is neither complete export: %d bytes, want A=%d or B=%d bytes", len(got), len(refA), len(refB))
	}
	noTempFile(t, dest)
}

// writeRenderFile is the composition cmd uses for render formats: atomic file,
// render writer, one Stream. It is here so the concurrency behavior can be
// gated deterministically.
func writeRenderFile(client db.Client, path string, format render.Format) error {
	executor := dataset.NewExecutor(client)
	return export.WriteFileAtomic(path, func(w io.Writer) error {
		writer, err := render.New(format, w)
		if err != nil {
			return err
		}
		if err := executor.Stream(context.Background(), dataset.Dataset{Name: "t", Table: "t"}, dataset.QueryOptions{}, nil, writer, nil); err != nil {
			return err
		}
		return writer.Finish()
	})
}

func renderReference(t *testing.T, rows []map[string]any, format render.Format) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reference")
	client := &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rows}
	if err := writeRenderFile(client, path, format); err != nil {
		t.Fatalf("reference export: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Two overlapping render-format exports to one destination behave like the
// export formats: each writes its own temp file, the destination is last-writer
// wins, and it is one complete file.
func TestConcurrentRenderExportSameDestination(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "race.jsonl")

	rowsA := rowsNamed(1203, "a")
	rowsB := rowsNamed(400, "b")
	refA := renderReference(t, rowsA, render.FormatJSONL)
	refB := renderReference(t, rowsB, render.FormatJSONL)

	gate := newStartGate(2)
	clientA := &gatedClient{exportClient: &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rowsA}, gate: gate}
	clientB := &gatedClient{exportClient: &exportClient{columns: []db.Column{{Name: "id"}, {Name: "value"}}, rows: rowsB}, gate: gate}

	var (
		wg   sync.WaitGroup
		errA error
		errB error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errA = writeRenderFile(clientA, dest, render.FormatJSONL)
	}()
	go func() {
		defer wg.Done()
		errB = writeRenderFile(clientB, dest, render.FormatJSONL)
	}()
	wg.Wait()

	if errA != nil || errB != nil {
		t.Fatalf("exports failed: A=%v B=%v", errA, errB)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if !bytes.Equal(got, refA) && !bytes.Equal(got, refB) {
		t.Fatalf("destination is neither complete export: %d bytes, want A=%d or B=%d bytes", len(got), len(refA), len(refB))
	}
	noTempFile(t, dest)
}
