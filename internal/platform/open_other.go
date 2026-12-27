//go:build !windows

package platform

// OpenFolder opens dir in the file manager (xdg-open). It returns once the
// command has started.
//
// @created-by T026
// @modified-by T034
// @spec FR-024
func OpenFolder(dir string) error {
	return StartDetached(OpenFolderCommand("linux", dir))
}

// OpenURL opens an http or https URL in the default browser (xdg-open). It
// returns once the command has started. Other schemes are rejected.
//
// @created-by T021
// @spec FR-004
func OpenURL(rawURL string) error {
	if err := checkOpenURL(rawURL); err != nil {
		return err
	}
	return StartDetached(OpenURLCommand("linux", rawURL))
}
