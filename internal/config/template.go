package config

import (
	_ "embed" // required for the //go:embed directive below
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// link creates a hard link. Tests replace it to inject a link failure.
//
// @created-by T005
// @spec FR-006
var link = os.Link

// templateText is the config template text with "\n" line endings.
//
// @created-by T001
//
//go:embed template.toml
var templateText string

// Template returns the config template text with the line ending for goos.
//
// On windows every line ends with "\r\n"; on other systems with "\n".
//
// @created-by T001
// @modified-by T008
func Template(goos string) string {
	text := strings.ReplaceAll(templateText, "\r\n", "\n")
	if goos == "windows" {
		return strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

// EnsureFile creates the config file at path from the template when no file
// exists. It returns created=false and a nil error when a file exists.
//
// The file is written to a temp file in the same folder first, then hard-linked
// to path. The link fails when path exists, so an existing file is never
// touched, and a crash never leaves a half-written config. A link error other
// than "exists" is returned as is: there is no fallback write.
//
// @created-by T001
// @modified-by T009
// @spec FR-001, FR-005, FR-006
func EnsureFile(path, goos string) (created bool, err error) {
	info, err := os.Stat(path)
	switch {
	case err == nil:
		if info.IsDir() {
			return false, fmt.Errorf("config path %s is a directory", path)
		}
		return false, nil
	case !errors.Is(err, fs.ErrNotExist):
		return false, fmt.Errorf("stat config file %s: %w", path, err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, fmt.Errorf("create config folder %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return false, fmt.Errorf("create temp config file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	_, werr := tmp.WriteString(Template(goos))
	if werr == nil {
		werr = tmp.Chmod(0o600)
	}
	if werr == nil {
		werr = tmp.Sync()
	}
	cerr := tmp.Close()
	if werr != nil {
		return false, fmt.Errorf("write temp config file %s: %w", tmpName, werr)
	}
	if cerr != nil {
		return false, fmt.Errorf("close temp config file %s: %w", tmpName, cerr)
	}

	if err := link(tmpName, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return false, nil
		}
		return false, fmt.Errorf("create config file %s: %w", path, err)
	}
	return true, nil
}
