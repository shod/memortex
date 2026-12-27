package panel

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/version"
)

// Tests of the memortex-panel command line: version and usage errors. Nothing
// here starts a server or opens a browser.
//
// @created-by T022
// @spec FR-001, FR-092

func runMain(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Main(args, &out, &errOut, func(string) string { return "" })
	return code, out.String(), errOut.String()
}

func TestMain_Version(t *testing.T) {
	oldV, oldC, oldD := version.Version, version.Commit, version.BuildDate
	t.Cleanup(func() { version.Version, version.Commit, version.BuildDate = oldV, oldC, oldD })
	version.Version, version.Commit, version.BuildDate = "1.2.3", "abc123", "2026-11-04T10:00:00Z"

	code, stdout, stderr := runMain("--version")

	if code != 0 {
		t.Errorf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "memortex-panel 1.2.3 (abc123, 2026-11-04T10:00:00Z)\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestMain_UsageErrors(t *testing.T) {
	cases := map[string][]string{
		"unknown command":      {"frobnicate"},
		"unknown flag":         {"open", "--nope"},
		"port on open":         {"open", "--port", "5000"},
		"extra argument":       {"serve", "extra"},
		"port out of range":    {"serve", "--port", "70000"},
		"port not a number":    {"serve", "--port", "abc"},
		"flag without a value": {"serve", "--data-dir"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runMain(args...)
			if code != 2 {
				t.Errorf("exit = %d, want 2", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.Contains(stderr, "Usage:") {
				t.Errorf("stderr has no usage text: %q", stderr)
			}
		})
	}
}

func TestMain_Help(t *testing.T) {
	code, stdout, _ := runMain("serve", "--help")
	if code != 0 || !strings.Contains(stdout, "Usage:") {
		t.Errorf("exit = %d, stdout = %q, want 0 and the usage text", code, stdout)
	}
}
