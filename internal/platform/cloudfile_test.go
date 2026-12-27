package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestIsCloudPlaceholderNormalFile checks that a regular local file is not a placeholder.
//
// @created-by T014
// @spec FR-015
func TestIsCloudPlaceholderNormalFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := IsCloudPlaceholder(path)
	if err != nil {
		t.Fatalf("IsCloudPlaceholder: %v", err)
	}
	if got {
		t.Fatal("a normal file must not be a placeholder")
	}
}

// TestIsCloudPlaceholderMissingFile checks that a missing file returns fs.ErrNotExist.
//
// @created-by T014
// @spec FR-015
func TestIsCloudPlaceholderMissingFile(t *testing.T) {
	_, err := IsCloudPlaceholder(filepath.Join(t.TempDir(), "missing.md"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want fs.ErrNotExist", err)
	}
}
