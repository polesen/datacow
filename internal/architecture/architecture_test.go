package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	root := filepath.Join(repoRoot(t), dir)
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil
	}
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return files
}

func parseFile(t *testing.T, path string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return f
}

func shortPath(t *testing.T, path string) string {
	t.Helper()
	rel, err := filepath.Rel(repoRoot(t), path)
	if err != nil {
		return path
	}
	return rel
}

// looksLikeSQL recognizes the common shapes of a SQL statement without
// flagging prose that merely contains a word like "update".
func looksLikeSQL(s string) bool {
	u := strings.ToUpper(s)
	return (strings.Contains(u, "SELECT ") && strings.Contains(u, " FROM ")) ||
		strings.Contains(u, "INSERT INTO ") ||
		strings.Contains(u, "UPDATE ") && strings.Contains(u, " SET ") ||
		strings.Contains(u, "DELETE FROM ") ||
		strings.Contains(u, "CREATE TABLE ") ||
		strings.Contains(u, "DROP TABLE ") ||
		strings.Contains(u, "ALTER TABLE ")
}

func TestPresentationLayersDoNotTouchSQL(t *testing.T) {
	for _, dir := range []string{"internal/tui", "internal/api", "internal/mcp"} {
		for _, path := range goFiles(t, dir) {
			f := parseFile(t, path)
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err == nil && looksLikeSQL(s) {
					t.Errorf("%s contains a raw SQL literal; move the query to internal/core", shortPath(t, path))
				}
				return true
			})
		}
	}
}

func TestPresentationLayersDoNotImportDatabaseDrivers(t *testing.T) {
	banned := []string{
		"database/sql",
		"github.com/jackc/pgx",
		"github.com/go-sql-driver/mysql",
		"modernc.org/sqlite",
	}
	for _, dir := range []string{"internal/tui", "internal/api", "internal/mcp"} {
		for _, path := range goFiles(t, dir) {
			f := parseFile(t, path)
			for _, imp := range f.Imports {
				name, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				for _, b := range banned {
					if name == b || strings.HasPrefix(name, b+"/") {
						t.Errorf("%s imports %s; database access belongs in internal/core", shortPath(t, path), name)
					}
				}
			}
		}
	}
}

func TestNoSQLBuiltWithSprintf(t *testing.T) {
	for _, path := range goFiles(t, "internal") {
		f := parseFile(t, path)
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "fmt" || (sel.Sel.Name != "Sprintf" && sel.Sel.Name != "Sprint") {
				return true
			}
			if len(call.Args) == 0 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err == nil && looksLikeSQL(s) {
				t.Errorf("%s builds SQL with fmt.%s; use parameters or a core helper", shortPath(t, path), sel.Sel.Name)
			}
			return true
		})
	}
}

// TestConnectWritableIsTestOnly keeps the fixture seam out of product code.
// db.Connect is the only connection path that ships, and it is read-only.
func TestConnectWritableIsTestOnly(t *testing.T) {
	const definition = "internal/core/db/connect.go"
	root := repoRoot(t)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel := shortPath(t, path)
		if rel == definition || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		ast.Inspect(parseFile(t, path), func(n ast.Node) bool {
			ident, ok := n.(*ast.Ident)
			if ok && ident.Name == "ConnectWritable" {
				t.Errorf("%s references ConnectWritable; application code must use Connect", rel)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

// TestTextInputsLeaveTheCursorToTheTerminal keeps every text input on newInput
// and newTextarea. A raw textinput.New draws its own block cursor, which then
// competes with the real terminal cursor the App places.
func TestTextInputsLeaveTheCursorToTheTerminal(t *testing.T) {
	const allowed = "internal/tui/views/helpers.go"
	for _, path := range goFiles(t, "internal/tui") {
		rel := shortPath(t, path)
		if rel == allowed {
			continue
		}
		ast.Inspect(parseFile(t, path), func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || sel.Sel.Name != "New" || (pkg.Name != "textinput" && pkg.Name != "textarea") {
				return true
			}
			t.Errorf("%s: %s.New bypasses newInput/newTextarea, so the widget draws its own cursor", rel, pkg.Name)
			return true
		})
	}
}
