package platform

import "errors"

// ErrLocked reports that another holder owns the single-instance lock.
//
// @created-by T023
// @spec FR-013
var ErrLocked = errors.New("lock is held by another process")

// Lock is an acquired single-instance lock. The operating system frees it
// when the process ends, so a crash never blocks the next start.
//
// @created-by T023
// @modified-by T025
// @spec FR-013
type Lock struct {
	release func() error
}

// AcquireLock takes the exclusive lock on the file at path without waiting.
// It returns ErrLocked when another holder owns it.
//
// @created-by T023
// @modified-by T025
// @spec FR-013
func AcquireLock(path string) (*Lock, error) {
	release, err := acquire(path)
	if err != nil {
		return nil, err
	}
	return &Lock{release: release}, nil
}

// Release frees the lock. A second call does nothing.
//
// @created-by T023
// @modified-by T025
// @spec FR-013
func (l *Lock) Release() error {
	if l == nil || l.release == nil {
		return nil
	}
	release := l.release
	l.release = nil
	return release()
}

// ProbeLock reports whether the lock at path is held. It does not keep the lock.
// ProbeLock never creates the lock file: a missing file or folder means the
// lock is not held, so a read-only command leaves the data folder untouched.
//
// @created-by T023
// @modified-by T025
// @modified-by T026
// @spec FR-004
// @spec FR-013
func ProbeLock(path string) (held bool, err error) {
	return probe(path)
}
