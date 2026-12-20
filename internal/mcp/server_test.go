package mcp_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite"

	"github.com/polesen/datacow/internal/core/db"
	datacowmcp "github.com/polesen/datacow/internal/mcp"
)

type capturedLog struct {
	Level  string
	Logger string
	Data   any
}

type logCapture struct {
	mu   sync.Mutex
	logs []capturedLog
}

func (c *logCapture) handler(_ context.Context, req *sdkmcp.LoggingMessageRequest) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logs = append(c.logs, capturedLog{Level: string(req.Params.Level), Logger: req.Params.Logger, Data: req.Params.Data})
}

func (c *logCapture) snapshot() []capturedLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]capturedLog, len(c.logs))
	copy(out, c.logs)
	return out
}

func (c *logCapture) waitFor(t *testing.T, pred func(capturedLog) bool) capturedLog {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, entry := range c.snapshot() {
			if pred(entry) {
				return entry
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for log message; captured %v", c.snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func logData(entry capturedLog) map[string]any {
	raw, err := json.Marshal(entry.Data)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func logMessage(entry capturedLog) string {
	msg, _ := logData(entry)["msg"].(string)
	return msg
}

func newMCPClient(t *testing.T) *sdkmcp.ClientSession {
	t.Helper()
	return newMCPClientWithOptions(t, nil)
}

func newMCPClientWithLogCapture(t *testing.T) (*sdkmcp.ClientSession, *logCapture) {
	t.Helper()
	capture := &logCapture{}
	//lint:ignore SA1019 MCP logging is current in protocol 2025-11-25. The SDK deprecates it only for 2026-07-28 (SEP-2577).
	session := newMCPClientWithOptions(t, &sdkmcp.ClientOptions{LoggingMessageHandler: capture.handler})
	return session, capture
}

func newMCPClientWithOptions(t *testing.T, clientOpts *sdkmcp.ClientOptions) *sdkmcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	path := filepath.Join(t.TempDir(), "mcp.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE books (id INTEGER PRIMARY KEY, author_id INTEGER NOT NULL REFERENCES authors(id), title TEXT, status TEXT)`,
		`INSERT INTO authors VALUES (1, 'Alice'), (2, 'Bob')`,
		`INSERT INTO books VALUES (1, 1, 'Go in Practice', 'published'), (2, 1, 'Draft Notes', 'draft'), (3, 2, 'SQLite Guide', 'draft'), (4, 2, 'Other Book', 'published')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("fixture %q: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close fixture writer: %v", err)
	}

	client, err := db.Connect("sqlite://" + path)
	if err != nil {
		t.Fatalf("connect read-only: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	server := datacowmcp.New(client, nil, "", "test")
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	//lint:ignore SA1019 MCP logging is current in protocol 2025-11-25. The SDK deprecates it only for 2026-07-28 (SEP-2577).
	server.BindLogger(slog.New(sdkmcp.NewLoggingHandler(serverSession, nil)))

	session, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "mcp-test", Version: "test"}, clientOpts).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type listDatasetsResult struct {
	Datasets []struct {
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		Table string `json:"table"`
	} `json:"datasets"`
}

type describeResult struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Table   string `json:"table"`
	Columns []struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Nullable *bool  `json:"nullable"`
	} `json:"columns"`
	PrimaryKey []string `json:"primaryKey"`
	Indexes    []struct {
		Name    string   `json:"name"`
		Columns []string `json:"columns"`
		Unique  bool     `json:"unique"`
	} `json:"indexes"`
	ForeignKeys []struct {
		Column           string `json:"column"`
		ReferencesTable  string `json:"referencesTable"`
		ReferencesColumn string `json:"referencesColumn"`
	} `json:"foreignKeys"`
	ReferencedBy []struct {
		FromTable  string `json:"fromTable"`
		FromColumn string `json:"fromColumn"`
		ToColumn   string `json:"toColumn"`
	} `json:"referencedBy"`
}

type queryResult struct {
	Dataset string `json:"dataset"`
	Columns []struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Nullable *bool  `json:"nullable"`
	} `json:"columns"`
	Rows       []map[string]any `json:"rows"`
	Page       int              `json:"page"`
	PageSize   int              `json:"pageSize"`
	TotalRows  *int64           `json:"totalRows"`
	TotalPages *int             `json:"totalPages"`
	HasMore    bool             `json:"hasMore"`
}

func decodeStructured[T any](t *testing.T, result *sdkmcp.CallToolResult) T {
	t.Helper()
	var out T
	if result == nil {
		t.Fatal("call returned a nil result")
	}
	if result.IsError {
		t.Fatalf("tool call failed: %s", resultText(result))
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	return out
}

func resultText(result *sdkmcp.CallToolResult) string {
	if result == nil {
		return ""
	}
	var b strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*sdkmcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

func callTool(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) *sdkmcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return result
}

func callToolExpectToolError(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any, want string) {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: unexpected transport error: %v", name, err)
	}
	if result == nil || !result.IsError {
		raw, _ := json.Marshal(result)
		t.Fatalf("call %s: expected a tool error mentioning %q, got result %s", name, want, raw)
	}
	if text := resultText(result); !strings.Contains(text, want) {
		t.Fatalf("call %s: tool error %q does not mention %q", name, text, want)
	}
}

func TestMCPToolsListReturnsReadOnlyTools(t *testing.T) {
	session := newMCPClient(t)
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(result.Tools) != 3 {
		t.Fatalf("tools/list returned %d tools, want 3: %v", len(result.Tools), result.Tools)
	}
	names := make(map[string]bool, len(result.Tools))
	for _, tool := range result.Tools {
		names[tool.Name] = true
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s: readOnlyHint is not true (%+v)", tool.Name, tool.Annotations)
		}
		if tool.Annotations != nil && tool.Annotations.OpenWorldHint != nil && *tool.Annotations.OpenWorldHint {
			t.Errorf("tool %s: openWorldHint is true, want false", tool.Name)
		}
	}
	for _, want := range []string{"list_datasets", "describe_dataset", "query_dataset"} {
		if !names[want] {
			t.Errorf("tools/list is missing %s (got %v)", want, names)
		}
	}
}

func TestListDatasetsIncludesTables(t *testing.T) {
	session := newMCPClient(t)
	out := decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	byName := make(map[string]string, len(out.Datasets))
	for _, ds := range out.Datasets {
		byName[ds.Name] = ds.Kind
	}
	for _, want := range []string{"authors", "books"} {
		if byName[want] != "table" {
			t.Errorf("list_datasets: %s has kind %q, want table (all: %v)", want, byName[want], out.Datasets)
		}
	}
}

func TestDescribeDatasetAuthorsReferencedByBooks(t *testing.T) {
	session := newMCPClient(t)
	out := decodeStructured[describeResult](t, callTool(t, session, "describe_dataset", map[string]any{"name": "authors"}))
	found := false
	for _, ref := range out.ReferencedBy {
		if ref.FromTable == "books" && ref.FromColumn == "author_id" && ref.ToColumn == "id" {
			found = true
		}
	}
	if !found {
		t.Errorf("describe authors: referencedBy = %+v, want a books.author_id -> id entry", out.ReferencedBy)
	}
}

func TestDescribeDatasetBooksForeignKeysAndPrimaryKey(t *testing.T) {
	session := newMCPClient(t)
	out := decodeStructured[describeResult](t, callTool(t, session, "describe_dataset", map[string]any{"name": "books"}))
	if len(out.PrimaryKey) != 1 || out.PrimaryKey[0] != "id" {
		t.Errorf("describe books: primaryKey = %v, want [id]", out.PrimaryKey)
	}
	found := false
	for _, fk := range out.ForeignKeys {
		if fk.Column == "author_id" && fk.ReferencesTable == "authors" && fk.ReferencesColumn == "id" {
			found = true
		}
	}
	if !found {
		t.Errorf("describe books: foreignKeys = %+v, want author_id -> authors.id", out.ForeignKeys)
	}
	for _, col := range out.Columns {
		if col.Nullable == nil {
			t.Errorf("describe books: column %s nullable is nil, want known for a catalog table", col.Name)
		}
	}
}

func TestDescribeDatasetUnknownNameReturnsError(t *testing.T) {
	session := newMCPClient(t)
	callToolExpectToolError(t, session, "describe_dataset", map[string]any{"name": "no_such_dataset"}, "not found")
}

func TestQueryDatasetFilterReturnsMatchingRows(t *testing.T) {
	session := newMCPClient(t)
	out := decodeStructured[queryResult](t, callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "draft"},
		},
	}))
	if out.TotalRows == nil || *out.TotalRows != 2 {
		t.Fatalf("query draft books: totalRows = %v, want 2", out.TotalRows)
	}
	if len(out.Rows) != 2 {
		t.Fatalf("query draft books: got %d rows, want 2: %v", len(out.Rows), out.Rows)
	}
	for _, row := range out.Rows {
		if row["status"] != "draft" {
			t.Errorf("query draft books: row status = %v, want draft (%v)", row["status"], row)
		}
	}
}

func TestQueryDatasetPageSizeOverCapReturnsError(t *testing.T) {
	session := newMCPClient(t)
	callToolExpectToolError(t, session, "query_dataset", map[string]any{
		"name": "books", "pageSize": 201,
	}, "200")
}

func TestQueryDatasetUnknownFilterColumnReturnsError(t *testing.T) {
	session := newMCPClient(t)
	callToolExpectToolError(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "no_such_column", "operator": "=", "value": "x"},
		},
	}, "no_such_column")
}

func TestQueryDatasetInjectionValueReturnsNoRows(t *testing.T) {
	session := newMCPClient(t)
	out := decodeStructured[queryResult](t, callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "' OR 1=1 --"},
		},
	}))
	if len(out.Rows) != 0 {
		t.Errorf("injection-shaped value returned %d rows, want 0: %v", len(out.Rows), out.Rows)
	}
	if out.TotalRows == nil || *out.TotalRows != 0 {
		t.Errorf("injection-shaped value: totalRows = %v, want 0", out.TotalRows)
	}
}

func TestAC_MCPToolsListAndQuery(t *testing.T) {
	session := newMCPClient(t)

	listed := decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	names := make(map[string]bool, len(listed.Datasets))
	for _, ds := range listed.Datasets {
		names[ds.Name] = true
	}
	if !names["books"] {
		t.Fatalf("list_datasets did not include books: %v", listed.Datasets)
	}

	described := decodeStructured[describeResult](t, callTool(t, session, "describe_dataset", map[string]any{"name": "books"}))
	if len(described.Columns) == 0 {
		t.Fatal("describe_dataset books returned no columns")
	}
	hasTitle := false
	for _, col := range described.Columns {
		if col.Name == "title" {
			hasTitle = true
		}
	}
	if !hasTitle {
		t.Fatalf("describe_dataset books: columns = %+v, want a title column", described.Columns)
	}

	queried := decodeStructured[queryResult](t, callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "draft"},
		},
		"pageSize": 10,
	}))
	if queried.TotalRows == nil || *queried.TotalRows != 2 || len(queried.Rows) != 2 {
		t.Fatalf("query_dataset draft books: totalRows=%v rows=%v, want 2 matching rows", queried.TotalRows, queried.Rows)
	}
}

func TestLoggingDebugQueryInfoOmitsFilterValue(t *testing.T) {
	session, capture := newMCPClientWithLogCapture(t)
	//lint:ignore SA1019 MCP logging is current in protocol 2025-11-25. The SDK deprecates it only for 2026-07-28 (SEP-2577).
	if err := session.SetLoggingLevel(context.Background(), &sdkmcp.SetLoggingLevelParams{Level: "debug"}); err != nil {
		t.Fatalf("set logging level: %v", err)
	}
	callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "s3cr3t-value-xyz"},
		},
	})
	entry := capture.waitFor(t, func(entry capturedLog) bool {
		return entry.Level == "info" && logMessage(entry) == "query_dataset"
	})
	if entry.Level != "info" {
		t.Errorf("query_dataset log level = %q, want info", entry.Level)
	}
	data := logData(entry)
	if data["dataset"] != "books" {
		t.Errorf("query_dataset log dataset = %v, want books (data %v)", data["dataset"], data)
	}
	if data["rows"] != float64(0) {
		t.Errorf("query_dataset log rows = %v, want 0 (data %v)", data["rows"], data)
	}
	for _, captured := range capture.snapshot() {
		raw, err := json.Marshal(captured)
		if err != nil {
			t.Fatalf("marshal captured log: %v", err)
		}
		if strings.Contains(string(raw), "s3cr3t-value-xyz") {
			t.Errorf("captured log contains the filter value: %s", raw)
		}
	}
}

func TestLoggingErrorLevelSuppressesInfoAndSendsFailures(t *testing.T) {
	session, capture := newMCPClientWithLogCapture(t)
	//lint:ignore SA1019 MCP logging is current in protocol 2025-11-25. The SDK deprecates it only for 2026-07-28 (SEP-2577).
	if err := session.SetLoggingLevel(context.Background(), &sdkmcp.SetLoggingLevelParams{Level: "error"}); err != nil {
		t.Fatalf("set logging level: %v", err)
	}
	callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "draft"},
		},
	})
	time.Sleep(100 * time.Millisecond)
	for _, entry := range capture.snapshot() {
		if entry.Level == "info" && logMessage(entry) == "query_dataset" {
			t.Errorf("info query_dataset log arrived at error level: %+v", entry)
		}
	}
	callToolExpectToolError(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "no_such_column", "operator": "=", "value": "x"},
		},
	}, "no_such_column")
	entry := capture.waitFor(t, func(entry capturedLog) bool {
		return entry.Level == "error" && logMessage(entry) == "query_dataset failed"
	})
	if entry.Level != "error" {
		t.Errorf("query_dataset failed log level = %q, want error", entry.Level)
	}
}

func TestLoggingNoMessagesBeforeLevelSet(t *testing.T) {
	session, capture := newMCPClientWithLogCapture(t)
	callTool(t, session, "query_dataset", map[string]any{
		"name":    "books",
		"filters": []map[string]any{{"column": "status", "operator": "=", "value": "draft"}},
	})
	time.Sleep(100 * time.Millisecond)
	if logs := capture.snapshot(); len(logs) != 0 {
		t.Errorf("logs arrived before logging/setLevel: %v", logs)
	}
}
