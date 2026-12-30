package mcp_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
	datacowmcp "github.com/polesen/datacow/internal/mcp"
)

func newMCPClient(t *testing.T, audit ...datacowmcp.AuditSink) *sdkmcp.ClientSession {
	t.Helper()
	return newMCPClientWithIdentity(t, "", "", audit...)
}

func newMCPClientWithIdentity(t *testing.T, datasource, description string, audit ...datacowmcp.AuditSink) *sdkmcp.ClientSession {
	t.Helper()
	return newMCPClientFull(t, datasource, description, false, nil, "", audit...)
}

func newMCPClientWithServerSummary(t *testing.T, datasource, description, summary string) *sdkmcp.ClientSession {
	t.Helper()
	return newMCPClientFull(t, datasource, description, false, nil, summary)
}

func newMCPClientSchemaOnly(t *testing.T, configDatasets []config.DatasetConfig) *sdkmcp.ClientSession {
	t.Helper()
	return newMCPClientFull(t, "", "", true, configDatasets, "")
}

func newMCPClientFull(t *testing.T, datasource, description string, schemaOnly bool, configDatasets []config.DatasetConfig, serverSummary string, audit ...datacowmcp.AuditSink) *sdkmcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	path := filepath.Join(t.TempDir(), "mcp.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	stmts := []string{
		`CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE books (id INTEGER PRIMARY KEY, author_id INTEGER NOT NULL REFERENCES authors(id), title TEXT, status TEXT)`,
		`INSERT INTO authors VALUES (1, 'Alice'), (2, 'Bob')`,
		`INSERT INTO books VALUES (1, 1, 'Go in Practice', 'published'), (2, 1, 'Draft Notes', 'draft'), (3, 2, 'SQLite Guide', 'draft'), (4, 2, 'Other Book', 'published')`,
	}
	if schemaOnly {
		stmts = append(stmts, `CREATE VIEW published_books AS SELECT id, title FROM books WHERE status = 'published'`)
	}
	for _, stmt := range stmts {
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
	if schemaOnly {
		client = db.NewSchemaOnlyClient(client)
	}

	var sink datacowmcp.AuditSink
	if len(audit) > 0 {
		sink = audit[0]
	}
	server, err := datacowmcp.New(client, configDatasets, datasource, description, "test", schemaOnly, sink, serverSummary)
	if err != nil {
		t.Fatalf("new mcp server: %v", err)
	}
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	// Pin the legacy protocol so Connect performs the initialize and
	// notifications/initialized handshake. The newest protocol negotiates
	// statelessly via server/discover and never sends either message.
	session, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "mcp-test", Version: "test"}, nil).Connect(ctx, clientTransport, &sdkmcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type listDatasetsResult struct {
	Datasource  string `json:"datasource"`
	Description string `json:"description"`
	SchemaOnly  bool   `json:"schemaOnly"`
	Datasets    []struct {
		Name        string `json:"name"`
		Kind        string `json:"kind"`
		Table       string `json:"table"`
		Description string `json:"description"`
	} `json:"datasets"`
}

type describeResult struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Table       string `json:"table"`
	Description string `json:"description"`
	SQL         string `json:"sql"`
	Columns     []struct {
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
	if len(result.Tools) != 4 {
		t.Fatalf("tools/list returned %d tools, want 4: %v", len(result.Tools), result.Tools)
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
	for _, want := range []string{"list_datasets", "describe_dataset", "query_dataset", "table_stats"} {
		if !names[want] {
			t.Errorf("tools/list is missing %s (got %v)", want, names)
		}
	}
	callToolExpectToolError(t, session, "table_stats", map[string]any{"name": "authors"}, "not available for this database")
}

func TestMCPToolsStateDatasourceAndDescription(t *testing.T) {
	const description = "Sample shop orders and customers"
	session := newMCPClientWithIdentity(t, "sample", description)
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(result.Tools) != 4 {
		t.Fatalf("tools/list returned %d tools, want 4: %v", len(result.Tools), result.Tools)
	}
	for _, tool := range result.Tools {
		if !strings.Contains(tool.Description, `Serves the "sample" datasource.`) {
			t.Errorf("tool %s description does not state the datasource: %q", tool.Name, tool.Description)
		}
		if !strings.Contains(tool.Description, description+".") {
			t.Errorf("tool %s description does not state the datasource description: %q", tool.Name, tool.Description)
		}
	}

	out := decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	if out.Datasource != "sample" {
		t.Errorf("list_datasets datasource = %q, want sample", out.Datasource)
	}
	if out.Description != description {
		t.Errorf("list_datasets description = %q, want %q", out.Description, description)
	}
}

func TestMCPSchemaOnlyTools(t *testing.T) {
	session := newMCPClientSchemaOnly(t, []config.DatasetConfig{
		{Name: "recent_books", SQL: "SELECT id, title FROM books"},
	})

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
		if tool.Name == "list_datasets" || tool.Name == "describe_dataset" {
			if !strings.Contains(tool.Description, "row data is not available") {
				t.Errorf("tool %s description does not state schema-only mode: %q", tool.Name, tool.Description)
			}
		}
		if strings.Contains(tool.Description, "query_dataset") {
			t.Errorf("tool %s description mentions query_dataset in schema-only mode: %q", tool.Name, tool.Description)
		}
	}
	if names["query_dataset"] {
		t.Error("tools/list includes query_dataset in schema-only mode")
	}
	if !names["table_stats"] {
		t.Errorf("tools/list is missing table_stats in schema-only mode (got %v)", names)
	}
	if !names["list_datasets"] || !names["describe_dataset"] {
		t.Errorf("tools/list is missing a schema tool (got %v)", names)
	}

	out := decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	if !out.SchemaOnly {
		t.Errorf("list_datasets schemaOnly = false, want true")
	}

	callToolExpectToolError(t, session, "describe_dataset", map[string]any{"name": "recent_books"}, "schema-only")
	callToolExpectToolError(t, session, "table_stats", map[string]any{"name": "recent_books"}, "sql dataset")
	callToolExpectToolError(t, session, "table_stats", map[string]any{"name": "published_books"}, "view")
	callToolExpectToolError(t, session, "table_stats", map[string]any{"name": "authors"}, "not available for this database")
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

func TestListDatasetsCarriesDescriptions(t *testing.T) {
	session := newMCPClientFull(t, "", "", false, []config.DatasetConfig{
		{Name: "authors", Table: "authors", Description: "Book authors."},
		{Name: "published_books", SQL: "-- description: Books with status published.\nSELECT id, title FROM books WHERE status = 'published'"},
	}, "")
	out := decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	byName := make(map[string]string, len(out.Datasets))
	for _, ds := range out.Datasets {
		byName[ds.Name] = ds.Description
	}
	if byName["authors"] != "Book authors." {
		t.Errorf("list authors description = %q, want the authored config description", byName["authors"])
	}
	if byName["published_books"] != "Books with status published." {
		t.Errorf("list published_books description = %q, want the preamble-derived description", byName["published_books"])
	}
}

func TestDescribeSQLDatasetReturnsDescriptionAndSQL(t *testing.T) {
	sqlText := "-- description: Books with status published.\nSELECT id, title FROM books WHERE status = 'published'"
	session := newMCPClientFull(t, "", "", false, []config.DatasetConfig{
		{Name: "published_books", SQL: sqlText},
	}, "")
	out := decodeStructured[describeResult](t, callTool(t, session, "describe_dataset", map[string]any{"name": "published_books"}))
	if out.Description != "Books with status published." {
		t.Errorf("describe description = %q, want the preamble-derived description", out.Description)
	}
	if !strings.Contains(out.SQL, "status = 'published'") {
		t.Errorf("describe sql = %q, want it to contain the saved SQL filter", out.SQL)
	}
	if out.SQL != sqlText {
		t.Errorf("describe sql = %q, want the saved SQL verbatim %q", out.SQL, sqlText)
	}
}

func TestDescribeTableDatasetReturnsDescriptionAndNoSQL(t *testing.T) {
	session := newMCPClientFull(t, "", "", false, []config.DatasetConfig{
		{Name: "authors", Table: "authors", Description: "Book authors."},
	}, "")
	out := decodeStructured[describeResult](t, callTool(t, session, "describe_dataset", map[string]any{"name": "authors"}))
	if out.Description != "Book authors." {
		t.Errorf("describe description = %q, want the authored config description", out.Description)
	}
	if out.SQL != "" {
		t.Errorf("describe sql = %q, want empty for a table dataset", out.SQL)
	}
}

func TestSchemaOnlyListCarriesDescription(t *testing.T) {
	session := newMCPClientSchemaOnly(t, []config.DatasetConfig{
		{Name: "recent_books", Description: "Recent books.", SQL: "SELECT id, title FROM books"},
	})
	out := decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	found := false
	for _, ds := range out.Datasets {
		if ds.Name == "recent_books" {
			found = true
			if ds.Description != "Recent books." {
				t.Errorf("schema-only list description = %q, want the authored config description", ds.Description)
			}
		}
	}
	if !found {
		t.Fatalf("schema-only list is missing recent_books: %v", out.Datasets)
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

func newAuditClient(t *testing.T) (*sdkmcp.ClientSession, *datacowmcp.FileSink, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	sink, err := datacowmcp.NewFileSink(path)
	if err != nil {
		t.Fatalf("open audit sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	return newMCPClient(t, sink), sink, path
}

func readAuditEvents(t *testing.T, sink *datacowmcp.FileSink, path string) ([]datacowmcp.Event, string) {
	t.Helper()
	if err := sink.Close(); err != nil {
		t.Fatalf("close audit sink: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read audit log: %v", err)
	}
	var events []datacowmcp.Event
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e datacowmcp.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("decode audit line %q: %v", line, err)
		}
		events = append(events, e)
	}
	return events, string(raw)
}

// waitForAuditText polls the audit file until want appears. The server
// handles the initialized notification concurrently with tool calls, so a
// round-trip call alone does not prove the notification was processed yet.
func waitForAuditText(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("audit log %s did not contain %q within 2s", path, want)
}

func findAuditEvent(events []datacowmcp.Event, event, tool string) *datacowmcp.Event {
	for i := range events {
		if events[i].Event == event && (tool == "" || events[i].Tool == tool) {
			return &events[i]
		}
	}
	return nil
}

func TestAuditLogRecordsSessionStart(t *testing.T) {
	session, sink, path := newAuditClient(t)
	decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	waitForAuditText(t, path, `"session_start"`)

	events, _ := readAuditEvents(t, sink, path)
	start := findAuditEvent(events, "session_start", "")
	if start == nil {
		t.Fatalf("audit log has no session_start event: %v", events)
	}
	if start.Client != "mcp-test" {
		t.Errorf("session_start client = %q, want mcp-test", start.Client)
	}
	if start.ClientVersion != "test" {
		t.Errorf("session_start client_version = %q, want test", start.ClientVersion)
	}
	if start.Protocol == "" {
		t.Errorf("session_start protocol is empty, want the negotiated version")
	}
	if start.Time == "" {
		t.Errorf("session_start time is empty, want a record timestamp")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat audit log: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("audit log mode = %o, want 600", perm)
	}
}

func TestAuditLogRecordsToolCalls(t *testing.T) {
	session, sink, path := newAuditClient(t)
	decodeStructured[listDatasetsResult](t, callTool(t, session, "list_datasets", nil))
	decodeStructured[describeResult](t, callTool(t, session, "describe_dataset", map[string]any{"name": "authors"}))
	decodeStructured[queryResult](t, callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "draft"},
		},
	}))

	events, _ := readAuditEvents(t, sink, path)
	listed := findAuditEvent(events, "tool_call", "list_datasets")
	if listed == nil {
		t.Fatalf("audit log has no list_datasets tool_call: %v", events)
	}
	if listed.Outcome != "ok" {
		t.Errorf("list_datasets outcome = %q, want ok", listed.Outcome)
	}
	if listed.Count == nil || *listed.Count != 2 {
		t.Errorf("list_datasets count = %v, want 2 (authors and books)", listed.Count)
	}
	described := findAuditEvent(events, "tool_call", "describe_dataset")
	if described == nil {
		t.Fatalf("audit log has no describe_dataset tool_call: %v", events)
	}
	if described.Dataset != "authors" || described.Outcome != "ok" {
		t.Errorf("describe_dataset event = dataset %q outcome %q, want authors ok", described.Dataset, described.Outcome)
	}
	queried := findAuditEvent(events, "tool_call", "query_dataset")
	if queried == nil {
		t.Fatalf("audit log has no query_dataset tool_call: %v", events)
	}
	if queried.Dataset != "books" || queried.Outcome != "ok" {
		t.Errorf("query_dataset event = dataset %q outcome %q, want books ok", queried.Dataset, queried.Outcome)
	}
	if queried.Rows == nil || *queried.Rows != 2 {
		t.Errorf("query_dataset rows = %v, want 2 draft books", queried.Rows)
	}
	for _, tool := range []string{"list_datasets", "describe_dataset", "query_dataset"} {
		e := findAuditEvent(events, "tool_call", tool)
		if e.Time == "" {
			t.Errorf("%s tool_call time is empty, want a record timestamp", tool)
		}
		if e.Error != "" {
			t.Errorf("%s tool_call error = %q, want empty on success", tool, e.Error)
		}
	}
}

