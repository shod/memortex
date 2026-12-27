package markdown

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const (
	watchTestDebounce = 50 * time.Millisecond
	watchTestTimeout  = 5 * time.Second
)

// watchHarness runs a Watcher on a temp root and collects its reports.
//
// @created-by T025
type watchHarness struct {
	root  string
	calls chan []string
	errs  chan error
	w     *Watcher
}

// startWatcher builds and starts a Watcher on root. The run ends with the
// test or after the 5 s timeout.
//
// @created-by T025
func startWatcher(t *testing.T, root string, rules Rules) *watchHarness {
	t.Helper()

	return startWatcherWithDebounce(t, root, rules, watchTestDebounce)
}

// startWatcherWithDebounce is startWatcher with its own debounce time.
//
// @created-by T003
func startWatcherWithDebounce(t *testing.T, root string, rules Rules, debounce time.Duration) *watchHarness {
	t.Helper()

	h := &watchHarness{
		root:  root,
		calls: make(chan []string, 64),
		errs:  make(chan error, 8),
	}

	w, err := NewWatcher(root, rules,
		func(paths []string) { h.calls <- slices.Clone(paths) },
		WithDebounce(debounce),
		WithErrorHandler(func(err error) { h.errs <- err }),
	)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}

	h.w = w

	ctx, cancel := context.WithTimeout(t.Context(), watchTestTimeout)
	t.Cleanup(cancel)

	go func() { _ = w.Run(ctx) }()

	// Run needs a moment to add the watches before the first write.
	time.Sleep(200 * time.Millisecond)

	return h
}

// next waits for one onDirty call.
//
// @created-by T025
func (h *watchHarness) next(t *testing.T) []string {
	t.Helper()

	select {
	case got := <-h.calls:
		return got
	case <-time.After(watchTestTimeout):
		t.Fatal("no onDirty call before the deadline")
		return nil
	}
}

// noCall fails when onDirty is called within the quiet time.
//
// @created-by T025
func (h *watchHarness) noCall(t *testing.T) {
	t.Helper()

	select {
	case got := <-h.calls:
		t.Fatalf("unexpected onDirty call: %v", got)
	case <-time.After(6 * watchTestDebounce):
	}
}

// writeWatchFile writes a file and fails the test on error.
//
// @created-by T025
func writeWatchFile(t *testing.T, p, text string) {
	t.Helper()

	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

// @created-by T025
func TestWatcherReportsWriteOnce(t *testing.T) {
	root := t.TempDir()
	h := startWatcher(t, root, Rules{})
	p := filepath.Join(root, "a.md")

	writeWatchFile(t, p, "one")

	got := h.next(t)
	if !slices.Equal(got, []string{p}) {
		t.Fatalf("paths = %v, want [%s]", got, p)
	}

	h.noCall(t)
}

// TestWatcherDebouncesRepeatedWrites checks that quick repeated writes to one file give few
// reports. The test measures the real pause between the writes. A pause longer than the debounce
// (a slow runner) may legally give one extra report, so the test allows one extra call for each
// such pause. Every call must hold only the written path.
//
// @created-by T025
// @modified-by T003
func TestWatcherDebouncesRepeatedWrites(t *testing.T) {
	const (
		debounce = 250 * time.Millisecond
		writes   = 5
	)

	root := t.TempDir()
	h := startWatcherWithDebounce(t, root, Rules{}, debounce)
	p := filepath.Join(root, "a.md")

	allowedExtra := 0
	gaps := make([]time.Duration, 0, writes-1)

	var last time.Time

	for i := range writes {
		writeWatchFile(t, p, string(rune('a'+i)))

		now := time.Now()
		if i > 0 {
			gap := now.Sub(last)

			gaps = append(gaps, gap)
			if gap > debounce {
				allowedExtra++
			}
		}

		last = now

		time.Sleep(debounce / 5)
	}

	if allowedExtra > 0 {
		t.Logf("slow runner: %d pause(s) longer than the debounce %v, gaps = %v", allowedExtra, debounce, gaps)
	}

	calls := [][]string{h.next(t)}

	// Collect more calls until a quiet period longer than the debounce has passed.
collect:
	for {
		select {
		case got := <-h.calls:
			calls = append(calls, got)
		case <-time.After(3 * debounce):
			break collect
		}
	}

	if len(calls) > 1+allowedExtra {
		t.Errorf("onDirty calls = %d, want at most %d (gaps = %v)", len(calls), 1+allowedExtra, gaps)
	}

	for i, got := range calls {
		if !slices.Equal(got, []string{p}) {
			t.Errorf("call %d paths = %v, want [%s]", i, got, p)
		}
	}
}

// @created-by T025
func TestWatcherWatchesNewSubfolder(t *testing.T) {
	root := t.TempDir()
	h := startWatcher(t, root, Rules{})
	dir := filepath.Join(root, "sub")

	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	// Let the watcher add the new folder before the file appears.
	time.Sleep(200 * time.Millisecond)

	p := filepath.Join(dir, "b.md")
	writeWatchFile(t, p, "new")

	deadline := time.After(watchTestTimeout)

	for {
		select {
		case got := <-h.calls:
			if slices.Contains(got, p) {
				return
			}
		case <-deadline:
			t.Fatalf("file %s in the new folder was not reported", p)
		}
	}
}

// @created-by T025
func TestWatcherSkipsExcludedAndGit(t *testing.T) {
	root := t.TempDir()

	for _, d := range []string{"private", ".git"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}

	globs, _ := CompileGlobs([]string{"private/"}, false)
	h := startWatcher(t, root, Rules{Exclude: globs})

	writeWatchFile(t, filepath.Join(root, "private", "x.md"), "secret")
	writeWatchFile(t, filepath.Join(root, ".git", "y.md"), "git")

	ok := filepath.Join(root, "ok.md")
	writeWatchFile(t, ok, "fine")

	got := h.next(t)
	if !slices.Equal(got, []string{ok}) {
		t.Fatalf("paths = %v, want only [%s]", got, ok)
	}

	h.noCall(t)
}

// @created-by T025
func TestWatcherReportsErrorThroughCallback(t *testing.T) {
	h := startWatcher(t, t.TempDir(), Rules{})

	h.w.injectError(ErrEventOverflow)

	select {
	case err := <-h.errs:
		if !errors.Is(err, ErrEventOverflow) {
			t.Fatalf("error = %v, want ErrEventOverflow", err)
		}
	case <-time.After(watchTestTimeout):
		t.Fatal("error handler was not called")
	}
}

// @created-by T025
func TestWatcherRunReturnsWhenContextEnds(t *testing.T) {
	root := t.TempDir()

	w, err := NewWatcher(root, Rules{}, func([]string) {}, WithDebounce(watchTestDebounce))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- w.Run(ctx) }()

	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want nil or context.Canceled", err)
		}
	case <-time.After(watchTestTimeout):
		t.Fatal("Run did not return after the context ended")
	}
}

