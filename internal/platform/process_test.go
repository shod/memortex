package platform

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const helperMarkerEnv = "SHOD_TEST_HELPER_MARKER"

// TestDaemonStartCommand_Windows checks that the Windows command runs the
// daemon directly, without the conhost wrapper of the autostart command line.
//
// @created-by T025
// @spec FR-025
func TestDaemonStartCommand_Windows(t *testing.T) {
	o := Overrides{ConfigPath: `C:\cfg dir\c.toml`, DataDir: `D:\data`}
	got := DaemonStartCommand("windows", `C:\Windows`, `C:\bin\memortex.exe`, o)
	want := []string{`C:\bin\memortex.exe`, "run", "--config", `C:\cfg dir\c.toml`, "--data-dir", `D:\data`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestDaemonStartCommand_Linux checks the argument list for Linux.
//
// @created-by T025
// @spec FR-025
func TestDaemonStartCommand_Linux(t *testing.T) {
	tests := []struct {
		name string
		o    Overrides
		want []string
	}{
		{"no overrides", Overrides{}, []string{"/opt/memortex", "run"}},
		{
			"both",
			Overrides{ConfigPath: "/c.toml", DataDir: "/d"},
			[]string{"/opt/memortex", "run", "--config", "/c.toml", "--data-dir", "/d"},
		},
		{
			"data dir only",
			Overrides{DataDir: "/d"},
			[]string{"/opt/memortex", "run", "--data-dir", "/d"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DaemonStartCommand("linux", "", "/opt/memortex", tc.o)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestHelperStartDetached is not a test: StartDetached runs it as a child process.
// It writes the marker file named by the environment and exits.
//
// @created-by T025
func TestHelperStartDetached(t *testing.T) {
	marker := os.Getenv(helperMarkerEnv)
	if marker == "" {
		t.Skip("helper process only")
	}
	if err := os.WriteFile(marker, []byte("started"), 0o600); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

// TestStartDetached starts the test binary as a helper and waits, with a
// timeout, for the marker file the helper writes.
//
// @created-by T025
// @spec FR-025
func TestStartDetached(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	t.Setenv(helperMarkerEnv, marker)

	if err := StartDetached([]string{os.Args[0], "-test.run=^TestHelperStartDetached$"}); err != nil {
		t.Fatalf("StartDetached: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("helper process did not write the marker file within 10s")
}
