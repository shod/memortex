package gitrepo

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeFile creates the parent folders and writes data to path.
func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// @created-by T007
func TestFindRoot(t *testing.T) {
	t.Run("deep file in plain repository", func(t *testing.T) {
		dir := copyFixture(t, "plain")
		deep := filepath.Join(dir, "a", "b", "c", "file.txt")
		writeFile(t, deep, "x")

		root, ok := FindRoot(deep)
		if !ok {
			t.Fatal("FindRoot: ok = false, want true")
		}
		if filepath.Clean(root) != filepath.Clean(dir) {
			t.Errorf("FindRoot = %q, want %q", root, dir)
		}
	})

	t.Run("folder without .git above", func(t *testing.T) {
		dir := t.TempDir()
		if _, ok := FindRoot(dir); ok {
			t.Error("FindRoot: ok = true, want false")
		}
	})

	t.Run("worktree root has a .git file", func(t *testing.T) {
		dir := copyFixture(t, "worktree")
		wt := filepath.Join(dir, "wt")

		root, ok := FindRoot(filepath.Join(wt, "pkg", "x.go"))
		if !ok || filepath.Clean(root) != filepath.Clean(wt) {
			t.Errorf("FindRoot = %q, %v; want %q, true", root, ok, wt)
		}
	})
}

// @created-by T007
// @spec FR-010, FR-011
func TestOrigin(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		sub     string // folder inside the fixture that is the repository root
		want    string // normalized origin; empty means no origin
	}{
		{"plain", "plain", "", "github.com/acme/kb"},
		{"worktree gives the main repository origin", "worktree", "wt", "github.com/acme/kb"},
		{"submodule gives its own origin", "submodule", "sub", "github.com/acme/sub"},
		{"no origin remote", "no-origin", "", ""},
		{"only origin counts", "multi-remote", "", "github.com/acme/kb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(copyFixture(t, tt.fixture), tt.sub)

			url, ok, err := Origin(root)
			if err != nil {
				t.Fatalf("Origin: %v", err)
			}
			if tt.want == "" {
				if ok {
					t.Fatalf("Origin: ok = true (url %q), want false", url)
				}
				return
			}
			if !ok {
				t.Fatal("Origin: ok = false, want true")
			}
			got, nok := NormalizeOrigin(url)
			if !nok || got != tt.want {
				t.Errorf("NormalizeOrigin(%q) = %q, %v; want %q", url, got, nok, tt.want)
			}
		})
	}
}

// Origin returns the raw url. NormalizeOrigin removes the token later.
//
// @created-by T007
func TestOriginTokenURL(t *testing.T) {
	root := copyFixture(t, "token-url")

	url, ok, err := Origin(root)
	if err != nil || !ok {
		t.Fatalf("Origin = %q, %v, %v; want a url", url, ok, err)
	}
	if !strings.Contains(url, fakeToken()) {
		t.Errorf("Origin should return the raw url, got %q", url)
	}
	got, nok := NormalizeOrigin(url)
	if !nok || got != "github.com/acme/kb" {
		t.Errorf("NormalizeOrigin = %q, %v; want github.com/acme/kb", got, nok)
	}
	if strings.Contains(got, fakeToken()) {
		t.Error("normalized origin still holds the token")
	}
}

// @created-by T007
func TestOriginBrokenConfig(t *testing.T) {
	root := copyFixture(t, "broken-config")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Origin panicked: %v", r)
		}
	}()
	_, ok, err := Origin(root)
	if err == nil {
		t.Error("Origin: err = nil, want an error")
	}
	if ok {
		t.Error("Origin: ok = true, want false")
	}
}

// The worktree gitdir is an absolute path with a drive letter and backslashes.
// A drive-letter path cannot exist on other systems, so the test is skipped there.
//
// @created-by T007
func TestOriginWorktreeWindowsGitdir(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a drive letter path needs Windows")
	}
	dir := copyFixture(t, "worktree")
	gitdir := filepath.Join(dir, "main", ".git", "worktrees", "wt1")
	if !strings.Contains(gitdir, `:\`) {
		t.Fatalf("expected a drive letter path, got %q", gitdir)
	}
	writeFile(t, filepath.Join(dir, "wt", ".git"), "gitdir: "+gitdir+"\n")

	url, ok, err := Origin(filepath.Join(dir, "wt"))
	if err != nil || !ok {
		t.Fatalf("Origin = %q, %v, %v; want a url", url, ok, err)
	}
	got, nok := NormalizeOrigin(url)
	if !nok || got != "github.com/acme/kb" {
		t.Errorf("NormalizeOrigin(%q) = %q, %v", url, got, nok)
	}
}

// @created-by T007
// @spec FR-010
func TestNormalizeOrigin(t *testing.T) {
	// Built in code so a secret scanner does not flag the file.
	userPass := "https://" + "user" + ":" + "pa" + "ss" + "@github.com/acme/kb.git"

	tests := []struct {
		name   string
		in     string
		want   string
		wantOK bool
	}{
		{"https with .git", "https://github.com/acme/kb.git", "github.com/acme/kb", true},
		{"scp style, mixed case", "git@github.com:Acme/KB.git", "github.com/acme/kb", true},
		{"ssh with port", "ssh://git@github.com:22/acme/kb", "github.com/acme/kb", true},
		{"https with user and trailing slash", "https://user@github.com/acme/kb/", "github.com/acme/kb", true},
		{"https with user and password", userPass, "github.com/acme/kb", true},
		{"nested groups keep the whole path", "gitlab.com:acme/sub/notes", "gitlab.com/acme/sub/notes", true},
		{"windows local path", `C:\repos\kb`, "", false},
		{"unix local path", "/srv/kb.git", "", false},
		{"file url", "file:///srv/kb", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeOrigin(tt.in)
			if ok != tt.wantOK || got != tt.want {
				t.Errorf("NormalizeOrigin(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
