//go:build windows

package platform

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// IsCloudPlaceholder reports whether the file is a cloud placeholder whose
// content is not stored locally. It reads the file attributes only and never
// opens the file, so no download starts. A missing file returns an error that
// satisfies errors.Is(err, fs.ErrNotExist).
//
// @created-by T015
// @spec FR-015
func IsCloudPlaceholder(path string) (bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, fmt.Errorf("cloud placeholder check %q: %w", path, err)
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		// windows.Errno maps ERROR_FILE_NOT_FOUND and ERROR_PATH_NOT_FOUND to fs.ErrNotExist.
		return false, fmt.Errorf("cloud placeholder check %q: %w", path, err)
	}
	return placeholderAttrs(attrs), nil
}

// placeholderAttrs reports whether the file attributes mark a cloud
// placeholder: content is recalled on data access, or the file is offline.
//
// @created-by T015
// @spec FR-015
func placeholderAttrs(attrs uint32) bool {
	const mask = windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS | windows.FILE_ATTRIBUTE_OFFLINE
	return attrs&mask != 0
}
