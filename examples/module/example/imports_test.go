package example_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

const (
	// forbiddenImport is the prefix of the private packages of the core.
	forbiddenImport = "github.com/shod/memortex/internal/"
	// ownPrefix is the import path prefix of the packages of this module.
	ownPrefix = "github.com/shod/memortex-example-module"
)

// TestModuleDoesNotImportCoreInternals checks that no package of the example module imports
// an internal package of the core (SC-005). The module resolves the core through its go.mod
// only, so the workspace is off. The public packages of the core (pkg/apiclient) use internal
// packages themselves; that is allowed, so only the imports of this module are checked.
//
// @created-by T018
// @spec SC-005
func TestModuleDoesNotImportCoreInternals(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH; cannot list the dependencies")
	}
	cmd := exec.CommandContext(t.Context(), goBin, "list", "-deps",
		"-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./...")
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./...: %v\n%s", err, out)
	}
	checked := 0
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || !strings.HasPrefix(fields[0], ownPrefix) {
			continue
		}
		checked++
		for _, imp := range fields[1:] {
			if strings.HasPrefix(imp, forbiddenImport) {
				t.Errorf("package %s imports a private package of the core: %s", fields[0], imp)
			}
		}
	}
	if checked == 0 {
		t.Fatalf("no package of the module in the go list output:\n%s", out)
	}
}
