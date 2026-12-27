package brainsync

import (
	"os"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store/storetest"
)

const (
	// syncPerfCards is the number of cards of spec SC-003 and SC-004.
	syncPerfCards = 10000
	// syncPerfFirstLimit is the limit of the first import (SC-003).
	syncPerfFirstLimit = 2 * time.Minute
	// syncPerfUnchangedLimit is the limit of an import with no change (SC-004).
	syncPerfUnchangedLimit = 5 * time.Second
	// syncPerfForceEnv must be "1" for the perf test to run (same name as in internal/collector/claudecode).
	syncPerfForceEnv = "MEMORTEX_PERF"
)

// TestImportPerf checks the import time of 10,000 cards: the first import into
// an empty store takes less than 2 minutes, a repeated import with no change
// takes less than 5 seconds and changes no card. Only the import on B is
// measured; the export on A is the set-up. It runs only with MEMORTEX_PERF=1,
// through `mise run test:perf`.
//
// @created-by T048
// @spec SC-003, SC-004
func TestImportPerf(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv(syncPerfForceEnv) != "1" {
		t.Skipf("perf test runs only with %s=1 (mise run test:perf): timing is not stable in the full suite", syncPerfForceEnv)
	}
	ctx := t.Context()
	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)
	storetest.SeedPerfCards(t, a, syncPerfCards)

	// Set-up (not measured): A writes the sync folder.
	expRep, err := Run(ctx, exchangeDeps(a, instA, syncDir))
	if err != nil {
		t.Fatalf("Run on A: %v", err)
	}
	t.Logf("export on A: %+v", expRep.Export)

	// SC-003: first import into an empty store.
	start := time.Now()
	rep, err := Run(ctx, exchangeDeps(b, instB, syncDir))
	first := time.Since(start)
	if err != nil {
		t.Fatalf("first Run on B: %v", err)
	}
	t.Logf("first import: %v, report %+v", first, rep.Import)
	if rep.Import.Created != syncPerfCards {
		t.Errorf("first import created %d cards, want %d", rep.Import.Created, syncPerfCards)
	}
	if first >= perfslack.Scale(syncPerfFirstLimit) {
		t.Errorf("first import took %v, limit %v (SC-003)", first, perfslack.Scale(syncPerfFirstLimit))
	}

	// SC-004: repeated import with no change.
	start = time.Now()
	rep, err = Run(ctx, exchangeDeps(b, instB, syncDir))
	second := time.Since(start)
	if err != nil {
		t.Fatalf("second Run on B: %v", err)
	}
	t.Logf("repeated import: %v, report %+v", second, rep.Import)
	if rep.Import.Created != 0 || rep.Import.Updated != 0 || rep.Import.Deleted != 0 {
		t.Errorf("repeated import changed cards: %+v, want none", rep.Import)
	}
	if second >= perfslack.Scale(syncPerfUnchangedLimit) {
		t.Errorf("repeated import took %v, limit %v (SC-004)", second, perfslack.Scale(syncPerfUnchangedLimit))
	}
}
