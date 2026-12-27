package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/ext"
)

// bundleCheckFiles returns the files of a valid bundle.
func bundleCheckFiles() map[string]string {
	return map[string]string{
		"bundle.yaml":  "version: 1\nid: team\n",
		"sources.yaml": "version: 1\nrepos: []\nfolders: []\n",
	}
}

// dryRunLog records what the section Load of the test module saw.
type dryRunLog struct {
	mu       sync.Mutex
	loads    int
	writeErr error
	files    int
}

// sectionModule returns a module that reads the folder `examples`. Load tries one write.
func sectionModule(log *dryRunLog, loadErr error) ext.Module {
	return testModule{name: "sect", reg: func(r *ext.Registry) error {
		r.BundleSection(ext.BundleSection{Folder: "examples", Load: func(ctx context.Context, d ext.Daemon, in ext.BundleLoad) error {
			err := d.Write(ctx, func(ext.Tx) error { return nil })
			log.mu.Lock()
			defer log.mu.Unlock()
			log.loads++
			log.writeErr = err
			log.files = len(in.Files)
			return loadErr
		}})
		return nil
	}}
}

// runBundleCheck writes the bundle files and the config, then runs `bundle` with args and
// returns the exit code and the streams. A nil files map means no bundle in the config.
func runBundleCheck(t *testing.T, files map[string]string, mods []ext.Module, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	cfgText := ""
	if files != nil {
		root := filepath.Join(dir, "bundle")
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, text := range files {
			p := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cfgText = "[bundle]\npath = '" + root + "'\n"
	}
	cfgPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(cfgText), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(key string) string {
		switch key {
		case "MEMORTEX_DATA_DIR":
			return filepath.Join(dir, "data")
		case "MEMORTEX_CONFIG":
			return cfgPath
		}
		return ""
	}
	var out, errOut bytes.Buffer
	code = MainWith(append([]string{"bundle"}, args...), &out, &errOut, env, mods)
	if entries, readErr := os.ReadDir(filepath.Join(dir, "data")); readErr == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".db") {
				t.Errorf("bundle check created the database %s", e.Name())
			}
		}
	}
	return code, out.String(), errOut.String()
}

// TestBundleCheckWarningsExitZero checks the text lines of a warning problem of a module
// section and of the unknown folders, and exit 0.
//
// @created-by T032
// @spec FR-019
func TestBundleCheckWarningsExitZero(t *testing.T) {
	files := bundleCheckFiles()
	files["examples/a.yaml"] = "a: 1\n"
	files["examples/nested/b.yaml"] = "b: 1\n"
	files["other/x.yaml"] = "x: 1\n"
	files["zeta/x.yaml"] = "x: 1\n"
	var log dryRunLog
	code, stdout, stderr := runBundleCheck(t, files, []ext.Module{sectionModule(&log, nil)}, "check")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stdout %q stderr %q", code, stdout, stderr)
	}
	want := "warning: examples/nested:1:1: nested folder is ignored\n" +
		"skipped: other/ (no module in this build reads it)\n" +
		"skipped: zeta/ (no module in this build reads it)\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if log.loads != 1 || log.files != 1 {
		t.Errorf("Load calls = %d with %d files, want 1 call with 1 file", log.loads, log.files)
	}
	if log.writeErr == nil {
		t.Error("the dry run daemon accepted a write")
	}
}

// TestBundleCheckErrorExitOne checks that a clean bundle gives no output and that an
// error-level problem gives exit 1.
//
// @created-by T032
// @spec FR-019
func TestBundleCheckErrorExitOne(t *testing.T) {
	code, stdout, stderr := runBundleCheck(t, bundleCheckFiles(), nil, "check")
	if code != ExitOK || stdout != "" {
		t.Fatalf("clean bundle: exit = %d, stdout %q, stderr %q; want 0 and no output", code, stdout, stderr)
	}
	files := bundleCheckFiles()
	files["bundle.yaml"] = "version: 1\nid: [\n"
	code, stdout, _ = runBundleCheck(t, files, nil, "check")
	if code != ExitFailure {
		t.Errorf("exit = %d, want 1", code)
	}
	if !strings.HasPrefix(stdout, "error: bundle.yaml:") {
		t.Errorf("stdout = %q, want a line that starts with `error: bundle.yaml:`", stdout)
	}
}

