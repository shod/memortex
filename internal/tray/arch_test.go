package tray

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// forbiddenTrayDeps are the packages memortex-tray must never link: the tray is a
// pure client of the local API with no database, redaction, daemon wiring or
// terminal UI (FR-002).
//
// @created-by T049
// @spec FR-002
var forbiddenTrayDeps = []string{
	"modernc.org/sqlite",
	"github.com/shod/memortex/internal/store",
	"github.com/shod/memortex/internal/app",
	"github.com/shod/memortex/pkg/redact",
	"charm.land/bubbletea/v2",
}

// systrayImportPath is the OS tray library that only the shell adapter may import.
const systrayImportPath = "fyne.io/systray"

// systrayAdapterFile is the only file in the tray code that may import systrayImportPath.
const systrayAdapterFile = "shell_systray.go"

// forbiddenTrayIn returns the forbidden packages found in a `go list` output.
// It matches whole package paths: an exact line, or a path below a forbidden
// one (prefix plus "/"). It does not match substrings, so pkg/apiclient
// never hits internal/app.
//
// @created-by T049
func forbiddenTrayIn(list string) []string {
	var found []string
	for line := range strings.SplitSeq(list, "\n") {
		pkg := strings.TrimSpace(line)
		if pkg == "" {
			continue
		}
		for _, bad := range forbiddenTrayDeps {
			if pkg == bad || strings.HasPrefix(pkg, bad+"/") {
				found = append(found, pkg)
				break
			}
		}
	}
	return found
}

// TestForbiddenTrayInMatcher checks the matcher with fake package lists.
//
// @created-by T049
func TestForbiddenTrayInMatcher(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		list string
		want []string
	}{
		{"clean", "fmt\ngithub.com/shod/memortex/pkg/apiclient\nfyne.io/systray\n", nil},
		{"sqlite", "fmt\nmodernc.org/sqlite\n", []string{"modernc.org/sqlite"}},
		{"sqlite subpackage", "modernc.org/sqlite/lib\n", []string{"modernc.org/sqlite/lib"}},
		{"store", "github.com/shod/memortex/internal/store\n", []string{"github.com/shod/memortex/internal/store"}},
		{"app subpackage", "github.com/shod/memortex/internal/app/x\n", []string{"github.com/shod/memortex/internal/app/x"}},
		{"redact", "github.com/shod/memortex/pkg/redact\n", []string{"github.com/shod/memortex/pkg/redact"}},
		{"bubbletea", "charm.land/bubbletea/v2\n", []string{"charm.land/bubbletea/v2"}},
		{"apiclient is not app", "github.com/shod/memortex/pkg/apiclient\n", nil},
		{"sibling prefix", "github.com/shod/memortex/internal/storefront\nmodernc.org/sqlite3\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := forbiddenTrayIn(tc.list)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("forbiddenTrayIn() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestBrainTrayDependencies runs `go list -deps` for memortex-tray and fails when
// the list holds a forbidden package (FR-002).
//
// @created-by T049
// @spec FR-002
func TestBrainTrayDependencies(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}

	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "./cmd/memortex-tray")
	cmd.Dir = "../.." // module root, relative to internal/tray
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/memortex-tray: %v", err)
	}
	if !strings.Contains(string(out), "github.com/shod/memortex/cmd/memortex-tray") {
		t.Fatalf("go list output does not contain memortex-tray itself:\n%s", out)
	}
	if bad := forbiddenTrayIn(string(out)); len(bad) > 0 {
		t.Fatalf("memortex-tray depends on forbidden packages: %v", bad)
	}
}

// TestSystrayImportedOnlyByShellAdapter parses the imports of every Go file in
// the tray package and in cmd/memortex-tray. Only shell_systray.go may import
// fyne.io/systray, so the rest of the tray code stays testable without an OS tray.
//
// @created-by T049
// @spec FR-002
func TestSystrayImportedOnlyByShellAdapter(t *testing.T) {
	t.Parallel()

	dirs := []string{".", filepath.Join("..", "..", "cmd", "memortex-tray")}
	fset := token.NewFileSet()
	seenAdapter := false
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			isAdapter := dir == "." && entry.Name() == systrayAdapterFile
			for _, imp := range file.Imports {
				got, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("unquote import %s in %s: %v", imp.Path.Value, path, err)
				}
				if got != systrayImportPath && !strings.HasPrefix(got, systrayImportPath+"/") {
					continue
				}
				if !isAdapter {
					t.Errorf("%s imports %s; only %s may", path, got, systrayAdapterFile)
				} else {
					seenAdapter = true
				}
			}
		}
	}
	if !seenAdapter {
		t.Errorf("%s does not import %s; the check no longer proves anything", systrayAdapterFile, systrayImportPath)
	}
}
