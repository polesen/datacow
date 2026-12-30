package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// typedConstNames returns every constant declared in rel whose type matches
// typeName, including names that inherit the type across a iota block.
func typedConstNames(t *testing.T, rel, typeName string) []string {
	t.Helper()
	f := parseFile(t, filepath.Join(repoRoot(t), rel))
	var names []string
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		currentType := ""
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if vs.Type != nil {
				tid, ok := vs.Type.(*ast.Ident)
				if ok {
					currentType = tid.Name
				} else {
					currentType = ""
				}
			}
			if currentType != typeName {
				continue
			}
			for _, name := range vs.Names {
				names = append(names, name.Name)
			}
		}
	}
	sort.Strings(names)
	return names
}

// compositeIdentEntries collects the identifier elements of a composite literal
// found in an expression.
func compositeIdentEntries(t *testing.T, what string, expr ast.Expr) []string {
	t.Helper()
	cl, ok := expr.(*ast.CompositeLit)
	if !ok {
		t.Fatalf("%s is %T, want a composite literal", what, expr)
	}
	var out []string
	for _, el := range cl.Elts {
		id, ok := el.(*ast.Ident)
		if !ok {
			t.Fatalf("%s entry is %T, want an identifier", what, el)
		}
		out = append(out, id.Name)
	}
	sort.Strings(out)
	return out
}

// varCompositeIdents returns the identifiers in the composite literal of the
// named package variable in rel.
func varCompositeIdents(t *testing.T, rel, name string) []string {
	t.Helper()
	f := parseFile(t, filepath.Join(repoRoot(t), rel))
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, n := range vs.Names {
				if n.Name == name {
					return compositeIdentEntries(t, rel+" "+name, vs.Values[i])
				}
			}
		}
	}
	t.Fatalf("var %s not found in %s", name, rel)
	return nil
}

// returnedCompositeIdents returns the identifiers in the composite literal
// returned by the named function in rel.
func returnedCompositeIdents(t *testing.T, rel, funcName string) []string {
	t.Helper()
	f := parseFile(t, filepath.Join(repoRoot(t), rel))
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name.Name != funcName || fd.Body == nil {
			continue
		}
		for _, stmt := range fd.Body.List {
			ret, ok := stmt.(*ast.ReturnStmt)
			if !ok || len(ret.Results) == 0 {
				continue
			}
			return compositeIdentEntries(t, rel+" "+funcName, ret.Results[0])
		}
	}
	t.Fatalf("func %s not found with a composite return in %s", funcName, rel)
	return nil
}

// mapStringKeys returns the string literal keys of the named map variable in
// rel.
func mapStringKeys(t *testing.T, rel, name string) []string {
	t.Helper()
	f := parseFile(t, filepath.Join(repoRoot(t), rel))
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, n := range vs.Names {
				if n.Name != name {
					continue
				}
				cl, ok := vs.Values[i].(*ast.CompositeLit)
				if !ok {
					t.Fatalf("%s is not a composite literal", name)
				}
				var keys []string
				for _, el := range cl.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					if !ok {
						t.Fatalf("%s entry is %T, want a key:value pair", name, el)
					}
					lit, ok := kv.Key.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						t.Fatalf("%s key is %T, want a string literal", name, kv.Key)
					}
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatalf("unquote %s key %s: %v", name, lit.Value, err)
					}
					keys = append(keys, s)
				}
				sort.Strings(keys)
				return keys
			}
		}
	}
	t.Fatalf("var %s not found in %s", name, rel)
	return nil
}

// compareNameSets reports declarations missing from a registration list and
// stale entries that no longer match a declaration.
func compareNameSets(t *testing.T, what string, declared, listed []string, missingHint, extraHint string) {
	t.Helper()
	declSet := map[string]bool{}
	for _, n := range declared {
		declSet[n] = true
	}
	listSet := map[string]bool{}
	for _, n := range listed {
		listSet[n] = true
	}
	for _, n := range declared {
		if !listSet[n] {
			t.Errorf("%s: %s is not registered; %s", what, n, missingHint)
		}
	}
	for _, n := range listed {
		if !declSet[n] {
			t.Errorf("%s: %s is registered but no longer declared; %s", what, n, extraHint)
		}
	}
}

// TestEveryScreenIsRegistered keeps allScreens equal to the screen const block
// in app.go. TestScreenCursorOffsets walks allScreens, so a newly declared
// screen fails there until it has cursor coverage or an explicit cursorless
// case.
func TestEveryScreenIsRegistered(t *testing.T) {
	declared := typedConstNames(t, "internal/tui/app.go", "screen")
	listed := varCompositeIdents(t, "internal/tui/app_cursor_test.go", "allScreens")
	compareNameSets(t, "TUI screens", declared, listed,
		"add it to allScreens and screenCursorCases in internal/tui/app_cursor_test.go",
		"remove it from allScreens in internal/tui/app_cursor_test.go")
}

