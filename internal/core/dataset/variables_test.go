package dataset

import (
	"fmt"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func dollar(n int) string { return fmt.Sprintf("$%d", n) }

func TestSubstituteVariables(t *testing.T) {
	cases := []struct {
		name    string
		sql     string
		vars    []Variable
		params  map[string]any
		want    string
		args    []any
		wantErr string
	}{
		{
			name:   "basic single variable",
			sql:    "SELECT * FROM t WHERE year = :year",
			params: map[string]any{"year": 2026},
			want:   "SELECT * FROM t WHERE year = $1",
			args:   []any{2026},
		},
		{
			name:   "multiple variables in order",
			sql:    "SELECT * FROM t WHERE a = :a AND b = :b",
			params: map[string]any{"a": 1, "b": "two"},
			want:   "SELECT * FROM t WHERE a = $1 AND b = $2",
			args:   []any{1, "two"},
		},
		{
			name:   "repeated reference binds same value each time",
			sql:    "SELECT * FROM t WHERE a = :x OR b = :x",
			params: map[string]any{"x": "v"},
			want:   "SELECT * FROM t WHERE a = $1 OR b = $2",
			args:   []any{"v", "v"},
		},
		{
			name: "double colon cast is not a variable",
			sql:  "SELECT 1::int",
			want: "SELECT 1::int",
			args: nil,
		},
		{
			name: "variable inside single quotes is literal",
			sql:  "SELECT ':year' AS x",
			want: "SELECT ':year' AS x",
			args: nil,
		},
		{
			name: "variable inside double quotes is literal",
			sql:  `SELECT ":year" AS x`,
			want: `SELECT ":year" AS x`,
			args: nil,
		},
		{
			name: "variable inside line comment is literal",
			sql:  "SELECT 1 -- :year\n",
			want: "SELECT 1 -- :year\n",
			args: nil,
		},
		{
			name: "variable inside block comment is literal",
			sql:  "SELECT 1 /* :year */",
			want: "SELECT 1 /* :year */",
			args: nil,
		},
		{
			name: "escaped single quotes stay in string",
			sql:  `SELECT 'it''s :year'`,
			want: `SELECT 'it''s :year'`,
			args: nil,
		},
		{
			name: "backslash escape stays in string",
			sql:  `SELECT '\' :year'`,
			want: `SELECT '\' :year'`,
			args: nil,
		},
		{
			name:   "cast type after reference",
			sql:    "SELECT :year::int",
			params: map[string]any{"year": 2026},
			want:   "SELECT $1::int",
			args:   []any{2026},
		},
		{
			name: "colon before digit is not a variable",
			sql:  "SELECT :3",
			want: "SELECT :3",
			args: nil,
		},
		{
			name: "colon before space is not a variable",
			sql:  "SELECT : x",
			want: "SELECT : x",
			args: nil,
		},
		{
			name: "colon-equals is not a variable",
			sql:  "SELECT a := 1",
			want: "SELECT a := 1",
			args: nil,
		},
		{
			name:    "missing value errors names the variable",
			sql:     "SELECT * FROM t WHERE year = :year",
			wantErr: `missing value for variable "year"`,
		},
		{
			name:   "value wins over default",
			sql:    "SELECT :plan",
			vars:   []Variable{{Name: "plan", Default: "free"}},
			params: map[string]any{"plan": "paid"},
			want:   "SELECT $1",
			args:   []any{"paid"},
		},
		{
			name: "default fills when no value",
			sql:  "SELECT :plan",
			vars: []Variable{{Name: "plan", Default: "free"}},
			want: "SELECT $1",
			args: []any{"free"},
		},
		{
			name:    "nil default does not fill",
			sql:     "SELECT :plan",
			vars:    []Variable{{Name: "plan"}},
			wantErr: `missing value for variable "plan"`,
		},
		{
			name: "no variables leaves sql unchanged",
			sql:  "SELECT 1",
			want: "SELECT 1",
			args: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, args, err := substituteVariables(tc.sql, tc.vars, tc.params, dollar)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tc.wantErr)
				}
				if err.Error() != tc.wantErr {
					t.Fatalf("error = %q, want %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("sql = %q, want %q", got, tc.want)
			}
			if !equalArgs(args, tc.args) {
				t.Errorf("args = %v, want %v", args, tc.args)
			}
		})
	}
}

