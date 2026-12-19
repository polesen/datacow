package dataset

import (
	"fmt"
	"strings"

	"github.com/polesen/datacow/internal/core/config"
)

// scanner state for :name reference discovery.
type scanState int

const (
	scanNormal scanState = iota
	scanSingleQuote
	scanDoubleQuote
	scanLineComment
	scanBlockComment
)

// varRef is one :name reference and its byte range [start, end) in the SQL.
type varRef struct {
	start int
	end   int
	name  string
}

// scanSQL returns every :name reference in sql, in order of appearance, skipping
// single-quoted strings (with doubled-quote and backslash escapes),
// double-quoted identifiers (with doubled-quote escapes), "--" line comments, and
// "/* */" block comments. A ":" followed by anything other than a letter or
// underscore is not a reference, so "::", ":=", ":3", and ": " are left alone.
func scanSQL(sql string) []varRef {
	var refs []varRef
	state := scanNormal
	for i := 0; i < len(sql); {
		c := sql[i]
		switch state {
		case scanNormal:
			switch c {
			case '\'':
				state = scanSingleQuote
				i++
			case '"':
				state = scanDoubleQuote
				i++
			case '-':
				if i+1 < len(sql) && sql[i+1] == '-' {
					state = scanLineComment
					i += 2
				} else {
					i++
				}
			case '/':
				if i+1 < len(sql) && sql[i+1] == '*' {
					state = scanBlockComment
					i += 2
				} else {
					i++
				}
			case ':':
				if i+1 < len(sql) && sql[i+1] == ':' {
					i += 2 // "::" is a cast operator, not the start of a reference.
				} else if i+1 < len(sql) && isIdentStart(sql[i+1]) {
					j := i + 1
					for j < len(sql) && isIdentPart(sql[j]) {
						j++
					}
					refs = append(refs, varRef{start: i, end: j, name: sql[i+1 : j]})
					i = j
				} else {
					i++
				}
			default:
				i++
			}
		case scanSingleQuote:
			if c == '\\' && i+1 < len(sql) {
				i += 2 // MySQL-style escape: skip the escaped byte.
			} else if c == '\'' {
				if i+1 < len(sql) && sql[i+1] == '\'' {
					i += 2 // '' is an escaped quote, stay in the string.
				} else {
					state = scanNormal
					i++
				}
			} else {
				i++
			}
		case scanDoubleQuote:
			if c == '"' {
				if i+1 < len(sql) && sql[i+1] == '"' {
					i += 2 // "" is an escaped identifier quote.
				} else {
					state = scanNormal
					i++
				}
			} else {
				i++
			}
		case scanLineComment:
			if c == '\n' {
				state = scanNormal
			}
			i++
		case scanBlockComment:
			if c == '*' && i+1 < len(sql) && sql[i+1] == '/' {
				state = scanNormal
				i += 2
			} else {
				i++
			}
		}
	}
	return refs
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// variableValue returns the value to bind for name, or ok=false when neither
// params nor a declared default supplies one. A runtime value in params wins
// over a declared default. A nil default is treated as no default.
func variableValue(name string, vars []Variable, params map[string]any) (any, bool) {
	if v, ok := params[name]; ok {
		return v, true
	}
	for _, vr := range vars {
		if vr.Name == name && vr.Default != nil {
			return vr.Default, true
		}
	}
	return nil, false
}

// substituteVariables replaces each :name reference in sql with placeholder(n)
// for the name's value and returns the bound SQL and the ordered argument
// values. It skips "::" and any :name inside a single-quoted string, a
// double-quoted identifier, a "--" line comment, or a "/* */" block comment.
// A variable that has no value in params and no default in vars is an error
// naming the variable.
func substituteVariables(sql string, vars []Variable, params map[string]any, placeholder func(int) string) (string, []any, error) {
	refs := scanSQL(sql)
	if len(refs) == 0 {
		return sql, nil, nil
	}
	var b strings.Builder
	b.Grow(len(sql))
	args := make([]any, 0, len(refs))
	last := 0
	for _, r := range refs {
		val, ok := variableValue(r.name, vars, params)
		if !ok {
			return "", nil, fmt.Errorf("missing value for variable %q", r.name)
		}
		b.WriteString(sql[last:r.start])
		b.WriteString(placeholder(len(args) + 1))
		args = append(args, val)
		last = r.end
	}
	b.WriteString(sql[last:])
	return b.String(), args, nil
}

// unboundVariables returns the variables referenced in sql, in first-appearance
// order, that have neither a value in params nor a default in vars. A referenced
// name not declared in vars is still returned (required at runtime).
func unboundVariables(sql string, vars []Variable, params map[string]any) ([]Variable, error) {
	var out []Variable
	seen := make(map[string]bool)
	for _, r := range scanSQL(sql) {
		if seen[r.name] {
			continue
		}
		seen[r.name] = true
		if _, ok := params[r.name]; ok {
			continue
		}
		if _, ok := variableValue(r.name, vars, nil); ok {
			continue
		}
		out = append(out, Variable{Name: r.name})
	}
	return out, nil
}

// UnboundVariables returns the variables ds.SQL references that are not
// satisfied by ds.Params or a declared default, in first-appearance order.
// A table dataset (no SQL) returns nil.
func (ds Dataset) UnboundVariables() ([]Variable, error) {
	if ds.SQL == "" {
		return nil, nil
	}
	return unboundVariables(ds.SQL, ds.Variables, ds.Params)
}

// queryVariables returns every :name reference in sql, in first-appearance
// order and deduplicated, seeded with the value a prompt should show: a Params
// value when set, otherwise the declared default, otherwise nil.
func queryVariables(sql string, vars []Variable, params map[string]any) []Variable {
	var out []Variable
	seen := make(map[string]bool)
	for _, r := range scanSQL(sql) {
		if seen[r.name] {
			continue
		}
		seen[r.name] = true
		var seed any
		if v, ok := params[r.name]; ok {
			seed = v
		} else if v, ok := variableValue(r.name, vars, nil); ok {
			seed = v
		}
		out = append(out, Variable{Name: r.name, Default: seed})
	}
	return out
}

// QueryVariables returns every variable ds.SQL references, in first-appearance
// order, each carrying the value a prompt should seed with: a Params value
// when set, otherwise the declared default, otherwise nil. A table dataset
// (no SQL) returns nil.
//
// This is the full set a prompt shows so declared defaults can be overridden;
// UnboundVariables is the subset still missing a value.
func (ds Dataset) QueryVariables() []Variable {
	if ds.SQL == "" {
		return nil
	}
	return queryVariables(ds.SQL, ds.Variables, ds.Params)
}

// variablesFromConfig converts config.VariableConfig values to Variable values.
func variablesFromConfig(cs []config.VariableConfig) []Variable {
	if len(cs) == 0 {
		return nil
	}
	out := make([]Variable, len(cs))
	for i, c := range cs {
		out[i] = Variable{Name: c.Name, Default: c.Default}
	}
	return out
}
