package claudecode

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

// @created-by T046
// @spec SC-001

// openSegmentBytes is the size of the open segment in the reopen benchmark (research R4).
const openSegmentBytes = 20 << 20

// reopenLimit is the time one reopen of the open segment must stay under (research R4).
const reopenLimit = 300 * time.Millisecond

// bigOpenSegment returns one session of about size bytes that holds a single
// real user message, so the whole file is one open segment. Tool results carry
// most of the bytes, as in a real run segment.
func bigOpenSegment(size int) *sessionBuilder {
	b := newSession("sess-big", fixtureCwd, fixtureStart()).userText("start a long run")
	// A tool result is file or command output of a few KB. The dialog text keeps no part of it.
	filler := strings.Repeat("func Run() error { return nil }\n", 200)
	total := 0
	for i := 0; total < size; i++ {
		before := len(b.lines)
		b.assistantToolUse("Read", map[string]any{"file_path": fixtureCwd + `\pkg\file.go`})
		b.userToolResult(b.toolID(), filler+fmt.Sprint(i), false)
		b.assistantText(fmt.Sprintf("Step %d done, I read the file and go on.", i))
		for _, l := range b.lines[before:] {
			total += len(l) + 1
		}
	}
	return b
}

// reopenEnv syncs a 20 MB open segment once and returns a function that
// appends one line and syncs again: the work of one debounced change.
func reopenEnv(tb testing.TB) (reopen func()) {
	tb.Helper()
	e := newEnv(tb, nil)
	b := bigOpenSegment(openSegmentBytes)
	path := e.put(demoFolder, "sess-big.jsonl", b.bytes())
	e.syncFull()
	if f := e.file(path); f.OpenOffset > 1024 {
		tb.Fatalf("open_offset = %d, want the open segment to start at the top of the file", f.OpenOffset)
	}
	n := 0
	return func() {
		n++
		line := encodeLine(b.assistant(map[string]any{"type": "text", "text": "tail " + strings.Repeat("x", n)}))
		appendFile(tb, path, append(line, '\n'))
		e.syncFull()
	}
}

// BenchmarkReopenOpenSegment measures the re-read and rebuild of a 20 MB open segment (R4).
func BenchmarkReopenOpenSegment(b *testing.B) {
	reopen := reopenEnv(b)
	b.ResetTimer()
	for b.Loop() {
		reopen()
	}
}

// TestReopenOpenSegmentUnderLimit fails when one reopen of a 20 MB open segment
// takes more than 300 ms (R4). It runs only when MEMORTEX_PERF is set (mise run test:perf):
// in the full suite, other heavy tests in the same process (T047 backfill) slow it down,
// and in CI the machine speed varies.
func TestReopenOpenSegmentUnderLimit(t *testing.T) {
	if os.Getenv("MEMORTEX_PERF") == "" || os.Getenv("CI") != "" {
		t.Skip("timing test runs only with MEMORTEX_PERF set, outside CI (mise run test:perf)")
	}
	reopen := reopenEnv(t)
	reopen() // warm up the caches
	const runs = 5
	var best time.Duration
	for i := 0; i < runs; i++ {
		start := time.Now()
		reopen()
		if d := time.Since(start); best == 0 || d < best {
			best = d
		}
	}
	t.Logf("reopen of a %d MB open segment: best of %d = %v", openSegmentBytes>>20, runs, best)
	if best > perfslack.Scale(reopenLimit) {
		t.Errorf("reopen took %v, limit %v", best, perfslack.Scale(reopenLimit))
	}
}