func TestAuditLogErrorsRecordedWithoutValues(t *testing.T) {
	session, sink, path := newAuditClient(t)
	decodeStructured[queryResult](t, callTool(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "status", "operator": "=", "value": "s3cr3t-value-xyz"},
		},
	}))
	callToolExpectToolError(t, session, "query_dataset", map[string]any{
		"name": "books",
		"filters": []map[string]any{
			{"column": "no_such_column", "operator": "=", "value": "x"},
		},
	}, "no_such_column")

	events, raw := readAuditEvents(t, sink, path)
	if strings.Contains(raw, "s3cr3t-value-xyz") {
		t.Errorf("audit log contains the filter value s3cr3t-value-xyz:\n%s", raw)
	}
	var failed *datacowmcp.Event
	for i := range events {
		if events[i].Event == "tool_call" && events[i].Tool == "query_dataset" && events[i].Outcome == "error" {
			failed = &events[i]
		}
	}
	if failed == nil {
		t.Fatalf("audit log has no failed query_dataset tool_call: %v", events)
	}
	if failed.Dataset != "books" {
		t.Errorf("failed query dataset = %q, want books", failed.Dataset)
	}
	if !strings.Contains(failed.Error, "no_such_column") {
		t.Errorf("failed query error = %q, want it to name no_such_column", failed.Error)
	}
	if failed.Rows != nil {
		t.Errorf("failed query rows = %v, want nil", *failed.Rows)
	}
}

