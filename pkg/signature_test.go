package pkg_test

import (
	"testing"

	"github.com/shod/memortex/internal/sigcheck"
)

// publicPackages are the packages that a module outside the repository imports (FR-005).
var publicPackages = []string{
	sigcheck.ModulePath + "/pkg/apiproto",
	sigcheck.ModulePath + "/pkg/apiclient",
	sigcheck.ModulePath + "/pkg/redact",
}

// TestPublicPackagesHaveNoInternalTypes fails when an exported signature of a public package
// uses a type from an internal/ package (FR-005). The walker lives in internal/sigcheck.
//
// @created-by T037
// @spec FR-005
func TestPublicPackagesHaveNoInternalTypes(t *testing.T) {
	leaks, err := sigcheck.CheckAll(publicPackages...)
	if err != nil {
		t.Fatal(err)
	}
	if len(leaks) > 0 {
		t.Fatalf("exported signatures use internal types:\n  %s", sigcheck.Format(leaks))
	}
}
