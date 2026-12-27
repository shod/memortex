package app

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// driftEnv is a profile runner with a real store and a temp bundle folder. The test seeds
// segments with cards of a given profile, calls reload and reads the segment states back.
//
// @created-by T046
type driftEnv struct {
	t    *testing.T
	cfg  config.Config
	s    *store.Store
	db   *sql.DB
	r    *profileRunner
	root string
}

// newDriftEnv builds the env: the fixture bundle (rule runbooks/*.md -> runbook v1) and an empty
// store. It does not call reload.
//
// @created-by T046
func newDriftEnv(t *testing.T) *driftEnv {
	t.Helper()
	ctx := t.Context()
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := config.StorePath(cfg.DataDir)
	s, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	root := profilesCopyFixture(t)
	r := newProfileRunner(newFakeExportClock(), root, discardLog())
	r.st = s
	// The runner never runs its loop here: balance the Add of the constructor.
	r.wg.Done()
	return &driftEnv{t: t, cfg: cfg, s: s, db: db, r: r, root: root}
}

// exec runs one SQL statement on the raw connection.
//
// @created-by T046
func (e *driftEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.ExecContext(e.t.Context(), q, args...); err != nil {
		e.t.Fatalf("exec %q: %v", q, err)
	}
}

// seed adds a segment with the id, one card of the given profile and, for a markdown source, the
// item path. kind is "markdown" or "claude_code". An empty path gives a NULL url.
//
// @created-by T046
func (e *driftEnv) seed(id int, kind, path, profile string, version int, status string) {
	e.t.Helper()
	srcID, itemKind := 1, "note"
	if kind != markdownKind {
		srcID, itemKind = 2, "session"
	}
	e.exec(`INSERT OR IGNORE INTO sources(id, kind, name) VALUES (?, ?, ?)`, srcID, kind, "src-"+kind)
	var url any
	if path != "" {
		url = path
	}
	n := strconv.Itoa(id)
	e.exec(`INSERT INTO items(id, source_id, external_id, kind, url, occurred_at)
		VALUES (?, ?, ?, ?, ?, '2026-11-01T10:00:00Z')`, id, srcID, "ext"+n, itemKind, url)
	e.exec(`INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash, status)
		VALUES (?, ?, 0, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 't', 1, ?, ?)`, id, id, "h"+n, status)
	e.exec(`INSERT INTO cards(id, item_id, segment_id, seq, title, summary, occurred_at, profile_id, profile_version)
		VALUES (?, ?, ?, 0, 'C', 's', '2026-11-01T10:05:00Z', ?, ?)`, id, id, id, profile, version)
}

// reload runs one synchronous reload cycle.
//
// @created-by T046
func (e *driftEnv) reload() {
	e.t.Helper()
	e.r.reload(context.Background())
}

// write writes a bundle file.
//
// @created-by T046
func (e *driftEnv) write(rel, text string) {
	e.t.Helper()
	profilesWrite(e.t, e.root, rel, text)
}