func TestUnboundVariables(t *testing.T) {
	cases := []struct {
		name   string
		sql    string
		vars   []Variable
		params map[string]any
		want   []string
	}{
		{
			name:   "all satisfied by params",
			sql:    "SELECT * FROM t WHERE a = :a AND b = :b",
			params: map[string]any{"a": 1, "b": 2},
			want:   nil,
		},
		{
			name: "all satisfied by defaults",
			sql:  "SELECT * FROM t WHERE a = :a",
			vars: []Variable{{Name: "a", Default: 1}},
			want: nil,
		},
		{
			name:   "mixed returns only unsatisfied in order",
			sql:    "SELECT * FROM t WHERE a = :a AND b = :b AND c = :c",
			vars:   []Variable{{Name: "a", Default: 1}},
			params: map[string]any{"c": 3},
			want:   []string{"b"},
		},
		{
			name: "undeclared reference is required",
			sql:  "SELECT :ghost",
			want: []string{"ghost"},
		},
		{
			name: "repeat collapses to first appearance",
			sql:  "SELECT :x, :y, :x",
			want: []string{"x", "y"},
		},
		{
			name: "strings and comments are skipped",
			sql:  "SELECT ':x', \"y\", -- :z\n :live",
			want: []string{"live"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := unboundVariables(tc.sql, tc.vars, tc.params)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", names(got), tc.want)
			}
			for i, v := range got {
				if v.Name != tc.want[i] {
					t.Errorf("got[%d] = %q, want %q", i, v.Name, tc.want[i])
				}
			}
		})
	}
}

func TestDatasetUnboundVariables(t *testing.T) {
	ds := Dataset{
		SQL:       "SELECT * FROM t WHERE plan = :plan AND year = :year",
		Variables: []Variable{{Name: "year", Default: 2026}},
		Params:    map[string]any{"plan": "paid"},
	}
	got, err := ds.UnboundVariables()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no unbound variables, got %v", names(got))
	}

	table := Dataset{Name: "t", Table: "t"}
	got, err = table.UnboundVariables()
	if err != nil || got != nil {
		t.Fatalf("table dataset: got %v, %v; want nil, nil", got, err)
	}

	missing := Dataset{SQL: "SELECT :a, :b, :a"}
	got, err = missing.UnboundVariables()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Fatalf("got %v, want [a b]", names(got))
	}
}

func TestQueryVariables(t *testing.T) {
	t.Run("returns every reference in order seeded with values", func(t *testing.T) {
		ds := Dataset{
			SQL:       "SELECT :a, :b, :c, :a",
			Variables: []Variable{{Name: "a", Default: 1}, {Name: "b"}},
			Params:    map[string]any{"c": 3},
		}
		got := ds.QueryVariables()
		if len(got) != 3 {
			t.Fatalf("got %d variables (%v), want 3", len(got), names(got))
		}
		if got[0].Name != "a" || got[0].Default != 1 {
			t.Errorf("got[0] = %+v, want a seeded with default 1", got[0])
		}
		if got[1].Name != "b" || got[1].Default != nil {
			t.Errorf("got[1] = %+v, want b with nil seed", got[1])
		}
		if got[2].Name != "c" || got[2].Default != 3 {
			t.Errorf("got[2] = %+v, want c seeded with param 3", got[2])
		}
	})

	t.Run("params value wins over declared default as the seed", func(t *testing.T) {
		ds := Dataset{
			SQL:       "SELECT :a",
			Variables: []Variable{{Name: "a", Default: "free"}},
			Params:    map[string]any{"a": "paid"},
		}
		got := ds.QueryVariables()
		if len(got) != 1 || got[0].Default != "paid" {
			t.Fatalf("got %+v, want a seeded with param paid", got)
		}
	})

	t.Run("table dataset has no query variables", func(t *testing.T) {
		if got := (Dataset{Name: "t", Table: "t"}).QueryVariables(); got != nil {
			t.Fatalf("got %+v, want nil", got)
		}
	})

	t.Run("strings and comments are skipped", func(t *testing.T) {
		ds := Dataset{SQL: "SELECT ':x', \"y\", -- :z\n :live"}
		got := ds.QueryVariables()
		if len(got) != 1 || got[0].Name != "live" {
			t.Fatalf("got %v, want [live]", names(got))
		}
	})
}

func TestVariablesFromConfig(t *testing.T) {
	got := variablesFromConfig([]config.VariableConfig{
		{Name: "year", Default: 2026},
		{Name: "plan"},
	})
	if len(got) != 2 {
		t.Fatalf("got %d variables, want 2", len(got))
	}
	if got[0].Name != "year" || got[0].Default != 2026 {
		t.Errorf("got[0] = %+v, want year=2026", got[0])
	}
	if got[1].Name != "plan" || got[1].Default != nil {
		t.Errorf("got[1] = %+v, want plan with nil default", got[1])
	}
	if variablesFromConfig(nil) != nil {
		t.Errorf("expected nil for empty config, got %v", variablesFromConfig(nil))
	}
}

func names(vs []Variable) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Name
	}
	return out
}

func equalArgs(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
