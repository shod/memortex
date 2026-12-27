package claudecode

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

// @created-by T047
// @spec SC-010

// backfillSessionCount is the number of small sessions in the backfill test (SC-010).
const backfillSessionCount = 1000

// backfillHeapLimit is the heap in use that the process may hold after the backfill (SC-010).
const backfillHeapLimit = 100 << 20

// TestSyncFullBackfillOfThousandSessions runs one full sync over 1 000 small
// sessions. It must finish without an error, set mtime of every file and keep
// the heap bounded. It is skipped with -short.
func TestSyncFullBackfillOfThousandSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("backfill test is skipped with -short")
	}
	e := newEnv(t, nil)
	e.lowFilter()
	paths := make([]string, 0, backfillSessionCount)
	for i := 0; i < backfillSessionCount; i++ {
		id := fmt.Sprintf("sess-bf-%04d", i)
		data := newSession(id, fixtureCwd, fixtureStart()).
			userText(fmt.Sprintf("question number %d", i)).
			assistantText("Here is the answer to the question, it is short.").
			bytes()
		paths = append(paths, e.put(demoFolder, id+".jsonl", data))
	}

	start := time.Now()
	res := e.syncFull()
	elapsed := time.Since(start)

	if res.Partial {
		t.Errorf("sync is partial, want every file processed: %+v", res)
	}
	if res.ItemsSeen != backfillSessionCount {
		t.Errorf("ItemsSeen = %d, want %d", res.ItemsSeen, backfillSessionCount)
	}
	for _, p := range paths {
		if f := e.file(p); f.MTime == nil {
			t.Fatalf("file %s has no mtime", p)
		}
	}
	if p := e.progress(); p.Total != backfillSessionCount || p.Processed != p.Total {
		t.Errorf("progress = %+v, want Processed == Total == %d", p, backfillSessionCount)
	}

	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("backfill of %d sessions: %v, HeapInuse = %.1f MB", backfillSessionCount, elapsed,
		float64(ms.HeapInuse)/(1<<20))
	if ms.HeapInuse > backfillHeapLimit {
		t.Errorf("HeapInuse = %d bytes, limit %d", ms.HeapInuse, backfillHeapLimit)
	}
}