// statuses returns the status of every segment, by id.
//
// @created-by T046
func (e *driftEnv) statuses() map[int]string {
	e.t.Helper()
	rows, err := e.db.QueryContext(e.t.Context(), `SELECT id, status FROM segments`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var st string
		if err := rows.Scan(&id, &st); err != nil {
			e.t.Fatal(err)
		}
		out[id] = st
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// wantStatuses checks that the segments with the given ids have the wanted status and that every
// other segment is still carded.
//
// @created-by T046
func (e *driftEnv) wantStatuses(want map[int]string) {
	e.t.Helper()
	for id, got := range e.statuses() {
		w, ok := want[id]
		if !ok {
			w = "carded"
		}
		if got != w {
			e.t.Errorf("segment %d status = %q, want %q", id, got, w)
		}
	}
}

// requeued returns requeued_total of the profile state row.
//
// @created-by T046
func (e *driftEnv) requeued() int {
	e.t.Helper()
	st, err := e.s.ProfileState(e.t.Context())
	if err != nil {
		e.t.Fatalf("ProfileState: %v", err)
	}
	return st.RequeuedTotal
}

// profileRow returns the prompt_profiles row of the id.
//
// @created-by T046
func (e *driftEnv) profileRow(id string) store.ProfileRow {
	e.t.Helper()
	rows, err := e.s.ListProfiles(e.t.Context())
	if err != nil {
		e.t.Fatalf("ListProfiles: %v", err)
	}
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	e.t.Fatalf("no profile row %q in %+v", id, rows)
	return store.ProfileRow{}
}

// runbookYAML is the runbook profile file with the given version and instructions text.
//
// @created-by T046
func runbookYAML(version int, instructions string) string {
	return fmt.Sprintf("version: 1\nid: runbook\nprofile_version: %d\ninstructions: |\n  %s\ncard_types: [howto, note]\n",
		version, instructions)
}

// TestDriftHigherVersionRequeuesOnlyOlderCards checks FR-025: a higher profile_version re-queues
// only the segments whose cards have that profile id and an older version.
//
// @created-by T046
// @spec FR-025
func TestDriftHigherVersionRequeuesOnlyOlderCards(t *testing.T) {
	e := newDriftEnv(t)
	e.seed(1, markdownKind, "runbooks/a.md", "runbook", 1, "carded") // older: re-queued
	e.seed(2, markdownKind, "runbooks/b.md", "runbook", 1, "carded") // older: re-queued
	e.seed(3, markdownKind, "runbooks/c.md", "runbook", 2, "carded") // already at the new version
	e.seed(4, markdownKind, "notes/d.md", "default", 1, "carded")    // other profile id
	e.reload()
	e.wantStatuses(nil)
	if got := e.requeued(); got != 0 {
		t.Fatalf("requeued_total after the first load = %d, want 0", got)
	}

	e.write("profiles/runbook.yaml", runbookYAML(2, "A new runbook text."))
	e.reload()

	e.wantStatuses(map[int]string{1: "pending", 2: "pending"})
	if got := e.requeued(); got != 2 {
		t.Errorf("requeued_total = %d, want 2", got)
	}
	if row := e.profileRow("runbook"); row.Version != 2 || row.Drift != 0 {
		t.Errorf("runbook row = %+v, want version 2 and no drift", row)
	}
}

// TestDriftRuleChangeMovesSegment checks FR-028: a rule change that gives a path another profile
// re-queues that segment, in both directions, and leaves the other segments alone.
//
// @created-by T046
// @spec FR-028
func TestDriftRuleChangeMovesSegment(t *testing.T) {
	e := newDriftEnv(t)
	e.seed(1, markdownKind, "runbooks/a.md", "runbook", 1, "carded") // will lose its rule: -> default
	e.seed(2, markdownKind, "docs/b.md", "default", 1, "carded")     // will get a rule: -> runbook
	e.seed(3, markdownKind, "docs/c.md", "default", 1, "carded")     // gets the rule too, and is not carded
	e.seed(4, markdownKind, "notes/d.md", "default", 1, "carded")    // no rule before or after
	e.exec(`UPDATE segments SET status = 'processing' WHERE id = 3`)
	e.reload()
	// The first load already moves docs/* only after the rule exists: nothing matches yet.
	e.wantStatuses(map[int]string{3: "processing"})

	e.write("profiles/rules.yaml", "version: 1\nrules:\n  - glob: \"docs/*.md\"\n    profile: runbook\n")
	e.reload()

	e.wantStatuses(map[int]string{1: "pending", 2: "pending", 3: "processing"})
	if got := e.requeued(); got != 2 {
		t.Errorf("requeued_total = %d, want 2", got)
	}
}

// TestDriftSameVersionOtherHashOnlyWarns checks FR-026: the same version with another content hash
// re-queues nothing, sets drift = 1 and shows the warning in status.
//
// @created-by T046
// @spec FR-026
func TestDriftSameVersionOtherHashOnlyWarns(t *testing.T) {
	e := newDriftEnv(t)
	e.seed(1, markdownKind, "runbooks/a.md", "runbook", 1, "carded")
	e.reload()
	if row := e.profileRow("runbook"); row.Drift != 0 {
		t.Fatalf("drift after the first load = %d, want 0", row.Drift)
	}

	e.write("profiles/runbook.yaml", runbookYAML(1, "Another text, the same version."))
	e.reload()

	e.wantStatuses(nil)
	if got := e.requeued(); got != 0 {
		t.Errorf("requeued_total = %d, want 0", got)
	}
	if row := e.profileRow("runbook"); row.Drift != 1 {
		t.Errorf("drift = %d, want 1", row.Drift)
	}
	_, details := profilesBlock(statusText(t, e.cfg))
	want := "! content changed, profile_version is the same"
	found := slices.ContainsFunc(details, func(l string) bool {
		return strings.Contains(l, "runbook") && strings.Contains(collapse(l), want)
	})
	if !found {
		t.Errorf("status has no runbook line with %q; detail lines:\n%q", want, details)
	}
}

// TestDriftLowerVersionIsProblemWithoutRequeue checks that a lower profile_version gives the
// problem "profile_version went down from 3 to 2", keeps the profile active and re-queues nothing.
//
// @created-by T046
// @spec FR-025
func TestDriftLowerVersionIsProblemWithoutRequeue(t *testing.T) {
	e := newDriftEnv(t)
	e.write("profiles/runbook.yaml", runbookYAML(3, "Version three."))
	e.seed(1, markdownKind, "runbooks/a.md", "runbook", 3, "carded")
	e.reload()

	e.write("profiles/runbook.yaml", runbookYAML(2, "Version two."))
	e.reload()

	e.wantStatuses(nil)
	if got := e.requeued(); got != 0 {
		t.Errorf("requeued_total = %d, want 0", got)
	}
	if row := e.profileRow("runbook"); row.State != "active" {
		t.Errorf("runbook state = %q, want active", row.State)
	}
	st, err := e.s.ProfileState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const msg = "profile_version went down from 3 to 2"
	if !slices.ContainsFunc(st.Problems, func(p store.ProfileProblem) bool { return strings.Contains(p.Message, msg) }) {
		t.Errorf("problems = %+v, want one with %q", st.Problems, msg)
	}
	if text := statusText(t, e.cfg); !strings.Contains(text, msg) {
		t.Errorf("status text has no %q:\n%s", msg, text)
	}
}

// TestDriftGuardKeepsSegmentsWhileCatalogHasProblem checks the guard of research R8: while the
// catalog has a problem in a profile, rule or type file, no segment moves to another profile id,
// and the version bump of a healthy profile still re-queues. When the problem is gone, the move
// happens on the next reload.
//
// @created-by T046
// @spec FR-028
func TestDriftGuardKeepsSegmentsWhileCatalogHasProblem(t *testing.T) {
	cases := []struct {
		name string
		file string // the broken file
		text string
	}{
		{"profile file", "profiles/broken.yaml", "version: 1\nid: broken\nprofile_version: 1\ninstructions: x\ncard_types: [outage]\n"},
		{"rule file", "profiles/more-rules.yaml", "version: 1\nrules:\n  - glob: \"x/*.md\"\n    profile: ghost\n"},
		{"type file", "card-types/bad.yaml", "version: 1\nid: incident\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newDriftEnv(t)
			e.write("profiles/guide.yaml", "version: 1\nid: guide\nprofile_version: 1\ninstructions: |\n  Guide.\ncard_types: [note]\n")
			e.write("profiles/rules.yaml", "version: 1\nrules:\n  - glob: \"runbooks/*.md\"\n    profile: runbook\n  - glob: \"guides/*.md\"\n    profile: guide\n")
			e.seed(1, markdownKind, "runbooks/a.md", "runbook", 1, "carded") // wants default if the rule is lost
			e.seed(2, markdownKind, "guides/g.md", "guide", 1, "carded")     // healthy version bump
			e.seed(3, markdownKind, "docs/m.md", "default", 1, "carded")     // would move to runbook
			e.reload()
			e.wantStatuses(nil)

			// One reload: the rule moves docs/*, the guide gets a higher version, and one file is broken.
			e.write(c.file, c.text)
			e.write("profiles/rules.yaml", "version: 1\nrules:\n  - glob: \"docs/*.md\"\n    profile: runbook\n  - glob: \"guides/*.md\"\n    profile: guide\n")
			e.write("profiles/guide.yaml", "version: 1\nid: guide\nprofile_version: 2\ninstructions: |\n  Guide.\ncard_types: [note]\n")
			e.reload()

			st, err := e.s.ProfileState(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(st.Problems) == 0 {
				t.Fatalf("the catalog has no problem; the case does not test the guard")
			}
			e.wantStatuses(map[int]string{2: "pending"})
			if got := e.requeued(); got != 1 {
				t.Errorf("requeued_total = %d, want 1 (the version bump only)", got)
			}

			// The problem goes away: the move check runs again.
			if err := os.Remove(filepath.Join(e.root, filepath.FromSlash(c.file))); err != nil {
				t.Fatal(err)
			}
			e.reload()
			e.wantStatuses(map[int]string{1: "pending", 2: "pending", 3: "pending"})
			if got := e.requeued(); got != 3 {
				t.Errorf("requeued_total = %d, want 3", got)
			}
		})
	}
}

// TestDriftNoBundleRequeuesNothing checks FR-029 and SC-001: with no bundle, the pass re-queues
// nothing, even for segments whose cards carry a bundle profile.
//
// @created-by T046
// @spec FR-029
func TestDriftNoBundleRequeuesNothing(t *testing.T) {
	e := newDriftEnv(t)
	e.r.root = ""
	e.seed(1, markdownKind, "runbooks/a.md", "runbook", 1, "carded")
	e.seed(2, markdownKind, "notes/b.md", "default", 1, "carded")

	e.reload()

	e.wantStatuses(nil)
	if got := e.requeued(); got != 0 {
		t.Errorf("requeued_total = %d, want 0", got)
	}
}

// TestDriftOtherSourceKindsNeverMove checks that segments of other source kinds keep their state
// when a profile version rises and when a rule moves a path, even when the item path looks like a
// matching markdown path.
//
// @created-by T046
// @spec FR-029
func TestDriftOtherSourceKindsNeverMove(t *testing.T) {
	e := newDriftEnv(t)
	e.seed(1, "claude_code", "runbooks/a.md", "runbook", 1, "carded")
	e.seed(2, "claude_code", "", "default", 1, "carded")
	e.seed(3, markdownKind, "runbooks/b.md", "runbook", 1, "carded") // the control: moves
	e.reload()
	e.wantStatuses(nil)

	e.write("profiles/runbook.yaml", runbookYAML(2, "A new runbook text."))
	e.write("profiles/rules.yaml", "version: 1\nrules:\n  - glob: \"runbooks/*.md\"\n    profile: runbook\n  - glob: \"**/*.md\"\n    profile: runbook\n")
	e.reload()

	e.wantStatuses(map[int]string{3: "pending"})
	if got := e.requeued(); got != 1 {
		t.Errorf("requeued_total = %d, want 1", got)
	}
}

// TestDriftRequeuesEverySegmentOfABatch checks FR-025 on the real data shape: one item has a batch
// of three segments, and the cards point only to the first one (segment_id = batch_id = first
// segment id). A version bump re-queues all three segments, not only the first one.
//
// @created-by REVIEW-FIX-7
// @spec FR-025, FR-027
func TestDriftRequeuesEverySegmentOfABatch(t *testing.T) {
	e := newDriftEnv(t)
	e.exec(`INSERT INTO sources(id, kind, name) VALUES (1, 'markdown', 'notes')`)
	e.exec(`INSERT INTO items(id, source_id, external_id, kind, url, occurred_at)
		VALUES (1, 1, 'a', 'note', 'runbooks/a.md', '2026-11-01T10:00:00Z')`)
	for id := 1; id <= 3; id++ {
		e.exec(`INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash, status, batch_id)
			VALUES (?, 1, ?, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 't', 1, ?, 'carded', 1)`,
			id, id, "h"+strconv.Itoa(id))
	}
	e.exec(`INSERT INTO cards(id, item_id, segment_id, batch_id, seq, title, summary, occurred_at, profile_id, profile_version)
		VALUES (1, 1, 1, 1, 1, 'C', 's', '2026-11-01T10:05:00Z', 'runbook', 1)`)
	e.reload()
	e.wantStatuses(nil)

	e.write("profiles/runbook.yaml", runbookYAML(2, "A new runbook text."))
	e.reload()

	e.wantStatuses(map[int]string{1: "pending", 2: "pending", 3: "pending"})
	if got := e.requeued(); got != 3 {
		t.Errorf("requeued_total = %d, want 3", got)
	}
}
