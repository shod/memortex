package platform

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	helperEnv     = "MEMORTEX_LOCK_HELPER"
	helperPathEnv = "MEMORTEX_LOCK_PATH"
)

// TestHelperProcess is not a real test. The tests below start the test binary
// again with MEMORTEX_LOCK_HELPER=1; this function then holds the lock until the
// parent kills the process.
//
// @created-by T023
// @spec FR-013
func TestHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		return
	}
	l, err := AcquireLock(os.Getenv(helperPathEnv))
	if err != nil {
		fmt.Println("error: " + err.Error())
		os.Exit(1)
	}
	_ = l
	fmt.Println("locked")
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

// startHolder starts a child process that holds the lock on path. It returns
// after the child reports "locked". The child is killed at test cleanup.
func startHolder(t *testing.T, path string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), helperEnv+"=1", helperPathEnv+"="+path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	line := make(chan string, 1)
	go func() {
		s := bufio.NewScanner(out)
		if s.Scan() {
			line <- s.Text()
		} else {
			line <- "eof"
		}
	}()
	select {
	case got := <-line:
		if got != "locked" {
			t.Fatalf("helper did not get the lock: %q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("helper did not report the lock within 10s")
	}
	return cmd
}

// acquireEventually retries AcquireLock for up to 2 s, to give the OS time to
// release a lock of a killed process.
func acquireEventually(t *testing.T, path string) *Lock {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		l, err := AcquireLock(path)
		if err == nil {
			return l
		}
		if time.Now().After(deadline) {
			t.Fatalf("lock not free after 2s: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func lockPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "run.lock")
}

// @created-by T023
// @spec FR-013
func TestAcquireLockFree(t *testing.T) {
	p := lockPath(t)
	l, err := AcquireLock(p)
	if err != nil {
		t.Fatalf("AcquireLock on a free file: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
}

// Two handles in one process also conflict (LockFileEx on Windows, flock on
// separate open file descriptions on Linux).
//
// @created-by T023
// @spec FR-013
func TestAcquireLockTwiceInProcess(t *testing.T) {
	p := lockPath(t)
	l, err := AcquireLock(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()

	if _, err := AcquireLock(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("second AcquireLock error = %v, want ErrLocked", err)
	}
}

// @created-by T023
// @spec FR-013
func TestProbeLockDoesNotKeepLock(t *testing.T) {
	p := lockPath(t)

	held, err := ProbeLock(p)
	if err != nil || held {
		t.Fatalf("ProbeLock on a free lock = (%v, %v), want (false, nil)", held, err)
	}
	// A probe must not keep the lock: acquiring still works afterwards.
	l, err := AcquireLock(p)
	if err != nil {
		t.Fatalf("AcquireLock after probe: %v", err)
	}
	held, err = ProbeLock(p)
	if err != nil || !held {
		t.Fatalf("ProbeLock on a held lock = (%v, %v), want (true, nil)", held, err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	held, err = ProbeLock(p)
	if err != nil || held {
		t.Fatalf("ProbeLock after Release = (%v, %v), want (false, nil)", held, err)
	}
}

// @created-by T023
// @spec FR-013
func TestReleaseFreesLock(t *testing.T) {
	p := lockPath(t)
	l, err := AcquireLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	l2, err := AcquireLock(p)
	if err != nil {
		t.Fatalf("AcquireLock after Release: %v", err)
	}
	_ = l2.Release()
}

// A lock held by a child process blocks this process; killing the child
// (a crash) frees the lock (spec FR-013).
//
// @created-by T023
// @spec FR-013
func TestLockHeldByChildProcess(t *testing.T) {
	p := lockPath(t)
	child := startHolder(t, p)

	if _, err := AcquireLock(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("AcquireLock while child holds = %v, want ErrLocked", err)
	}
	held, err := ProbeLock(p)
	if err != nil || !held {
		t.Fatalf("ProbeLock while child holds = (%v, %v), want (true, nil)", held, err)
	}

	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()

	l := acquireEventually(t, p)
	_ = l.Release()
}

// Two lock files in one folder do not block each other: the daemon, the panel
// and the tray share the data folder.
func TestDifferentLocksSameFolder(t *testing.T) {
	dir := t.TempDir()
	a, err := AcquireLock(filepath.Join(dir, "run.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Release() }()
	b, err := AcquireLock(filepath.Join(dir, "panel.lock"))
	if err != nil {
		t.Fatalf("second lock name in the same folder = %v, want nil", err)
	}
	_ = b.Release()
}

// Edge case "user deletes the lock file": a second run must still see a
// running daemon (research R4).
//
// Windows: the open handle keeps the file, so os.Remove usually fails; either
// outcome is accepted.
//
// Linux: after os.Remove, a new open of the same path creates a NEW inode, so
// a plain flock on the path would succeed. Note for T025: the lock must not
// depend on the file's own inode. Lock a folder next to the
// file instead (run.lock.d: open it O_RDONLY and flock it LOCK_EX|LOCK_NB);
// keep run.lock as the visible marker. Then a deleted or re-created run.lock
// does not matter, because the folder inode stays the same.
//
// @created-by T023
// @spec FR-013
func TestDeleteLockFileWhileHeld(t *testing.T) {
	p := lockPath(t)
	l, err := AcquireLock(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()

	if err := os.Remove(p); err != nil {
		t.Logf("os.Remove while held failed (expected on Windows): %v", err)
	}

	if _, err := AcquireLock(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("AcquireLock after delete while held = %v, want ErrLocked", err)
	}
	held, err := ProbeLock(p)
	if err != nil || !held {
		t.Fatalf("ProbeLock after delete while held = (%v, %v), want (true, nil)", held, err)
	}
}

// A probe is read-only: on a missing lock file it reports "not held" and does
// not create the file (contracts/cli.md: status only probes the lock).
//
// @created-by T026
// @spec FR-004
// @spec FR-013
func TestProbeLockMissingFile(t *testing.T) {
	p := lockPath(t)

	held, err := ProbeLock(p)
	if err != nil || held {
		t.Fatalf("ProbeLock on a missing file = (%v, %v), want (false, nil)", held, err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ProbeLock created %s (stat error = %v), want no file", p, err)
	}
}

// On a fresh machine the data folder does not exist yet: the probe reports
// "not held" and creates neither the folder nor the file.
//
// @created-by T026
// @spec FR-004
// @spec FR-013
func TestProbeLockMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	p := filepath.Join(dir, "run.lock")

	held, err := ProbeLock(p)
	if err != nil || held {
		t.Fatalf("ProbeLock in a missing folder = (%v, %v), want (false, nil)", held, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ProbeLock created %s (stat error = %v), want no folder", dir, err)
	}
}
