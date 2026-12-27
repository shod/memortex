package gitrepo

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Git cannot commit a nested ".git" folder or file, so every fixture stores
// it as "dot-git". copyFixture copies a fixture to a temp folder and renames
// each "dot-git" entry (file or folder) to ".git".
//
// Secret scanners flag a token-like string, so the token-url fixture holds
// the placeholder tokenPlaceholder. copyFixture replaces it with a fake token
// that is built in code and never stored in a file.
//
// The worktree fixture stores its gitdir path with mainPlaceholder.
// copyFixture rewrites it to the absolute path of the main repository in the
// temp folder. The submodule gitdir stays relative on purpose, so tests cover
// both forms.

const (
	tokenPlaceholder = "{{TOKEN}}"
	mainPlaceholder  = "{{MAIN}}"
)

// fakeToken returns a GitHub-like token built at run time: "ghp_" + 36 letters.
func fakeToken() string {
	return "ghp_" + strings.Repeat("a", 36)
}

// copyFixture copies testdata/<name> to t.TempDir() and returns that folder.
func copyFixture(t *testing.T, name string) string {
	t.Helper()

	src := filepath.Join("testdata", name)
	dst := t.TempDir()

	var renames []string
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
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

	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == "dot-git" {
			renames = append(renames, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan fixture %q: %v", name, err)
	}
	// Rename the deepest paths first so a parent rename does not break a child path.
	sort.Slice(renames, func(i, j int) bool { return len(renames[i]) > len(renames[j]) })
	for _, p := range renames {
		if err := os.Rename(p, filepath.Join(filepath.Dir(p), ".git")); err != nil {
			t.Fatalf("rename dot-git in %q: %v", name, err)
		}
	}

	mainRepo := filepath.Join(dst, "main")
	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		out := strings.ReplaceAll(text, tokenPlaceholder, fakeToken())
		out = strings.ReplaceAll(out, mainPlaceholder, filepath.ToSlash(mainRepo))
		if out == text {
			return nil
		}
		return os.WriteFile(path, []byte(out), 0o600)
	})
	if err != nil {
		t.Fatalf("rewrite fixture %q: %v", name, err)
	}

	return dst
}

func TestCopyFixture(t *testing.T) {
	tests := []struct {
		name   string
		dotGit string // path of the .git entry, relative to the copy
	}{
		{"plain", ".git"},
		{"no-origin", ".git"},
		{"multi-remote", ".git"},
		{"token-url", ".git"},
		{"broken-config", ".git"},
		{"worktree", filepath.Join("wt", ".git")},
		{"submodule", filepath.Join("sub", ".git")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := copyFixture(t, tt.name)

			if _, err := os.Stat(filepath.Join(root, tt.dotGit)); err != nil {
				t.Fatalf(".git entry missing: %v", err)
			}
			err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err == nil && d.Name() == "dot-git" {
					t.Errorf("dot-git entry left: %s", path)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCopyFixtureTokenURL(t *testing.T) {
	root := copyFixture(t, "token-url")
	data, err := os.ReadFile(filepath.Join(root, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, tokenPlaceholder) {
		t.Error("token placeholder not replaced")
	}
	if !strings.Contains(text, "url = https://"+fakeToken()+"@github.com/acme/kb.git") {
		t.Errorf("token URL missing in config:\n%s", text)
	}
}

func TestCopyFixtureWorktreeGitdirAbsolute(t *testing.T) {
	root := copyFixture(t, "worktree")
	data, err := os.ReadFile(filepath.Join(root, "wt", ".git"))
	if err != nil {
		t.Fatal(err)
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
	if !filepath.IsAbs(gitdir) {
		t.Fatalf("gitdir is not absolute: %q", gitdir)
	}
	if _, err := os.Stat(filepath.Join(filepath.FromSlash(gitdir), "commondir")); err != nil {
		t.Errorf("gitdir does not point to the worktree folder: %v", err)
	}
}

func TestCopyFixtureSubmoduleGitdirRelative(t *testing.T) {
	root := copyFixture(t, "submodule")
	data, err := os.ReadFile(filepath.Join(root, "sub", ".git"))
	if err != nil {
		t.Fatal(err)
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
	if filepath.IsAbs(gitdir) {
		t.Fatalf("gitdir should stay relative: %q", gitdir)
	}
}