const testServerSummary = "PostgreSQL 16.4, database app, timezone UTC, encoding UTF8; extensions: pgcrypto"

func TestMCPToolsStateServerInfoSummary(t *testing.T) {
	session := newMCPClientWithServerSummary(t, "sample", "Sample shop orders", testServerSummary)
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range result.Tools {
		want := `Serves the "sample" datasource (` + testServerSummary + `).`
		if !strings.Contains(tool.Description, want) {
			t.Errorf("tool %s description lacks the server summary sentence %q: %q", tool.Name, want, tool.Description)
		}
		if !strings.Contains(tool.Description, "Sample shop orders.") {
			t.Errorf("tool %s description lacks the datasource description: %q", tool.Name, tool.Description)
		}
		for _, leaked := range []string{"alice", "db.internal", "/var/lib/postgresql/data", "data_directory"} {
			if strings.Contains(tool.Description, leaked) {
				t.Errorf("tool %s description leaks %q: %q", tool.Name, leaked, tool.Description)
			}
		}
		if tool.Name == "server_info" {
			t.Error("tools/list includes a server_info tool, want none")
		}
	}
}

func TestMCPToolsSummaryOnlyIdentity(t *testing.T) {
	session := newMCPClientWithServerSummary(t, "", "", testServerSummary)
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range result.Tools {
		want := "Serves " + testServerSummary + "."
		if !strings.Contains(tool.Description, want) {
			t.Errorf("tool %s description lacks %q: %q", tool.Name, want, tool.Description)
		}
	}
}

func TestMCPToolsNoServerInfoUnchanged(t *testing.T) {
	session := newMCPClient(t)
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range result.Tools {
		if strings.Contains(tool.Description, "Serves ") {
			t.Errorf("tool %s description states a server identity without server info: %q", tool.Name, tool.Description)
		}
	}
}
