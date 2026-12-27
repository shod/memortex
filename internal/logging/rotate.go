package logging

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// logFileMode is the permission of log files: the owner only.
const logFileMode = 0o600

// rename renames a log file. It is a variable so a test can make a rotation
// fail.
var rename = os.Rename

// RotatingWriter writes to a log file and rotates it by size.
//
// Files are named <path>, <path>.1 ... <path>.<maxFiles>; .1 is the newest
// rotated file. All methods are safe for concurrent use.
//
// Size bound (SC-009): one file stays at or below maxBytes, and all files
// together at or below (maxFiles+1) x maxBytes, only when every record is
// smaller than maxBytes. A larger record goes whole into a fresh file. A
// failed rotation also lets the current file grow past maxBytes until a later
// rotation succeeds.
//
// @created-by T044
// @modified-by T046
// @spec FR-024
type RotatingWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	maxFiles int
	file     *os.File // nil after a failed reopen; Write tries to open it again
	size     int64
	// retryAt is the file size from which Write may try to rotate again after
	// a failed rotation; 0 means no back-off.
	retryAt int64
	closed  bool // set by Close; Write then returns os.ErrClosed
}

// NewRotatingWriter opens path for appending. A write that would push the
// file past maxBytes first rotates it; files above maxFiles are deleted.
// The parent folder is created when it does not exist. An existing file is
// appended to and its size counts toward maxBytes. A maxFiles below 1 is
// treated as 1.
//
// @created-by T044
// @modified-by T046
// @spec FR-024
func NewRotatingWriter(path string, maxBytes int64, maxFiles int) (*RotatingWriter, error) {
	path = filepath.Clean(path)
	if maxFiles < 1 {
		maxFiles = 1
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create log folder: %w", err)
	}
	w := &RotatingWriter{path: path, maxBytes: maxBytes, maxFiles: maxFiles}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

// open opens the current log file for appending and reads its size.
//
// @created-by T046
// @spec FR-024
func (w *RotatingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, logFileMode)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat log file: %w", err)
	}
	w.file = f
	w.size = info.Size()
	return nil
}

// Write writes p without splitting it across files. It rotates first when p
// would push a non-empty file past maxBytes, so one oversized write still goes
// whole into a fresh file.
//
// If the rotation fails, the write is not lost: it goes to the current file
// when that can still be opened, and the rotation error is returned once with
// the full byte count. Back-off rule: after a failed rotation, Write does not
// try to rotate again until at least another maxBytes/4 bytes (minimum 1) are
// written to the current file. This keeps a held lock (for example a log
// viewer on Windows) from costing a close, rename and reopen on every record.
//
// After Close, Write returns os.ErrClosed and never reopens the file.
//
// @created-by T044
// @modified-by T046
// @spec FR-024
func (w *RotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return 0, os.ErrClosed
	}
	var rotateErr error
	if w.file != nil && w.size > 0 && w.size+int64(len(p)) > w.maxBytes && w.size >= w.retryAt {
		rotateErr = w.rotate()
		if rotateErr == nil {
			w.retryAt = 0
		}
	}
	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, errors.Join(rotateErr, err)
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	if rotateErr != nil {
		w.retryAt = w.size + max(w.maxBytes/4, 1)
	}
	if err != nil {
		return n, errors.Join(rotateErr, err)
	}
	return n, rotateErr
}

// Close closes the current log file. Calling it again is not an error. After
// Close, Write returns os.ErrClosed, so a late log call cannot reopen the file
// and leak a handle.
//
// @created-by T044
// @modified-by T046
// @spec FR-024
func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// rotate closes the current file, shifts <path>.N to <path>.N+1, renames the
// current file to <path>.1, deletes files above maxFiles and opens a new
// current file. The file is closed before any rename because Windows refuses
// to rename an open file (research R9). The caller holds w.mu.
//
// On a failed shift or rename the current file is reopened for appending, so
// the writer keeps working; the first error is returned.
//
// @created-by T046
// @spec FR-024
func (w *RotatingWriter) rotate() error {
	closeErr := w.file.Close()
	w.file = nil
	if closeErr != nil {
		closeErr = fmt.Errorf("close log file: %w", closeErr)
	}

	err := w.shift()
	// Open a new current file; after a failed shift this reopens the old one.
	if openErr := w.open(); openErr != nil {
		return errors.Join(closeErr, err, openErr)
	}
	return errors.Join(closeErr, err)
}

// shift moves the rotated files up by one and the current file to .1.
// os.Rename replaces an existing target on Windows and on Linux.
//
// @created-by T046
// @spec FR-024
func (w *RotatingWriter) shift() error {
	if err := os.Remove(w.numbered(w.maxFiles)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete oldest log file: %w", err)
	}
	for i := w.maxFiles - 1; i >= 1; i-- {
		if err := rename(w.numbered(i), w.numbered(i+1)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("shift log file %d: %w", i, err)
		}
	}
	if err := rename(w.path, w.numbered(1)); err != nil {
		return fmt.Errorf("rename current log file: %w", err)
	}
	return nil
}

// numbered returns the name of rotated file n.
//
// @created-by T046
// @spec FR-024
func (w *RotatingWriter) numbered(n int) string {
	return fmt.Sprintf("%s.%d", w.path, n)
}
