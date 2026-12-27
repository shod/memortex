package clienttest_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// allowedImports are the non-standard packages that the client acceptance test may import
// (contracts/public-client.md section 4). The ext package is the type of exttest.Options.Modules.
var allowedImports = map[string]bool{
	"github.com/shod/memortex-example-module/example": true,
	"github.com/shod/memortex/ext":                    true,
	"github.com/shod/memortex/ext/exttest":            true,
	"github.com/shod/memortex/pkg/apiclient":          true,
	"github.com/shod/memortex/pkg/apiproto":           true,
	"github.com/shod/memortex/pkg/redact":             true,
}

// TestClientTestImportsOnlyPublicPackages checks that the files of this folder import the
// standard library and the allowed public packages only (SC-005).
//
// @created-by T038
// @spec SC-005
func TestClientTestImportsOnlyPublicPackages(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no Go files found: %v", err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			// A standard library path has no dot in its first element.
			first, _, _ := strings.Cut(path, "/")
			if !strings.Contains(first, ".") {
				continue
			}
			if !allowedImports[path] {
				t.Errorf("%s imports %s, which is not allowed", name, path)
			}
		}
	}
}