// TestBundleCheckLoadErrorIsProblem checks that a failed section Load is an error-level
// problem with a fixed message, and that a safe error text is shown.
//
// @created-by T032
// @spec FR-019
func TestBundleCheckLoadErrorIsProblem(t *testing.T) {
	files := bundleCheckFiles()
	files["examples/a.yaml"] = "a: 1\n"
	var log dryRunLog
	code, stdout, _ := runBundleCheck(t, files, []ext.Module{sectionModule(&log, errors.New("secret detail"))}, "check")
	if code != ExitFailure {
		t.Errorf("exit = %d, want 1", code)
	}
	if want := "error: examples:1:1: section load failed\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	safe := &ext.SafeError{Err: errors.New("x"), Text: "bad example file"}
	_, stdout, _ = runBundleCheck(t, files, []ext.Module{sectionModule(&log, safe)}, "check")
	if want := "error: examples:1:1: section load failed: bad example file\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// TestBundleCheckNoBundleExitThree checks exit 3 with no bundle in the config.
//
// @created-by T032
// @spec FR-019
func TestBundleCheckNoBundleExitThree(t *testing.T) {
	code, stdout, stderr := runBundleCheck(t, nil, nil, "check")
	if code != ExitConfig {
		t.Errorf("exit = %d, want 3", code)
	}
	if stdout != "" || !strings.Contains(stderr, "no bundle is configured") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
}

// TestBundleCheckJSON checks that --json prints the same data as the text.
//
// @created-by T032
// @spec FR-019
func TestBundleCheckJSON(t *testing.T) {
	files := bundleCheckFiles()
	files["examples/nested/b.yaml"] = "b: 1\n"
	files["other/x.yaml"] = "x: 1\n"
	var log dryRunLog
	code, stdout, _ := runBundleCheck(t, files, []ext.Module{sectionModule(&log, nil)}, "check", "--json")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0", code)
	}
	var got bundleCheckJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, stdout)
	}
	want := bundleProblemJSON{Level: "warning", File: "examples/nested", Line: 1, Column: 1, Message: "nested folder is ignored"}
	if len(got.Problems) != 1 || got.Problems[0] != want {
		t.Errorf("problems = %+v, want [%+v]", got.Problems, want)
	}
	if len(got.Skipped) != 1 || got.Skipped[0] != "other" {
		t.Errorf("skipped = %v, want [other]", got.Skipped)
	}
	// A clean bundle gives lists, never null.
	_, stdout, _ = runBundleCheck(t, bundleCheckFiles(), nil, "check", "--json")
	if strings.TrimSpace(stdout) != `{"problems":[],"skipped":[]}` {
		t.Errorf("clean stdout = %q", stdout)
	}
}

// TestBundleCheckUsage checks the usage errors and the help.
//
// @created-by T032
func TestBundleCheckUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"nope"}, {"check", "extra"}, {"check", "--bogus"}} {
		if code, _, _ := runBundleCheck(t, bundleCheckFiles(), nil, args...); code != ExitUsage {
			t.Errorf("%v: exit = %d, want 2", args, code)
		}
	}
	code, stdout, _ := runBundleCheck(t, bundleCheckFiles(), nil, "check", "-h")
	if code != ExitOK || !strings.Contains(stdout, `"skipped"`) || !strings.Contains(stdout, "skipped: <folder>/") {
		t.Errorf("help: exit = %d, stdout %q", code, stdout)
	}
}
