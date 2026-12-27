package markdown

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

// Performance tests of the markdown source (research R17, intent SC-7).
//
// @created-by T048
// @spec R17
// @spec SC-7

const (
	// perfFiles is the number of unchanged files in the full-check test.
	perfFiles = 10_000
	// perfFilesPerDir spreads the files over folders, as a real notes tree is.
	perfFilesPerDir = 100
	// perfFullCheckLimit is the budget of a full check of perfFiles unchanged files (R17).
	perfFullCheckLimit = 2 * time.Second
	// perfWatchDirs is the folder count of the R17 budget. The heap test measures 1/4 and 1/2 of it.
	perfWatchDirs = 2_000
	// perfWatchHeapPerFolder is the heap budget of one watched folder (R17): 6 KB per folder,
	// which is below 12 MB for 2,000 folders.
	perfWatchHeapPerFolder = 6 << 10
	// perfForceEnv makes the perf tests run in CI too (same name as in the other packages).
	perfForceEnv = "MEMORTEX_PERF"
)

// skipPerfInCI skips a perf test with -short and in CI. Shared CI runners have unstable timing
// and the first sync of 10,000 files is slow; set MEMORTEX_PERF=1 to run it in CI.
//
// @created-by phase-8-review
func skipPerfInCI(t *testing.T) {
	t.Helper()

	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}

	if os.Getenv("CI") != "" && os.Getenv(perfForceEnv) != "1" {
		t.Skipf("perf test skipped in CI: shared runner timing is not stable; set %s=1 to run it", perfForceEnv)
	}
}

// TestPerfFullCheckUnchanged checks that a full check of 10,000 unchanged files takes 2 s or
// less and reads no file. Writing the files and the first sync are not measured.
//
// @created-by T048
// @spec R17
// @spec SC-7
func TestPerfFullCheckUnchanged(t *testing.T) {
	skipPerfInCI(t)

	root := t.TempDir()
	for i := range perfFiles {
		dir := filepath.Join(root, fmt.Sprintf("d%03d", i/perfFilesPerDir))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}

		body := fmt.Sprintf("# Note %d\n\nBody of the note number %d.\n", i, i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("n%05d.md", i)), []byte(body), 0o600); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}

	env := newMDEnv(t)
	c := env.newCollector(t, root, Config{MaxSegmentChars: 8000}, nil)

	setup := time.Now()
	first := syncFull(t, c)
	t.Logf("first sync of %d files (not measured): %v", perfFiles, time.Since(setup).Round(time.Millisecond))

	if first.ItemsNew != perfFiles {
		t.Fatalf("first sync: ItemsNew = %d, want %d", first.ItemsNew, perfFiles)
	}

	reads := trackReads(t, root)

	start := time.Now()
	res := syncFull(t, c)
	elapsed := time.Since(start)

	limit := perfslack.Scale(perfFullCheckLimit)
	t.Logf("full check of %d unchanged files: %v (budget %v), reads=%d", perfFiles,
		elapsed.Round(time.Millisecond), limit, len(reads.got()))

	if got := reads.got(); len(got) != 0 {
		t.Errorf("unchanged check read %d files, want 0 (first: %s)", len(got), got[0])
	}

	if res.ItemsSeen != perfFiles || res.ItemsNew != 0 || res.ItemsUpdated != 0 {
		t.Errorf("result = %+v, want %d seen and no change", res, perfFiles)
	}

	if elapsed > limit {
		t.Errorf("full check took %v, want <= %v", elapsed, limit)
	}
}

// TestPerfWatcherHeap checks the heap cost of one watcher per folder: the slope between a
// watcher on 500 folders and a watcher on 1,000 folders must stay below 6 KB per folder, which
// is below 12 MB for 2,000 folders (R17, intent SC-7). The slope removes the fixed noise of the
// test process. On Windows fsnotify holds one ReadDirectoryChangesW handle and one buffer per
// folder; inotify and kqueue keep no such buffer, so the test runs on Windows only.
//
// @created-by T048
// @spec R17
// @spec SC-7
func TestPerfWatcherHeap(t *testing.T) {
	skipPerfInCI(t)

	if runtime.GOOS != "windows" {
		t.Skip("the per-folder buffer of fsnotify exists on Windows only")
	}

	small := watcherHeapGrowth(t, perfWatchDirs/4)
	large := watcherHeapGrowth(t, perfWatchDirs/2)

	var perFolder uint64
	if large > small {
		perFolder = (large - small) / uint64(perfWatchDirs/4)
	}

	t.Logf("watcher heap growth: %d folders = %d KB, %d folders = %d KB, slope = %d bytes per folder (budget %d)",
		perfWatchDirs/4, small>>10, perfWatchDirs/2, large>>10, perFolder, perfWatchHeapPerFolder)

	if perFolder >= perfWatchHeapPerFolder {
		t.Errorf("heap slope = %d bytes per folder, want < %d", perFolder, perfWatchHeapPerFolder)
	}
}

// watcherHeapGrowth starts a watcher on a new root with n folders, waits until it reports a
// change (so all watches exist), and returns the growth of the live heap. It stops the watcher
// before it returns.
//
// @created-by T048
func watcherHeapGrowth(t *testing.T, n int) uint64 {
	t.Helper()

	root := t.TempDir()
	for i := range n {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("d%04d", i)), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}

	heap := func() uint64 {
		runtime.GC()
		runtime.GC()

		var m runtime.MemStats
		runtime.ReadMemStats(&m)

		return m.HeapAlloc
	}

	before := heap()

	var fired atomic.Bool

	w, err := NewWatcher(root, Rules{}, func([]string) { fired.Store(true) }, WithDebounce(10*time.Millisecond))
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- w.Run(ctx) }()

	stop := func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("watcher Run: %v", err)
			}
		case <-time.After(10 * time.Second):
		}
	}

	// Run adds all watches before it reads events, so one reported change means that the
	// tree is watched. The file is written again until the watcher reports it.
	probe := filepath.Join(root, "d0000", "probe.md")
	deadline := time.Now().Add(30 * time.Second)

	for k := 0; !fired.Load(); k++ {
		if time.Now().After(deadline) {
			stop()
			t.Fatal("watcher did not report the probe file in 30 s")
		}

		if err := os.WriteFile(probe, []byte(fmt.Sprintf("probe %d\n", k)), 0o600); err != nil {
			stop()
			t.Fatalf("write probe: %v", err)
		}

		time.Sleep(50 * time.Millisecond)
	}

	after := heap()

	stop()

	if after < before {
		return 0
	}

	return after - before
}
