package views_test

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

// testTheme is the dark theme every view test renders with.
func testTheme() *style.Theme { return style.New(true) }

// stubClient is a minimal db.Client that lets tests control success/error outcomes.
type stubClient struct{ err error }

func (s *stubClient) Ping(_ context.Context) error { return nil }
func (s *stubClient) ListTables(_ context.Context) ([]db.TableEntry, error) {
	return []db.TableEntry{{Name: "users", Kind: db.KindTable}}, s.err
}

func (s *stubClient) Describe(_ context.Context, _ string) ([]db.Column, error) {
	return nil, s.err
}

func (s *stubClient) ForeignKeys(_ context.Context, _ string) ([]db.ForeignKey, error) {
	return nil, s.err
}

func (s *stubClient) Indexes(_ context.Context, _ string) ([]db.Index, error) {
	return nil, s.err
}

func (s *stubClient) PrimaryKeyColumns(_ context.Context, _ string) ([]string, error) {
	return nil, s.err
}

func (s *stubClient) Query(_ context.Context, _ string, _ ...any) ([]map[string]any, error) {
	if s.err != nil {
		return nil, s.err
	}
	return []map[string]any{{"id": 1}}, nil
}
func (s *stubClient) Placeholder(_ int) string { return "?" }
func (s *stubClient) Dialect() db.Dialect      { return db.DialectPostgres }
func (s *stubClient) Close() error             { return nil }

type queryCall struct {
	sql  string
	args []any
}

// queryStub is a db.Client with fixed schema and scripted rows, for view tests
// that run the dataset executor and page-load commands without a database.
type queryStub struct {
	columns  []db.Column
	rows     []map[string]any
	queryErr error
	calls    []queryCall
}

func (s *queryStub) Ping(context.Context) error { return nil }
func (s *queryStub) ListTables(context.Context) ([]db.TableEntry, error) {
	return nil, nil
}

func (s *queryStub) Describe(context.Context, string) ([]db.Column, error) {
	return s.columns, nil
}

func (s *queryStub) ForeignKeys(context.Context, string) ([]db.ForeignKey, error) {
	return nil, nil
}

func (s *queryStub) Indexes(context.Context, string) ([]db.Index, error) { return nil, nil }
func (s *queryStub) PrimaryKeyColumns(context.Context, string) ([]string, error) {
	return nil, nil
}

func (s *queryStub) Query(_ context.Context, sql string, args ...any) ([]map[string]any, error) {
	s.calls = append(s.calls, queryCall{sql: sql, args: append([]any(nil), args...)})
	if s.queryErr != nil {
		return nil, s.queryErr
	}
	return s.rows, nil
}

func (s *queryStub) Placeholder(int) string { return "?" }
func (s *queryStub) Dialect() db.Dialect    { return db.DialectPostgres }
func (s *queryStub) Close() error           { return nil }

// runCmd executes cmd and flattens any batch into the messages it produces.
func runCmd(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, runCmd(t, c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// newStubRowBrowser builds a row browser backed by stub's executor.
func newStubRowBrowser(ds dataset.Dataset, stub *queryStub) views.RowBrowserModel {
	return views.NewRowBrowserModel(testTheme(), keys.Default(), dataset.NewExecutor(stub), nil, ds, nil, nil)
}

// perspectiveStubDataset is a users perspective with a filter and sort preset.
func perspectiveStubDataset() dataset.Dataset {
	return dataset.Dataset{
		Name:  "users",
		Table: "users",
		Kind:  dataset.KindPerspective,
		Preset: &dataset.QueryOptionsPreset{
			Filters: []dataset.Filter{{Column: "name", Operator: "=", Value: "Alice"}},
			Sort:    []dataset.Sort{{Column: "id", Desc: true}},
		},
	}
}

// holdSearch opens local search, types query, and commits it.
func holdSearch(m views.RowBrowserModel, query string) views.RowBrowserModel {
	m, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range query {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	// Expire the commit flash so assertions inspect the settled held state.
	m, _ = m.Update(views.LocalSearchFlashExpiredMsgForTest())
	return m
}

// feedMessages sends each message to the row browser in order.
func feedMessages(m views.RowBrowserModel, msgs []tea.Msg) views.RowBrowserModel {
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m
}

// addQuery records one successful completed entry in ql via a LoggingClient.
func addQuery(ql *db.QueryLog, sql string) {
	lc := db.NewLoggingClient(&stubClient{}, ql)
	_, _ = lc.Query(context.Background(), sql)
}

// addErrorQuery records one failed completed entry in ql.
func addErrorQuery(ql *db.QueryLog, sql, msg string) {
	lc := db.NewLoggingClient(&stubClient{err: errors.New(msg)}, ql)
	_, _ = lc.Query(context.Background(), sql)
}

// sizedQueryLogView returns a QueryLogView sized to w×h.
func sizedQueryLogView(ql *db.QueryLog, w, h int) views.QueryLogView {
	v := views.NewQueryLogView(testTheme(), keys.Default(), ql)
	v, _ = v.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return v
}
