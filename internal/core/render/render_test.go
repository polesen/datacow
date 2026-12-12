package render_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/render"
)

func cols(names ...string) []db.Column {
	out := make([]db.Column, len(names))
	for i, n := range names {
		out[i] = db.Column{Name: n}
	}
	return out
}

func renderStream(t *testing.T, format render.Format, columns []db.Column, rows []map[string]any) string {
	t.Helper()
	var buf bytes.Buffer
	w, err := render.New(format, &buf)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := w.Columns(columns); err != nil {
		t.Fatalf("Columns: %v", err)
	}
	for _, row := range rows {
		if err := w.Row(row); err != nil {
			t.Fatalf("Row: %v", err)
		}
	}
	if err := w.Finish(); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	return buf.String()
}

func TestTableFormatsValues(t *testing.T) {
	ts := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	rows := []map[string]any{
		{"id": int64(1), "name": "Alice", "note": nil, "ts": ts, "raw": []byte("hello"), "bad": []byte{0xff, 0xfe}},
		{"id": int64(2), "name": "東京", "note": "a longer note", "ts": ts, "raw": []byte("hi"), "bad": []byte{0xff}},
	}
	got := renderStream(t, render.FormatTable, cols("id", "name", "note", "ts", "raw", "bad"), rows)
	want := strings.Join([]string{
		"id  name   note           ts                    raw    bad",
		"--  -----  -------------  --------------------  -----  ----",
		"1   Alice  NULL           2024-05-06T07:08:09Z  hello  //4=",
		"2   東京   a longer note  2024-05-06T07:08:09Z  hi     /w==",
		"",
	}, "\n")
	if got != want {
		t.Fatalf("table output:\n%s\nwant:\n%s", got, want)
	}
}

func TestTableEmptyHasHeader(t *testing.T) {
	got := renderStream(t, render.FormatTable, cols("id", "name"), nil)
	want := "id  name\n--  ----\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTableEscapesControlCharacters(t *testing.T) {
	got := renderStream(t, render.FormatTable, cols("v"), []map[string]any{{"v": "a\nb\tc"}})
	want := "v\n-------\na\\nb\\tc\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestJSONTypes(t *testing.T) {
	ts := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	rows := []map[string]any{
		{"id": int64(1), "ts": ts, "raw": []byte("hello"), "blob": []byte{0xff, 0xfe}, "ok": true, "missing": nil},
		{"id": int64(2), "ts": nil, "raw": "", "blob": nil, "ok": false, "missing": nil},
	}
	got := renderStream(t, render.FormatJSON, cols("id", "ts", "raw", "blob", "ok", "missing"), rows)
	want := `[
  {"id":1,"ts":"2024-05-06T07:08:09Z","raw":"hello","blob":"//4=","ok":true,"missing":null},
  {"id":2,"ts":null,"raw":"","blob":null,"ok":false,"missing":null}
]
`
	if got != want {
		t.Fatalf("json output:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONEmpty(t *testing.T) {
	got := renderStream(t, render.FormatJSON, cols("id"), nil)
	if got != "[]\n" {
		t.Fatalf("got %q, want []", got)
	}
}

func TestJSONLOneObjectPerLine(t *testing.T) {
	rows := []map[string]any{
		{"id": int64(1), "name": "Alice"},
		{"id": int64(2), "name": nil},
	}
	got := renderStream(t, render.FormatJSONL, cols("id", "name"), rows)
	want := "{\"id\":1,\"name\":\"Alice\"}\n{\"id\":2,\"name\":null}\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestJSONLEmpty(t *testing.T) {
	if got := renderStream(t, render.FormatJSONL, cols("id"), nil); got != "" {
		t.Fatalf("got %q, want no output", got)
	}
}

func TestFallbackKeysAreSorted(t *testing.T) {
	rows := []map[string]any{{"b": int64(2), "a": int64(1)}}
	got := renderStream(t, render.FormatJSONL, nil, rows)
	if got != "{\"a\":1,\"b\":2}\n" {
		t.Fatalf("got %q", got)
	}
}

func TestParseFormat(t *testing.T) {
	for _, name := range []string{"table", "json", "jsonl"} {
		if _, err := render.ParseFormat(name); err != nil {
			t.Errorf("ParseFormat(%q): %v", name, err)
		}
	}
	if _, err := render.ParseFormat("csv"); err == nil {
		t.Error("ParseFormat(csv) should fail; csv belongs to the export format set")
	}
}

func TestNewUnknownFormat(t *testing.T) {
	var buf bytes.Buffer
	if _, err := render.New(render.Format("yaml"), &buf); err == nil {
		t.Fatal("New with an unknown format should fail")
	}
}