// TestEveryScopeIsRegistered keeps AllScopes equal to the Scope const block.
// Footer tests walk AllScopes, so every scope must be visible to them.
func TestEveryScopeIsRegistered(t *testing.T) {
	declared := typedConstNames(t, "internal/tui/keys/keys.go", "Scope")
	listed := returnedCompositeIdents(t, "internal/tui/keys/keys.go", "AllScopes")
	compareNameSets(t, "footer scopes", declared, listed,
		"add it to AllScopes() in internal/tui/keys/keys.go",
		"remove it from AllScopes() in internal/tui/keys/keys.go")
}

// screenVerification records, for each screen constant in app.go, either the
// TestE2E_ that drives it on the real binary or the unit/app test that proves
// it. A new screen must be classified here before make test passes, so it
// cannot ship with no verification named at all.
type screenVerification struct {
	e2e  string
	unit string
}

var screenVerifications = map[string]screenVerification{
	"screenDatasourcePicker": {unit: "TestApp_DatasourcePicker_MultiDatasource"},
	"screenSplit":            {e2e: "TestE2E_SmokeFlow"},
	"screenQueryLog":         {e2e: "TestE2E_SmokeFlow"},
	"screenCellViewer":       {unit: "TestApp_CellViewer_OpensFromRowBrowser"},
	"screenError":            {unit: "TestApp_ErrorScreen_NoConnection"},
	"screenGoto":             {unit: "TestApp_GotoOverlay_OpensWithCtrlP"},
	"screenHelp":             {e2e: "TestE2E_SmokeFlow"},
	"screenTableInfo":        {e2e: "TestE2E_TableInfoDetail", unit: "TestApp_HelpReachableFromOverlayScreens"},
	"screenServerInfo":       {e2e: "TestE2E_ServerInfo", unit: "TestApp_ServerInfo_OpensWithShiftI"},
	"screenSQLEditor":        {unit: "TestAC_AC02_OpenFromRowBrowser"},
	"screenPassword":         {unit: "TestAC_PasswordPrompt_NoCredential"},
	"screenVariables":        {e2e: "TestE2E_VariablesPrompt"},
	"screenDatabasePicker":   {e2e: "TestE2E_DatabaseGroups", unit: "TestApp_DatabasePicker_OpensAndAppliesScope"},
}

// TestEveryScreenHasVerification fails when a screen is declared without a
// named test, when a named test does not exist, or when verify-tui.sh stops
// picking up TestE2E_ functions.
func TestEveryScreenHasVerification(t *testing.T) {
	screens := typedConstNames(t, "internal/tui/app.go", "screen")
	screenSet := map[string]bool{}
	for _, s := range screens {
		screenSet[s] = true
		if _, ok := screenVerifications[s]; !ok {
			t.Errorf("screen %s has no verification entry; name its TestE2E_ or unit test in internal/architecture/verification_test.go", s)
		}
	}
	for s, v := range screenVerifications {
		if !screenSet[s] {
			t.Errorf("screenVerifications lists %s, which is not a screen constant anymore", s)
		}
		if v.e2e == "" && v.unit == "" {
			t.Errorf("%s names no verification; set e2e or unit", s)
			continue
		}
		if v.e2e != "" && !strings.HasPrefix(v.e2e, "TestE2E_") {
			t.Errorf("%s e2e = %q, want a TestE2E_ function", s, v.e2e)
		}
	}

	e2eFuncs := funcNamesInFile(t, "internal/tui/e2e_test.go", "TestE2E_")
	_, _, testFuncs := repoInventory(t)
	for s, v := range screenVerifications {
		if v.e2e != "" && !e2eFuncs[v.e2e] {
			t.Errorf("%s e2e = %q, but internal/tui/e2e_test.go declares no such function", s, v.e2e)
		}
		if v.unit != "" && !testFuncs[v.unit] {
			t.Errorf("%s unit = %q, but no test function has that name", s, v.unit)
		}
	}

	verifyTUI := readRepoFile(t, "scripts/verify-tui.sh")
	if !strings.Contains(verifyTUI, "-run TestE2E_") {
		t.Error("scripts/verify-tui.sh no longer runs -run TestE2E_; real-binary tests would be skipped")
	}
}

