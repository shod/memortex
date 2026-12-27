package ext_test

import (
	"testing"

	"github.com/shod/memortex/internal/sigcheck"
)

// extensionPackages are the packages that make the extension API (FR-019).
var extensionPackages = []string{
	sigcheck.ModulePath + "/ext",
	sigcheck.ModulePath + "/ext/extmain",
	sigcheck.ModulePath + "/ext/exttest",
}

// TestExtensionAPIHasNoInternalTypes fails when an exported signature of the extension API
// uses a type from an internal/ package (FR-019). The walker and its fail-closed fixture test
// live in internal/sigcheck.
//
// @created-by T034
// @modified-by T037
// @spec FR-019
func TestExtensionAPIHasNoInternalTypes(t *testing.T) {
	leaks, err := sigcheck.CheckAll(extensionPackages...)
	if err != nil {
		t.Fatal(err)
	}
	if len(leaks) > 0 {
		t.Fatalf("exported signatures use internal types:\n  %s", sigcheck.Format(leaks))
	}
}
