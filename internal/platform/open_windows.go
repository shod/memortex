//go:build windows

package platform

import "golang.org/x/sys/windows"

// OpenFolder opens dir in Explorer. It returns once the command has started.
// It asks the shell to open the folder with SW_SHOWNORMAL (ShellExecute), not
// StartDetached: Explorer opens the folder window with the show flag of its
// start, and StartDetached hides the window. No command line is built, so a
// path with spaces is safe.
//
// @created-by T026
// @modified-by T034
// @spec FR-024
func OpenFolder(dir string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// OpenURL opens an http or https URL in the default browser. It returns once
// the command has started. Other schemes are rejected.
//
// @created-by T021
// @spec FR-004
func OpenURL(rawURL string) error {
	if err := checkOpenURL(rawURL); err != nil {
		return err
	}
	return StartDetached(OpenURLCommand("windows", rawURL))
}
