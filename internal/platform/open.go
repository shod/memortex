package platform

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
)

// NearestExistingDir returns path when it exists as a folder, otherwise its
// nearest parent folder that exists, otherwise an empty string.
//
// @created-by T026
// @modified-by T034
// @spec FR-024
func NearestExistingDir(path string) string {
	if path == "" {
		return ""
	}
	for p := filepath.Clean(path); ; {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return ""
		}
		p = parent
	}
}

// OpenFolderCommand returns the argument list that opens dir in the file
// manager of the given operating system: explorer.exe for "windows" and
// xdg-open for the others.
//
// @created-by T026
// @modified-by T034
// @spec FR-024
func OpenFolderCommand(goos, dir string) []string {
	if goos == "windows" {
		return []string{"explorer.exe", dir}
	}
	return []string{"xdg-open", dir}
}

// OpenURLCommand returns the argument list that opens url in the default
// browser of the given operating system: rundll32.exe url.dll,FileProtocolHandler
// for "windows" and xdg-open for the others. The URL stays one argument.
//
// @created-by T018
// @spec FR-004
func OpenURLCommand(goos, url string) []string {
	if goos == "windows" {
		return []string{"rundll32.exe", "url.dll,FileProtocolHandler", url}
	}
	return []string{"xdg-open", url}
}

// errURLScheme is returned by OpenURL for a URL that is not http or https.
var errURLScheme = errors.New("platform: only http and https URLs can be opened")

// checkOpenURL accepts only absolute http and https URLs, so a crafted value
// can never start another program or file handler.
//
// @created-by T021
// @spec FR-004
func checkOpenURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errURLScheme
	}
	return nil
}
