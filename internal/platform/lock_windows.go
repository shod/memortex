//go:build windows

package platform

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// acquire opens path and takes an exclusive LockFileEx lock on its first
// byte. The handle is opened without FILE_SHARE_DELETE, so the file cannot be
// deleted while the lock is held. A missing file is created.
//
// @created-by T025
// @spec FR-013
func acquire(path string) (func() error, error) {
	h, err := openLockFile(path, windows.OPEN_ALWAYS)
	if err != nil {
		return nil, err
	}
	return lockHandle(h)
}

// probe reports whether another holder owns the lock at path. It opens the
// file with OPEN_EXISTING, so it never creates it: a missing file or folder
// means the lock is not held.
//
// @created-by T026
// @spec FR-004
// @spec FR-013
func probe(path string) (bool, error) {
	h, err := openLockFile(path, windows.OPEN_EXISTING)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	release, err := lockHandle(h)
	if errors.Is(err, ErrLocked) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, release()
}

// openLockFile opens the lock file at path with the given creation disposition.
//
// @created-by T026
// @spec FR-013
func openLockFile(path string, disposition uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("lock path: %w", err)
	}
	h, err := windows.CreateFile(name,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, disposition, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("open lock file: %w", err)
	}
	return h, nil
}

// lockHandle takes the exclusive lock on h without waiting. On failure it
// closes h. The returned function unlocks and closes h.
//
// @created-by T026
// @spec FR-013
func lockHandle(h windows.Handle) (func() error, error) {
	ol := new(windows.Overlapped)
	err := windows.LockFileEx(h,
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if err != nil {
		_ = windows.CloseHandle(h)
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock file: %w", err)
	}
	return func() error {
		unlockErr := windows.UnlockFileEx(h, 0, 1, 0, new(windows.Overlapped))
		closeErr := windows.CloseHandle(h)
		return errors.Join(unlockErr, closeErr)
	}, nil
}