func funcNamesInFile(t *testing.T, rel, prefix string) map[string]bool {
	t.Helper()
	f := parseFile(t, filepath.Join(repoRoot(t), rel))
	out := map[string]bool{}
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if ok && strings.HasPrefix(fd.Name.Name, prefix) {
			out[fd.Name.Name] = true
		}
	}
	return out
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// TestEveryInputCursorHasModelTest checks every view model that implements
// InputCursor has an entry in inputCursorCases, so a new input method fails
// until its cursor placement is asserted against the rendered view.
func TestEveryInputCursorHasModelTest(t *testing.T) {
	receivers := map[string]bool{}
	for _, path := range goFiles(t, "internal/tui/views") {
		f := parseFile(t, path)
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Name.Name != "InputCursor" || fd.Recv == nil || len(fd.Recv.List) == 0 {
				continue
			}
			expr := fd.Recv.List[0].Type
			if star, ok := expr.(*ast.StarExpr); ok {
				expr = star.X
			}
			id, ok := expr.(*ast.Ident)
			if !ok {
				t.Fatalf("%s InputCursor receiver is %T, want an identifier", shortPath(t, path), expr)
			}
			receivers[id.Name] = true
		}
	}
	declared := make([]string, 0, len(receivers))
	for name := range receivers {
		declared = append(declared, name)
	}
	sort.Strings(declared)
	listed := mapStringKeys(t, "internal/tui/views/cursor_test.go", "inputCursorCases")
	compareNameSets(t, "InputCursor models", declared, listed,
		"add a case keyed by the model name to inputCursorCases in internal/tui/views/cursor_test.go",
		"remove the stale entry from inputCursorCases in internal/tui/views/cursor_test.go")
}

// repoInventory lists every tracked-like file and directory under the repo
// root (skipping hidden directories and node_modules) and every top-level test
// function name.
func repoInventory(t *testing.T) (files []string, dirs map[string]bool, testFuncs map[string]bool) {
	t.Helper()
	root := repoRoot(t)
	dirs = map[string]bool{}
	testFuncs = map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			if rel, err := filepath.Rel(root, path); err == nil {
				dirs[filepath.ToSlash(rel)] = true
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		files = append(files, rel)
		if strings.HasSuffix(name, "_test.go") {
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err == nil {
				for _, decl := range f.Decls {
					fd, ok := decl.(*ast.FuncDecl)
					if ok && strings.HasPrefix(fd.Name.Name, "Test") {
						testFuncs[fd.Name.Name] = true
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
	return files, dirs, testFuncs
}

var backtickRefRE = regexp.MustCompile("`([^`]+)`")

func matchesTestFunc(funcs map[string]bool, token string) bool {
	if i := strings.IndexByte(token, '*'); i >= 0 {
		prefix := token[:i]
		for name := range funcs {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
		return false
	}
	return funcs[token]
}

func resolvesToFile(files []string, token string) bool {
	for _, f := range files {
		if f == token || strings.HasSuffix(f, "/"+token) {
			return true
		}
	}
	return false
}

func resolvesToDir(dirs map[string]bool, token string) bool {
	for d := range dirs {
		if d == token || strings.HasSuffix(d, "/"+token) {
			return true
		}
	}
	return false
}

// TestFeaturesMapReferencesResolve keeps docs/FEATURES.md actionable: every
// test, file, directory, and script cited in its Tests column must exist. A
// renamed test or a typo in the verification map fails make test.
func TestFeaturesMapReferencesResolve(t *testing.T) {
	files, dirs, testFuncs := repoInventory(t)
	content := readRepoFile(t, "docs/FEATURES.md")
	for lineNo, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		trimmed := strings.Trim(strings.TrimSpace(line), "|")
		cells := strings.Split(trimmed, "|")
		if len(cells) < 2 {
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		testsCell := cells[len(cells)-1]
		if testsCell == "Tests" {
			continue
		}
		separator := true
		for _, r := range testsCell {
			if r != '-' && r != ':' && r != ' ' {
				separator = false
				break
			}
		}
		if separator {
			continue
		}
		refs := backtickRefRE.FindAllStringSubmatch(testsCell, -1)
		if len(refs) == 0 {
			t.Errorf("docs/FEATURES.md:%d: Tests column has no backticked reference: %q", lineNo+1, testsCell)
			continue
		}
		for _, m := range refs {
			token := strings.TrimSpace(m[1])
			switch {
			case strings.HasPrefix(token, "Test"):
				if !matchesTestFunc(testFuncs, token) {
					t.Errorf("docs/FEATURES.md:%d: %s does not match any Test function", lineNo+1, token)
				}
			case strings.HasSuffix(token, ".go"):
				if !resolvesToFile(files, token) {
					t.Errorf("docs/FEATURES.md:%d: %s is not a file in the repo", lineNo+1, token)
				}
			case strings.HasSuffix(token, ".sh"):
				if !resolvesToFile(files, token) {
					t.Errorf("docs/FEATURES.md:%d: %s is not a script in the repo", lineNo+1, token)
				}
			default:
				if !resolvesToDir(dirs, token) {
					t.Errorf("docs/FEATURES.md:%d: %s is neither a test, file, directory, nor script", lineNo+1, token)
				}
			}
		}
	}

	// Every real-binary TestE2E_ test must be named in the feature map, so a
	// new end-to-end test cannot sit outside the user-visible verification map.
	for name := range funcNamesInFile(t, "internal/tui/e2e_test.go", "TestE2E_") {
		if !strings.Contains(content, name) {
			t.Errorf("docs/FEATURES.md does not cite real-binary test %s; add it to a Tests column", name)
		}
	}
}
