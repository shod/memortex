//go:build windows

package platform

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

// testValueName returns a unique value name and registers a cleanup that
// removes the value straight from the registry, not through the code under test.
func testValueName(t *testing.T) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	name := "memortex-test-" + hex.EncodeToString(b)
	t.Cleanup(func() {
		k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
		if err != nil {
			return
		}
		defer func() { _ = k.Close() }()
		_ = k.DeleteValue(name)
	})
	return name
}

// missingCommand builds a command that points to an exe that does not exist,
// so nothing can start at login even if cleanup fails.
func missingCommand(tag string) string {
	return `"C:\Windows\System32\conhost.exe" --headless "C:\memortex-test-missing\` + tag + `.exe" run`
}

// rawValues returns every Run value whose name starts with prefix.
func rawValues(t *testing.T, prefix string) map[string]string {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = k.Close() }()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, n := range names {
		if strings.HasPrefix(n, prefix) {
			v, _, err := k.GetStringValue(n)
			if err != nil {
				t.Fatal(err)
			}
			out[n] = v
		}
	}
	return out
}

// @created-by T039
// @spec FR-019
// @spec FR-020
func TestAutostartInstallWritesOneValue(t *testing.T) {
	name := testValueName(t)
	a := NewAutostart()
	cmd := missingCommand("one")
	if err := a.Install(name, cmd); err != nil {
		t.Fatalf("Install: %v", err)
	}
	got := rawValues(t, name)
	if len(got) != 1 || got[name] != cmd {
		t.Fatalf("registry values = %v, want exactly %q = %q", got, name, cmd)
	}
}

// @created-by T039
// @spec FR-020
func TestAutostartInstallTwiceKeepsOneValue(t *testing.T) {
	name := testValueName(t)
	a := NewAutostart()
	if err := a.Install(name, missingCommand("first")); err != nil {
		t.Fatalf("first Install: %v", err)
	}
	second := missingCommand("second")
	if err := a.Install(name, second); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	got := rawValues(t, name)
	if len(got) != 1 || got[name] != second {
		t.Fatalf("registry values = %v, want exactly %q = %q", got, name, second)
	}
}

// @created-by T039
// @spec FR-019
func TestAutostartStatus(t *testing.T) {
	name := testValueName(t)
	a := NewAutostart()

	info, err := a.Status(name)
	if err != nil {
		t.Fatalf("Status before Install: %v", err)
	}
	if !info.Supported || info.Installed {
		t.Fatalf("Status before Install = %+v, want supported and not installed", info)
	}

	missing := missingCommand("status")
	if err := a.Install(name, missing); err != nil {
		t.Fatalf("Install: %v", err)
	}
	info, err = a.Status(name)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	want := AutostartInfo{Supported: true, Installed: true, Command: missing, TargetExists: false}
	if info != want {
		t.Fatalf("Status with missing exe = %+v, want %+v", info, want)
	}

	// An empty file with an .exe name exists but is not a runnable program, so
	// nothing can start at login even if cleanup fails.
	fake := filepath.Join(t.TempDir(), "fake.exe")
	if err := os.WriteFile(fake, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	existing := `"C:\Windows\System32\conhost.exe" --headless "` + fake + `" run`
	if err := a.Install(name, existing); err != nil {
		t.Fatalf("Install existing: %v", err)
	}
	info, err = a.Status(name)
	if err != nil {
		t.Fatalf("Status existing: %v", err)
	}
	want = AutostartInfo{Supported: true, Installed: true, Command: existing, TargetExists: true}
	if info != want {
		t.Fatalf("Status with existing exe = %+v, want %+v", info, want)
	}
}

// @created-by T039
// @spec FR-021
func TestAutostartUninstall(t *testing.T) {
	name := testValueName(t)
	a := NewAutostart()
	if err := a.Install(name, missingCommand("remove")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := a.Uninstall(name); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if got := rawValues(t, name); len(got) != 0 {
		t.Fatalf("registry values after Uninstall = %v, want none", got)
	}
	if err := a.Uninstall(name); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("second Uninstall error = %v, want ErrNotInstalled", err)
	}
}
