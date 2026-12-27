package gitrepo

import (
	"os"
	"path/filepath"
)

// FindRoot walks up from path to the first folder that holds a ".git" entry
// (a folder or a file) and returns that folder.
//
// @created-by T007
// @modified-by T008
// @spec FR-010
func FindRoot(path string) (root string, ok bool) {
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
