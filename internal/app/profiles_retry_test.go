package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// TestProfilesPersistFailureRetriesNextCycle checks that a failed write of the profile rows does
// not make the next cycle skip: the store fails once, no bundle file changes, and the next reload
// writes the rows.
//
// @created-by REVIEW-FIX-032
func TestProfilesPersistFailureRetriesNextCycle(t *testing.T) {
	e := newDriftEnv(t)
	e.exec(`CREATE TRIGGER fail_apply BEFORE UPDATE ON profile_state
		BEGIN SELECT RAISE(ABORT, 'injected write failure'); END`)
	e.reload()
	rows, err := e.s.ListProfiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows after the failed write = %+v, want none (the failure did not happen)", rows)
	}

	e.exec(`DROP TRIGGER fail_apply`)
	e.reload()

	if row := e.profileRow("runbook"); row.Version != 1 || row.State != "active" {
		t.Errorf("runbook row = %+v, want version 1 and active", row)
	}
}

// TestDriftLowerVersionProblemPointsToSourceFile checks that the problem "profile_version went
// down" gives the real file and the position of the profile_version value, when the file name
// differs from the profile id.
//
// @created-by REVIEW-FIX-032
// @spec FR-025
func TestDriftLowerVersionProblemPointsToSourceFile(t *testing.T) {
	e := newDriftEnv(t)
	if err := os.Remove(filepath.Join(e.root, "profiles", "runbook.yaml")); err != nil {
		t.Fatal(err)
	}
	e.write("profiles/ops-runbook.yaml", runbookYAML(3, "Version three."))
	e.reload()
	e.write("profiles/ops-runbook.yaml", runbookYAML(2, "Version two."))
	e.reload()

	st, err := e.s.ProfileState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const msg = "profile_version went down from 3 to 2"
	i := slices.IndexFunc(st.Problems, func(p store.ProfileProblem) bool { return strings.Contains(p.Message, msg) })
	if i < 0 {
		t.Fatalf("problems = %+v, want one with %q", st.Problems, msg)
	}
	p := st.Problems[i]
	if p.File != "profiles/ops-runbook.yaml" || p.Line != 3 || p.Column != 18 {
		t.Errorf("problem at %s:%d:%d, want profiles/ops-runbook.yaml:3:18", p.File, p.Line, p.Column)
	}
}

// TestProfileCatalogReadyBeforeCarder checks that the start of the profile Runner loads the
// catalog at once: a markdown segment that the carder claims right after start gets the bundle
// profile, and the first drift pass of the loop does not re-queue it.
//
// @created-by REVIEW-FIX-032
// @spec FR-010
// @spec FR-027
func TestProfileCatalogReadyBeforeCarder(t *testing.T) {
	e := newDriftEnv(t)
	clock := newFakeExportClock()
	r := startBundleProfiles(t.Context(), clock, e.root, e.s, discardLog(), nil)

	// No loop runs and no timer fired: this is the moment the carder can claim a batch.
	p := r.Profile(mdBatch("runbooks/a.md"))
	if p.ID != "runbook" || p.Version != 1 {
		t.Fatalf("profile right after start = %s v%d, want runbook v1", p.ID, p.Version)
	}
	e.seed(1, markdownKind, "runbooks/a.md", p.ID, p.Version, "carded")

	// Touch a bundle file, so the first loop cycle parses again and runs the drift pass.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(e.root, "profiles", "runbook.yaml"), later, later); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitTimers(t, clock, 1)
	clock.advance(scopeFirstDelay)
	waitTimers(t, clock, 1) // the next timer exists only after the reload

	e.wantStatuses(nil)
	if got := e.requeued(); got != 0 {
		t.Errorf("requeued_total = %d, want 0", got)
	}
}
