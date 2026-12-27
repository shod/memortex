package redact_test

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// TestNoIOImports parses every non-test file of the package and fails when it imports an
// I/O or logging package, or calls fmt.Print* / fmt.Fprint* (research R12a, FR-011, FR-015).
func TestNoIOImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	fset := gotoken.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}

		fmtNames := map[string]bool{}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s: bad import path %s", name, imp.Path.Value)
			}
			if forbiddenImport(path) {
				t.Errorf("%s: forbidden import %q", name, path)
			}
			if path == "fmt" {
				local := "fmt"
				if imp.Name != nil {
					local = imp.Name.Name
				}
				fmtNames[local] = true
			}
		}

		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || !fmtNames[pkg.Name] {
				return true
			}
			if strings.HasPrefix(sel.Sel.Name, "Print") || strings.HasPrefix(sel.Sel.Name, "Fprint") {
				t.Errorf("%s: forbidden call fmt.%s", fset.Position(call.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no non-test .go files found: the guard checks nothing")
	}
}

// forbiddenImport reports whether path is an I/O, process, logging or network package.
func forbiddenImport(path string) bool {
	switch path {
	case "os", "os/exec", "io/fs", "log", "log/slog", "net":
		return true
	}
	return strings.HasPrefix(path, "net/")
}

// TestNewErrorsHaveNoSecretText checks that an error from New names the rule and the reason
// and never repeats text a rule holds (research R12a, FR-015).
func TestNewErrorsHaveNoSecretText(t *testing.T) {
	const secret = "canary-value-must-not-leak"
	find := func(string) [][2]int { return nil }
	// The closure holds a secret-looking value; it must not reach any error text.
	leaky := func(text string) [][2]int {
		_ = secret
		return nil
	}

	tests := []struct {
		name      string
		rules     []redact.Rule
		wantParts []string
	}{
		{
			name:      "invalid name",
			rules:     []redact.Rule{{Name: "Bad-Name", Find: leaky}},
			wantParts: []string{"Bad-Name", "invalid name"},
		},
		{
			name: "duplicate name",
			rules: []redact.Rule{
				{Name: "tok", Find: find},
				{Name: "tok", Find: leaky},
			},
			wantParts: []string{"tok", "duplicate"},
		},
		{
			name:      "invalid marker",
			rules:     []redact.Rule{{Name: "tok", Marker: "Bad Marker", Find: leaky}},
			wantParts: []string{"tok", "Bad Marker", "invalid marker"},
		},
		{
			name:      "nil find",
			rules:     []redact.Rule{{Name: "tok"}},
			wantParts: []string{"tok", "Find is nil"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := redact.New(tt.rules...)
			if err == nil {
				t.Fatalf("New returned no error, redactor = %v", r)
			}
			msg := err.Error()
			if strings.Contains(msg, secret) {
				t.Errorf("error text leaks a secret value: %q", msg)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(msg, part) {
					t.Errorf("error %q does not contain %q", msg, part)
				}
			}
		})
	}
}