// TestWatcherReportsOldFolderPathOnRename checks that a renamed folder is reported by its old
// path (no wanted extension), so the collector can treat the files below it as gone, and that
// the files of the new folder are reported too.
//
// @created-by phase-4-review
// @spec FR-015
func TestWatcherReportsOldFolderPathOnRename(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "proj")

	if err := os.Mkdir(old, 0o750); err != nil {
		t.Fatal(err)
	}

	writeWatchFile(t, filepath.Join(old, "x.md"), "one")

	h := startWatcher(t, root, Rules{})

	renamed := filepath.Join(root, "archive")
	if err := os.Rename(old, renamed); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	deadline := time.After(watchTestTimeout)

	for !seen[old] || !seen[filepath.Join(renamed, "x.md")] {
		select {
		case got := <-h.calls:
			for _, p := range got {
				seen[p] = true
			}
		case <-deadline:
			t.Fatalf("reported paths = %v, want the old folder %s and the new file", seen, old)
		}
	}
}

// TestWatcherSkipsRemovedExcludedFolder checks that the removal of a folder that the rules
// skip is not reported.
//
// @created-by phase-4-review
// @spec FR-015
func TestWatcherSkipsRemovedExcludedFolder(t *testing.T) {
	root := t.TempDir()
	git := filepath.Join(root, ".git")

	if err := os.Mkdir(git, 0o750); err != nil {
		t.Fatal(err)
	}

	h := startWatcher(t, root, Rules{})

	if err := os.Remove(git); err != nil {
		t.Fatal(err)
	}

	h.noCall(t)
}

// TestWatcherCallsStartedHandlerOnce checks that Run calls the started handler once, after the
// first walk added every watch. The caller clears watch_failed there.
//
// @created-by phase-8-review
// @spec FR-013
func TestWatcherCallsStartedHandlerOnce(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 4)

	w, err := NewWatcher(root, Rules{}, func([]string) {},
		WithDebounce(watchTestDebounce), WithStartedHandler(func() { started <- struct{}{} }))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), watchTestTimeout)
	t.Cleanup(cancel)

	go func() { _ = w.Run(ctx) }()

	select {
	case <-started:
	case <-time.After(watchTestTimeout):
		t.Fatal("started handler was not called")
	}

	select {
	case <-started:
		t.Error("started handler was called twice")
	case <-time.After(200 * time.Millisecond):
	}
}
