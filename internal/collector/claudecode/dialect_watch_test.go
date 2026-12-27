package claudecode

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// @created-by T006
// @spec FR-005

// TestDialectWatchNewDayFolder checks that a file written in a day folder that
// was created after Run started is marked dirty and triggers a sync. The fake
// dialect has depth 3: <root>/<year>/<month>/<day>/<file>.jsonl.
func TestDialectWatchNewDayFolder(t *testing.T) {
	e := newEnv(t, nil)
	if err := os.MkdirAll(filepath.Join(e.root, "2026", "10"), 0o750); err != nil {
		t.Fatal(err)
	}
	e.c.opts.Dialect = fakeDialect{}

	we := newWatcherEnv(t, e, []string{e.root})
	we.waitWatched(t, e.root)
	we.waitWatched(t, filepath.Join(e.root, "2026"))
	we.waitWatched(t, filepath.Join(e.root, "2026", "10"))

	// The day folder does not exist when Run starts.
	day := filepath.Join(e.root, "2026", "11", "27")
	path := filepath.Join(day, "x.jsonl")
	appendLine(t, path) // creates the month and day folders, then the file
	we.waitWatched(t, day)
	we.waitEvent(t, path) // the new folder holds the file: it is seen at once or by the next write
	we.settle()

	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 1, "5 s after the write in the new day folder")

	got := e.c.takeDirty([]string{e.root})
	if len(got) != 1 || filepath.Clean(got[0]) != filepath.Clean(path) {
		t.Errorf("dirty paths = %v, want [%s]", got, path)
	}

	// A write in the watched day folder keeps working.
	later := filepath.Join(day, "y.jsonl")
	we.writeAndWait(t, later)
	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 2, "5 s after a write in the watched day folder")
}

// TestDialectWatchDepthLimit checks that a folder deeper than the dialect depth
// gets no watch, and a file there is not a session file.
func TestDialectWatchDepthLimit(t *testing.T) {
	e := newEnv(t, nil)
	e.c.opts.Dialect = fakeDialect{}
	day := filepath.Join(e.root, "2026", "11", "27")
	if err := os.MkdirAll(day, 0o750); err != nil {
		t.Fatal(err)
	}
	we := newWatcherEnv(t, e, []string{e.root})
	we.waitWatched(t, day)

	tooDeep := filepath.Join(day, "28")
	if err := os.MkdirAll(tooDeep, 0o750); err != nil {
		t.Fatal(err)
	}
	// A real event proves the watcher is alive before the check.
	marker := filepath.Join(day, "marker.jsonl")
	we.writeAndWait(t, marker)

	select {
	case d := <-we.watched:
		if filepath.Clean(d) == filepath.Clean(tooDeep) {
			t.Errorf("folder %s is deeper than the dialect depth and must not be watched", tooDeep)
		}
	case <-time.After(200 * time.Millisecond):
	}
	if e.c.isSessionPath(filepath.Join(tooDeep, "z.jsonl"), []string{e.root}) {
		t.Error("a file deeper than the dialect depth must not be a session path")
	}
	if !e.c.isSessionPath(marker, []string{e.root}) {
		t.Error("a file at the dialect depth must be a session path")
	}
}
