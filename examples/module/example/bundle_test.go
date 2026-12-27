package example_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// bundleBase returns the files of a valid bundle with one pack.
func bundleBase() map[string]string {
	return map[string]string{
		"bundle.yaml":  "version: 1\nid: example-team\npacks:\n  - p1\n",
		"sources.yaml": "version: 1\nrepos: []\nfolders: []\n",
	}
}

// startBundle starts a daemon with the example module and the bundle files.
func startBundle(t *testing.T, files map[string]string) (*exttest.Kit, ext.Module) {
	t.Helper()
	m := example.New()
	k := exttest.Start(t, exttest.Options{Modules: []ext.Module{m}, Bundle: files})
	return k, m
}

// waitLoads waits until the module got at least n loads and returns the last one. It uses a
// bounded wait on the real clock; the fake clock moves only in Kit.WriteBundle.
func waitLoads(t *testing.T, m ext.Module, n int) ext.BundleLoad {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if loads := example.BundleLoads(m); len(loads) >= n {
			return loads[len(loads)-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("bundle loads = %d, want at least %d", len(example.BundleLoads(m)), n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// paths returns the paths of the files of a load, in order.
func paths(in ext.BundleLoad) []string {
	out := make([]string, 0, len(in.Files))
	for _, f := range in.Files {
		out = append(out, f.Path)
	}
	return out
}

// TestBundleSectionLoadOrderAndChange checks that Load gets the files of the registered folder
// with the pack file first, that a folder that nobody registered gives no error, and that Load
// runs again after Kit.WriteBundle with a changed file.
//
// @created-by T031
// @spec FR-019
func TestBundleSectionLoadOrderAndChange(t *testing.T) {
	files := bundleBase()
	files["examples/a.yaml"] = "a: 1\n"
	files["packs/p1/examples/b.yaml"] = "b: 1\n"
	files["other/x.yaml"] = "x: 1\n"
	k, m := startBundle(t, files)

	first := waitLoads(t, m, 1)
	want := "packs/p1/examples/b.yaml,examples/a.yaml"
	if got := strings.Join(paths(first), ","); got != want {
		t.Fatalf("files = %s, want %s", got, want)
	}
	if first.Files[0].Layer != "pack:p1" || first.Files[1].Layer != "bundle" || first.Files[0].Order >= first.Files[1].Order {
		t.Errorf("layers = %+v, want pack:p1 before bundle", first.Files)
	}
	if string(first.Files[1].Data) != "a: 1\n" {
		t.Errorf("data = %q, want the file text", first.Files[1].Data)
	}
	if len(first.Problems) != 0 {
		t.Errorf("problems = %+v, want none", first.Problems)
	}
	// The folder other/ is not an error. The carder line about the missing claude command is not
	// about the bundle, so only the lines that name the bundle count.
	for _, line := range strings.Split(k.Log(), "\n") {
		if strings.Contains(line, "bundle") && (strings.Contains(line, `"level":"ERROR"`) || strings.Contains(line, `"level":"WARN"`)) {
			t.Errorf("a bundle line is a warning or an error: %s", line)
		}
	}

	n := len(example.BundleLoads(m))
	k.WriteBundle(map[string]string{"examples/a.yaml": "a: 2222\n"})
	last := waitLoads(t, m, n+1)
	if string(last.Files[len(last.Files)-1].Data) != "a: 2222\n" {
		t.Errorf("data after the change = %q, want the new text", last.Files[len(last.Files)-1].Data)
	}
}

// TestBundleSectionLargeFile checks that a file of 300 KiB is not passed, and that the one
// problem names the file and has no file content.
//
// @created-by T031
// @spec FR-019
func TestBundleSectionLargeFile(t *testing.T) {
	files := bundleBase()
	files["examples/a.yaml"] = "a: 1\n"
	files["examples/big.yaml"] = strings.Repeat("TOPSECRETTEXT ", 300*1024/14+1)
	_, m := startBundle(t, files)

	in := waitLoads(t, m, 1)
	if got := strings.Join(paths(in), ","); got != "examples/a.yaml" {
		t.Errorf("files = %s, want only examples/a.yaml", got)
	}
	if len(in.Problems) != 1 {
		t.Fatalf("problems = %+v, want 1", in.Problems)
	}
	p := in.Problems[0]
	if p.Path != "examples/big.yaml" || p.Layer != "bundle" {
		t.Errorf("problem = %+v, want the large file of the bundle layer", p)
	}
	if strings.Contains(p.Message, "TOPSECRET") || p.Message == "" {
		t.Errorf("problem message = %q, want a text without file content", p.Message)
	}
}

// TestBundleSectionFileLimit checks that 201 files in one layer give 200 files and one problem.
//
// @created-by T031
// @spec FR-019
func TestBundleSectionFileLimit(t *testing.T) {
	files := bundleBase()
	for i := 0; i <= 200; i++ {
		files[fmt.Sprintf("examples/f%03d.yaml", i)] = "k: v\n"
	}
	_, m := startBundle(t, files)

	in := waitLoads(t, m, 1)
	if len(in.Files) != 200 {
		t.Errorf("files = %d, want 200", len(in.Files))
	}
	if len(in.Problems) != 1 || in.Problems[0].Path != "examples/f200.yaml" {
		t.Errorf("problems = %+v, want one problem for the 201st file", in.Problems)
	}
}

// TestBundleSectionNestedFolder checks that a nested folder gives a problem and that its files
// are not passed.
//
// @created-by T031
// @spec FR-019
func TestBundleSectionNestedFolder(t *testing.T) {
	files := bundleBase()
	files["examples/a.yaml"] = "a: 1\n"
	files["examples/sub/c.yaml"] = "c: 1\n"
	_, m := startBundle(t, files)

	in := waitLoads(t, m, 1)
	if got := strings.Join(paths(in), ","); got != "examples/a.yaml" {
		t.Errorf("files = %s, want only examples/a.yaml", got)
	}
	if len(in.Problems) != 1 || in.Problems[0].Path != "examples/sub" || in.Problems[0].Layer != "bundle" {
		t.Errorf("problems = %+v, want one problem for the nested folder", in.Problems)
	}
}

// TestBundleCheckShowsSectionProblems checks that `memortex bundle check` shows the section
// problems of the example module: the core runs Load of the section with a daemon that refuses
// writes, and the Load of the example module does not fail on it.
//
// @created-by T032
// @spec FR-019
func TestBundleCheckShowsSectionProblems(t *testing.T) {
	files := bundleBase()
	files["examples/a.yaml"] = "a: 1\n"
	files["examples/big.yaml"] = strings.Repeat("TOPSECRETTEXT ", 300*1024/14+1)
	files["examples/sub/c.yaml"] = "c: 1\n"
	files["packs/p1/examples/b.yaml"] = "b: 1\n"
	files["other/x.yaml"] = "x: 1\n"
	k, m := startBundle(t, files)
	waitLoads(t, m, 1)
	n := len(example.BundleLoads(m))

	res := k.CLI("bundle", "check")
	if res.Code != 0 {
		t.Fatalf("exit = %d, want 0; stdout %q stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	want := "warning: examples/big.yaml:1:1: file is not passed: it is larger than 256 KiB\n" +
		"warning: examples/sub:1:1: nested folder is ignored\n" +
		"skipped: other/ (no module in this build reads it)\n"
	if res.Stdout != want {
		t.Errorf("stdout = %q, want %q", res.Stdout, want)
	}
	if strings.Contains(res.Stdout, "TOPSECRET") {
		t.Error("the output holds file content")
	}
	// The dry run is one more call of Load in the kit process; it is not a write of the daemon.
	if got := len(example.BundleLoads(m)); got != n+1 {
		t.Errorf("Load calls = %d, want %d (one dry run)", got, n+1)
	}
}
