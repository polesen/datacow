package dataset_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
)

// countClient counts catalog scans so a test can prove a lookup skipped one.
type countClient struct {
	*stubClient
	listCalls int
}

func (c *countClient) ListTables(ctx context.Context) ([]db.TableEntry, error) {
	c.listCalls++
	return c.stubClient.ListTables(ctx)
}

func TestLookup_ConfigSQLSkipsCatalog(t *testing.T) {
	client := &countClient{stubClient: &stubClient{tables: []db.TableEntry{
		{Name: "orders", Kind: db.KindTable},
	}}}
	cfg := []config.DatasetConfig{{Name: "orders", SQL: "SELECT id FROM orders"}}

	got, err := dataset.Lookup(context.Background(), client, cfg, "", "orders")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if got.Kind != dataset.KindDataset || got.SQL == "" {
		t.Errorf("got %+v, want the SQL dataset", got)
	}
	if client.listCalls != 0 {
		t.Errorf("ListTables called %d times, want 0 for a config SQL dataset", client.listCalls)
	}
}

func TestLookup_Tiers(t *testing.T) {
	client := &countClient{stubClient: &stubClient{tables: []db.TableEntry{
		{Name: "events", Kind: db.KindTable},
		{Name: "recent", Kind: db.KindView},
	}}}
	cfg := []config.DatasetConfig{{
		Name:  "logs",
		Table: "logs",
		Perspectives: []config.PerspectiveConfig{{
			Name:    "errors",
			Columns: []string{"id", "message"},
			Filters: []config.FilterConfig{{Column: "level", Operator: "=", Value: "error"}},
			Sort:    []config.SortConfig{{Column: "id", Desc: true}},
		}},
	}}

	t.Run("config table reference", func(t *testing.T) {
		got, err := dataset.Lookup(context.Background(), client, cfg, "", "logs")
		if err != nil {
			t.Fatalf("Lookup: %v", err)
		}
		if got.Kind != dataset.KindTable || got.Table != "logs" {
			t.Errorf("got %+v, want the config table reference", got)
		}
	})

	t.Run("physical view", func(t *testing.T) {
		got, err := dataset.Lookup(context.Background(), client, cfg, "", "recent")
		if err != nil {
			t.Fatalf("Lookup: %v", err)
		}
		if got.Kind != dataset.KindView || got.Table != "recent" {
			t.Errorf("got %+v, want the view", got)
		}
	})

	t.Run("perspective", func(t *testing.T) {
		got, err := dataset.Lookup(context.Background(), client, cfg, "", "errors")
		if err != nil {
			t.Fatalf("Lookup: %v", err)
		}
		if got.Kind != dataset.KindPerspective || got.ParentTable != "logs" {
			t.Fatalf("got %+v, want the perspective over logs", got)
		}
		if got.Preset == nil || len(got.Preset.Columns) != 2 || len(got.Preset.Filters) != 1 {
			t.Errorf("preset not carried: %+v", got.Preset)
		}
		if len(got.Preset.Sort) != 1 || !got.Preset.Sort[0].Desc {
			t.Errorf("preset sort not carried: %+v", got.Preset.Sort)
		}
	})
}

func TestLookup_DatasourceScoping(t *testing.T) {
	client := &countClient{stubClient: &stubClient{}}
	cfg := []config.DatasetConfig{{Name: "prod_only", Datasource: "production", SQL: "SELECT 1"}}

	if _, err := dataset.Lookup(context.Background(), client, cfg, "production", "prod_only"); err != nil {
		t.Fatalf("Lookup in scope: %v", err)
	}
	_, err := dataset.Lookup(context.Background(), client, cfg, "staging", "prod_only")
	if !errors.Is(err, dataset.ErrNotFound) {
		t.Fatalf("Lookup out of scope: got %v, want ErrNotFound", err)
	}
}

func TestLookup_Ambiguous(t *testing.T) {
	client := &countClient{stubClient: &stubClient{}}
	cfg := []config.DatasetConfig{
		{Name: "dup", SQL: "SELECT 1"},
		{Name: "dup", Table: "orders"},
	}

	_, err := dataset.Lookup(context.Background(), client, cfg, "", "dup")
	if !errors.Is(err, dataset.ErrAmbiguous) {
		t.Fatalf("got %v, want ErrAmbiguous", err)
	}
	var ambiguous *dataset.AmbiguousError
	if !errors.As(err, &ambiguous) {
		t.Fatalf("error is not AmbiguousError: %T", err)
	}
	if len(ambiguous.Candidates) != 2 {
		t.Fatalf("candidates = %v, want 2", ambiguous.Candidates)
	}
	msg := err.Error()
	for _, want := range []string{`dataset "dup" (sql)`, `table "dup" (from "orders")`} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not name %q", msg, want)
		}
	}
}

func TestLookup_NotFoundSuggests(t *testing.T) {
	client := &countClient{stubClient: &stubClient{tables: []db.TableEntry{
		{Name: "users", Kind: db.KindTable},
		{Name: "orders", Kind: db.KindTable},
	}}}

	_, err := dataset.Lookup(context.Background(), client, nil, "", "user")
	if !errors.Is(err, dataset.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
	var notFound *dataset.NotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("error is not NotFoundError: %T", err)
	}
	if len(notFound.Suggestions) == 0 || notFound.Suggestions[0] != "users" {
		t.Errorf("suggestions = %v, want users first", notFound.Suggestions)
	}
	if !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("error %q has no suggestion", err)
	}
}

func TestLookup_NotFoundWithoutSuggestion(t *testing.T) {
	client := &countClient{stubClient: &stubClient{}}
	_, err := dataset.Lookup(context.Background(), client, nil, "", "zzz")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "did you mean") {
		t.Errorf("error %q should have no suggestion", err)
	}
}
