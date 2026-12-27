package bundle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sectionRoot writes the files (slash path to text) under a new folder and returns it.
func sectionRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestReadSectionLayersAndLimits checks the layer order, the file limits and the problems of a
// section folder.
//
// @created-by T031
// @spec FR-019
func TestReadSectionLayersAndLimits(t *testing.T) {
	files := map[string]string{
		"bundle.yaml":              "version: 1\nid: t\npacks:\n  - p1\n",
		"examples/b.yaml":          "b",
		"examples/a.yaml":          "a",
		"examples/big.yaml":        strings.Repeat("S", MaxSectionFileSize+1),
		"examples/sub/c.yaml":      "c",
		"packs/p1/examples/p.yaml": "p",
		"other/x.yaml":             "x",
	}
	root := sectionRoot(t, files)

	got, problems := ReadSection(root, "examples")
	var paths []string
	for _, f := range got {
		paths = append(paths, fmt.Sprintf("%s:%d:%s", f.Layer, f.Order, f.Path))
	}
	want := "pack:p1:0:packs/p1/examples/p.yaml,bundle:1:examples/a.yaml,bundle:1:examples/b.yaml"
	if strings.Join(paths, ",") != want {
		t.Errorf("files = %v, want %s", paths, want)
	}
	if len(problems) != 2 {
		t.Fatalf("problems = %+v, want 2", problems)
	}
	for _, p := range problems {
		if strings.Contains(p.Message, "SSS") {
			t.Errorf("problem holds file content: %q", p.Message)
		}
		if !p.Warning {
			t.Errorf("problem %+v is not a warning", p)
		}
	}
	if got, _ := ReadSection(root, "missing"); len(got) != 0 {
		t.Errorf("missing folder gave %d files", len(got))
	}
}

// TestReadSectionFileCount checks that a layer passes 200 files and gives one problem per later
// file.
//
// @created-by T031
func TestReadSectionFileCount(t *testing.T) {
	files := map[string]string{}
	for i := range MaxSectionFiles + 2 {
		files[fmt.Sprintf("examples/f%03d.yaml", i)] = "k"
	}
	got, problems := ReadSection(sectionRoot(t, files), "examples")
	if len(got) != MaxSectionFiles || len(problems) != 2 {
		t.Errorf("files = %d, problems = %d, want 200 and 2", len(got), len(problems))
	}
}

// TestUnknownFolders checks that the folders of the core and of the modules are not listed.
//
// @created-by T031
func TestUnknownFolders(t *testing.T) {
	root := sectionRoot(t, map[string]string{
		"profiles/a.yaml": "x", "workflows/a.yaml": "x", "packs/p/a.yaml": "x",
		"examples/a.yaml": "x", "other/a.yaml": "x", "zeta/a.yaml": "x", "bundle.yaml": "x", ".git/config": "x",
	})
	got := UnknownFolders(root, []string{"examples"})
	// The folder "workflows" is not a core folder (T052): it is unknown unless a module reads it.
	if strings.Join(got, ",") != "other,workflows,zeta" {
		t.Errorf("unknown = %v, want other,workflows,zeta", got)
	}
	got = UnknownFolders(root, []string{"examples", "workflows"})
	if strings.Join(got, ",") != "other,zeta" {
		t.Errorf("unknown with the workflows module = %v, want other,zeta", got)
	}
}

// TestLayerOfPath checks the layer of a path.
//
// @created-by T031
func TestLayerOfPath(t *testing.T) {
	for path, want := range map[string]Layer{
		"examples/a.yaml":          LayerBundle,
		"packs/p1/examples/a.yaml": "pack:p1",
		"packs/p1":                 LayerBundle,
	} {
		if got := LayerOfPath(path); got != want {
			t.Errorf("LayerOfPath(%q) = %q, want %q", path, got, want)
		}
	}
}
