package markdown

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyFixture copies the folder testdata/<name> to a new temporary directory
// and returns the path of the copy. A folder called dot-git is renamed to
// .git, because git cannot store a real .git folder inside the repository.
//
// @created-by T003
func copyFixture(t *testing.T, name string) string {
	t.Helper()

	src := filepath.Join("testdata", name)
	dst := t.TempDir()

	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, renameDotGit(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copy fixture %q: %v", name, err)
	}
	return dst
}

// renameDotGit renames every path element called dot-git to .git.
//
// @created-by T003
func renameDotGit(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, el := range parts {
		if el == "dot-git" {
			parts[i] = ".git"
		}
	}
	return filepath.Join(parts...)
}

// TestCopyFixtureBasic checks that the helper copies a fixture folder and
// renames dot-git to .git.
//
// @created-by T003
func TestCopyFixtureBasic(t *testing.T) {
	root := copyFixture(t, "basic")

	for _, rel := range []string{"a.md", "drafts/d.md", ".git/config.md"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("expected %s in the copy: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "dot-git")); err == nil {
		t.Error("dot-git must be renamed to .git")
	}
}
