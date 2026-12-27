//go:build !windows

package platform

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// acquire locks a folder next to path with flock(LOCK_EX|LOCK_NB).
//
// A lock on the file itself would not survive a delete: after os.Remove, a
// new open of the same path creates a new inode, and flock on it succeeds.
// The folder inode does not change, so deleting or re-creating run.lock
// does not matter. The file is still created as a visible marker.
//
// The lock folder is path + ".d" (run.lock.d). Each lock name has its own
// folder, so the daemon, the panel and the tray do not block each other.
//
// Raw descriptors (unix.Open) are used on purpose: the lock needs only an fd.
//
// @created-by T025
// @modified-by T026
// @spec FR-013
func acquire(path string) (func() error, error) {
	if err := unix.Mkdir(lockDirPath(path), 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return nil, fmt.Errorf("create lock folder: %w", err)
	}
	dirFD, err := lockDir(lockDirPath(path))
	if err != nil {
		return nil, err
	}
	markerFD, err := unix.Open(filepath.Clean(path), unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0o600)
	if err != nil {
		_ = unix.Close(dirFD)
		return nil, fmt.Errorf("create lock file: %w", err)
	}
	_ = unix.Close(markerFD)
	// Closing the descriptor releases the flock.
	return func() error { return unix.Close(dirFD) }, nil
}

// probe reports whether another holder owns the lock at path. It flocks the
// lock folder and never creates the marker file: a missing folder means the
// lock is not held.
//
// @created-by T026
// @spec FR-004
// @spec FR-013
func probe(path string) (bool, error) {
	dirFD, err := lockDir(lockDirPath(path))
	if errors.Is(err, ErrLocked) {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return false, unix.Close(dirFD)
}

// lockDirPath returns the lock folder of the lock file at path.
func lockDirPath(path string) string { return filepath.Clean(path) + ".d" }

// lockDir opens the directory dirPath and takes flock(LOCK_EX|LOCK_NB) on it.
// It returns the descriptor, or ErrLocked when another holder owns the lock.
//
// @created-by T026
// @spec FR-013
func lockDir(dirPath string) (int, error) {
	fd, err := unix.Open(filepath.Clean(dirPath), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open lock folder: %w", err)
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)
		if errors.Is(err, unix.EWOULDBLOCK) {
			return -1, ErrLocked
		}
		return -1, fmt.Errorf("lock folder: %w", err)
	}
	return fd, nil
}
