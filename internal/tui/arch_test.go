package tui

import (
	"os/exec"
	"strings"
	"testing"
)

// forbiddenDeps are the packages memortex-tui must never link: the TUI is a pure
// client of the local API and has no database, redaction or daemon wiring
// (FR-002, spec FR-055 clarification).
//
// @created-by T033
// @spec FR-002
var forbiddenDeps = []string{
	"modernc.org/sqlite",
	"github.com/shod/memortex/internal/store",
	"github.com/shod/memortex/internal/app",
	"github.com/shod/memortex/pkg/redact",
}

// forbiddenIn returns the forbidden packages found in a `go list` output.
// It matches whole package paths: an exact line, or a path below a forbidden
// one (prefix plus "/"). It does not match substrings, so pkg/apiclient
// never hits internal/app.
//
// @created-by T033
func forbiddenIn(list string) []string {
	var found []string
	for line := range strings.SplitSeq(list, "\n") {
		pkg := strings.TrimSpace(line)
		if pkg == "" {
			continue
		}
		for _, bad := range forbiddenDeps {
			if pkg == bad || strings.HasPrefix(pkg, bad+"/") {
				found = append(found, pkg)
				break
			}
		}
	}
	return found
}

// TestForbiddenInMatcher checks the matcher with fake package lists.
//
// @created-by T033
func TestForbiddenInMatcher(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		list string
		want []string
	}{
		{"clean", "fmt\ngithub.com/shod/memortex/pkg/apiclient\ngithub.com/shod/memortex/pkg/apiproto\n", nil},
		{"sqlite", "fmt\nmodernc.org/sqlite\n", []string{"modernc.org/sqlite"}},
		{"sqlite subpackage", "modernc.org/sqlite/lib\n", []string{"modernc.org/sqlite/lib"}},
		{"store", "github.com/shod/memortex/internal/store\n", []string{"github.com/shod/memortex/internal/store"}},
		{"app subpackage", "github.com/shod/memortex/internal/app/x\n", []string{"github.com/shod/memortex/internal/app/x"}},
		{"redact", "github.com/shod/memortex/pkg/redact\n", []string{"github.com/shod/memortex/pkg/redact"}},
		{"apiclient is not app", "github.com/shod/memortex/pkg/apiclient\n", nil},
		{"sibling prefix", "github.com/shod/memortex/internal/storefront\nmodernc.org/sqlite3\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := forbiddenIn(tc.list)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("forbiddenIn() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestBrainTUIDependencies runs `go list -deps` for memortex-tui and fails when
// the list holds a forbidden package (FR-002).
//
// @created-by T033
// @spec FR-002
func TestBrainTUIDependencies(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}

	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "./cmd/memortex-tui")
	cmd.Dir = "../.." // module root, relative to internal/tui
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/memortex-tui: %v", err)
	}
	if !strings.Contains(string(out), "github.com/shod/memortex/cmd/memortex-tui") {
		t.Fatalf("go list output does not contain memortex-tui itself:\n%s", out)
	}
	if bad := forbiddenIn(string(out)); len(bad) > 0 {
		t.Fatalf("memortex-tui depends on forbidden packages: %v", bad)
	}
}
