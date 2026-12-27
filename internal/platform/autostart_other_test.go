//go:build !windows

package platform

import (
	"errors"
	"testing"
)

// @created-by T039
// @spec FR-022
func TestAutostartUnsupported(t *testing.T) {
	a := NewAutostart()
	if err := a.Install("memortex-test", "cmd"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Install error = %v, want ErrUnsupported", err)
	}
	if err := a.Uninstall("memortex-test"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Uninstall error = %v, want ErrUnsupported", err)
	}
	info, err := a.Status("memortex-test")
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Status error = %v, want ErrUnsupported", err)
	}
	if info.Supported || info.Installed {
		t.Fatalf("Status info = %+v, want unsupported and not installed", info)
	}
}
