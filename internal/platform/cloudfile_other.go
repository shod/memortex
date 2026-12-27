//go:build !windows

package platform

import (
	"fmt"
	"os"
)

// IsCloudPlaceholder reports whether the file is a cloud placeholder whose
// content is not stored locally. Other systems have no such attribute that
// this project uses, so it only stats the file and always returns false. A
// missing file returns an error that satisfies errors.Is(err, fs.ErrNotExist).
//
// @created-by T015
// @spec FR-015
func IsCloudPlaceholder(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		return false, fmt.Errorf("cloud placeholder check %q: %w", path, err)
	}
	return false, nil
}
