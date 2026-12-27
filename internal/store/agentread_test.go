package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// summaryNow is the fixed "now" of the project summary tests.
var summaryNow = time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)

// summarySeed adds cards to one store and keeps item ids unique.
type summarySeed struct {
	t        *testing.T
	s        *store.Store
	sourceID int64
	n        int
}

func newSummarySeed(t *testing.T) *summarySeed {
	t.Helper()
	s := newStore(t)
	sourceID, err := s.UpsertSource(t.Context(), store.Source{Kind: "manual", Name: "summary-seed", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	return &summarySeed{t: t, s: s, sourceID: sourceID}
}

func (g *summarySeed) project(slug string) int64 {
	g.t.Helper()
	pid, err := g.s.UpsertProject(g.t.Context(), store.Project{Slug: slug, Name: slug})
	if err != nil {
		g.t.Fatalf("UpsertProject: %v", err)
	}
	return pid
}

// card adds a card of the given type and age (days before summaryNow).
func (g *summarySeed) card(pid int64, title, typ string, daysAgo int, pinned bool, techs ...string) int64 {
	g.t.Helper()
	ctx := g.t.Context()
	g.n++
	at := summaryNow.AddDate(0, 0, -daysAgo)
	itemID, err := g.s.CreateItem(ctx, store.Item{
		SourceID: g.sourceID, ExternalID: fmt.Sprintf("sum-%d", g.n), Kind: "note",
		ProjectID: &pid, OccurredAt: at,
	})
	if err != nil {
		g.t.Fatalf("CreateItem: %v", err)
	}
	c := mcpCard(title, at)
	c.ItemID, c.Seq, c.ProjectID, c.Type, c.Pinned = itemID, 1, &pid, typ, pinned
	id, err := g.s.CreateCard(ctx, c)
	if err != nil {
		g.t.Fatalf("CreateCard: %v", err)
	}
	for _, name := range techs {
		eid, err := g.s.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: name, DisplayName: name})
		if err != nil {
			g.t.Fatalf("UpsertEntity: %v", err)
		}
		if err := g.s.LinkCardEntity(ctx, id, eid); err != nil {
			g.t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	return id
}

// TestProjectBySlugFold checks the case-insensitive lookup and the not-found error.
//
// @created-by T011
// @spec FR-004
func TestProjectBySlugFold(t *testing.T) {
	g := newSummarySeed(t)
	pid := g.project("stargazer")
	got, err := g.s.ProjectBySlugFold(t.Context(), "", "Stargazer")
	if err != nil {
		t.Fatalf("ProjectBySlugFold(Stargazer): %v", err)
	}
	if got.ID != pid || got.Slug != "stargazer" {
		t.Errorf("got project %d %q, want %d stargazer", got.ID, got.Slug, pid)
	}
	if _, err := g.s.ProjectBySlugFold(t.Context(), "", "unknown"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown slug error = %v, want ErrNotFound", err)
	}
}

// TestProjectSummary checks counts, dates, technologies, agreements and latest work.
//
// @created-by T011
// @spec FR-004
func TestProjectSummary(t *testing.T) {
	g := newSummarySeed(t)
	pid := g.project("alpha")
	other := g.project("beta")
	g.card(other, "other card", "decision", 1, true, "rust")

	// Technologies: go=3, sqlite=2, then ties by name: aaa=1, bbb=1, zz00..zz08=1.
	g.card(pid, "old pinned rule", "note", 60, true, "go", "sqlite")
	g.card(pid, "decision 1", "decision", 50, false, "go")
	g.card(pid, "decision 2", "decision", 40, false, "go", "sqlite")
	for i := range 9 {
		g.card(pid, fmt.Sprintf("decision extra %d", i), "decision", 40-i, false, fmt.Sprintf("zz%02d", i))
	}
	g.card(pid, "work 1", "note", 20, false, "bbb", "aaa")
	g.card(pid, "work 2", "task", 2, false)

	sum, err := g.s.ProjectSummary(t.Context(), "personal", "", pid, summaryNow)
	if err != nil {
		t.Fatalf("ProjectSummary: %v", err)
	}
	if sum.Project.Slug != "alpha" {
		t.Errorf("project slug = %q, want alpha", sum.Project.Slug)
	}
	if want := summaryNow.AddDate(0, 0, -60); !sum.FirstActivity.Equal(want) {
		t.Errorf("FirstActivity = %v, want %v", sum.FirstActivity, want)
	}
	if want := summaryNow.AddDate(0, 0, -2); !sum.LastActivity.Equal(want) {
		t.Errorf("LastActivity = %v, want %v", sum.LastActivity, want)
	}
	if sum.Cards != 14 {
		t.Errorf("Cards = %d, want 14", sum.Cards)
	}
	wantTech := []string{"go", "sqlite", "aaa", "bbb", "zz00", "zz01", "zz02", "zz03", "zz04", "zz05"}
	if !slices.Equal(sum.Technologies, wantTech) {
		t.Errorf("Technologies = %v, want %v", sum.Technologies, wantTech)
	}
	// Pinned first, then the newest decisions: extra 8 (32d) is the newest.
	wantAgree := []string{
		"old pinned rule", "decision extra 8", "decision extra 7", "decision extra 6",
		"decision extra 5", "decision extra 4", "decision extra 3",
	}
	if got := titles(sum.Agreements); !slices.Equal(got, wantAgree) {
		t.Errorf("Agreements = %v, want %v", got, wantAgree)
	}
	// Newest first, last 30 days only: work 2 (2d) and work 1 (20d); the extras are 32d or older.
	wantLatest := []string{"work 2", "work 1"}
	if got := titles(sum.LatestWork); !slices.Equal(got, wantLatest) {
		t.Errorf("LatestWork = %v, want %v", got, wantLatest)
	}
	if sum.LastKnown != nil {
		t.Errorf("LastKnown = %+v, want nil when LatestWork is not empty", sum.LastKnown)
	}
}

// TestProjectSummaryLatestWorkCap checks that latest_work holds at most 7 cards.
//
// @created-by T011
// @spec FR-004
func TestProjectSummaryLatestWorkCap(t *testing.T) {
	g := newSummarySeed(t)
	pid := g.project("alpha")
	for i := range 9 {
		g.card(pid, fmt.Sprintf("w%d", i), "note", i+1, false)
	}
	sum, err := g.s.ProjectSummary(t.Context(), "personal", "", pid, summaryNow)
	if err != nil {
		t.Fatalf("ProjectSummary: %v", err)
	}
	want := []string{"w0", "w1", "w2", "w3", "w4", "w5", "w6"}
	if got := titles(sum.LatestWork); !slices.Equal(got, want) {
		t.Errorf("LatestWork = %v, want %v", got, want)
	}
}

// TestProjectSummaryIdleProject checks the no-card-in-30-days case.
//
// @created-by T011
// @spec FR-004
func TestProjectSummaryIdleProject(t *testing.T) {
	g := newSummarySeed(t)
	pid := g.project("alpha")
	g.card(pid, "older", "note", 90, false)
	g.card(pid, "newest", "note", 45, false)
	sum, err := g.s.ProjectSummary(t.Context(), "personal", "", pid, summaryNow)
	if err != nil {
		t.Fatalf("ProjectSummary: %v", err)
	}
	if len(sum.LatestWork) != 0 {
		t.Errorf("LatestWork = %v, want empty", titles(sum.LatestWork))
	}
	if sum.LastKnown == nil || sum.LastKnown.Title != "newest" {
		t.Fatalf("LastKnown = %+v, want the card %q", sum.LastKnown, "newest")
	}
	if want := summaryNow.AddDate(0, 0, -45); !sum.LastKnown.OccurredAt.Equal(want) {
		t.Errorf("LastKnown date = %v, want %v", sum.LastKnown.OccurredAt, want)
	}
}

// decisionSeed adds cards with atoms, sources and entities for DecisionRows tests.
type decisionSeed struct {
	t   *testing.T
	s   *store.Store
	pid int64
	n   int
}

func newDecisionSeed(t *testing.T) *decisionSeed {
	t.Helper()
	g := &decisionSeed{t: t, s: newStore(t)}
	pid, err := g.s.UpsertProject(t.Context(), store.Project{Slug: "alpha", Name: "alpha"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	g.pid = pid
	return g
}

// card adds a card from a source of the given kind, hoursAgo before summaryNow.
func (g *decisionSeed) card(kind, typ, title, atomsJSON string, hoursAgo int, entities ...string) int64 {
	g.t.Helper()
	ctx := g.t.Context()
	g.n++
	src, err := g.s.UpsertSource(ctx, store.Source{Kind: kind, Name: fmt.Sprintf("dec-%s-%d", kind, g.n), Enabled: true})
	if err != nil {
		g.t.Fatalf("UpsertSource: %v", err)
	}
	at := summaryNow.Add(-time.Duration(hoursAgo) * time.Hour)
	itemID, err := g.s.CreateItem(ctx, store.Item{
		SourceID: src, ExternalID: fmt.Sprintf("dec-%d", g.n), Kind: "note", ProjectID: &g.pid, OccurredAt: at,
	})
	if err != nil {
		g.t.Fatalf("CreateItem: %v", err)
	}
	c := mcpCard(title, at)
	c.ItemID, c.Seq, c.ProjectID, c.Type, c.AtomsJSON, c.Keywords = itemID, 1, &g.pid, typ, atomsJSON, "kw-"+title
	id, err := g.s.CreateCard(ctx, c)
	if err != nil {
		g.t.Fatalf("CreateCard: %v", err)
	}
	for _, name := range entities {
		eid, err := g.s.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: name, DisplayName: name})
		if err != nil {
			g.t.Fatalf("UpsertEntity: %v", err)
		}
		if err := g.s.LinkCardEntity(ctx, id, eid); err != nil {
			g.t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	return id
}

func (g *decisionSeed) rows(max int) []store.DecisionRow {
	g.t.Helper()
	rows, err := g.s.DecisionRows(g.t.Context(), "personal", "", g.pid, max)
	if err != nil {
		g.t.Fatalf("DecisionRows: %v", err)
	}
	return rows
}

// TestDecisionRowsShapes checks the rows of decision cards and decision atoms.
//
// @created-by T022
// @spec FR-022
func TestDecisionRowsShapes(t *testing.T) {
	g := newDecisionSeed(t)
	plain := g.card("manual", "decision", "Use WAL", `[]`, 5)
	withAtoms := g.card("manual", "decision", "Pick sqlite", `[{"type":"decision","text":"sqlite it is"}]`, 4)
	note := g.card("manual", "note", "Notes",
		`[{"type":"fact","text":"f"},{"type":"decision","text":"ship v1"},{"type":"decision","text":"drop v0"}]`, 3)
	g.card("manual", "note", "No decisions", `[{"type":"fact","text":"f"}]`, 2)

	rows := g.rows(50)
	type shape struct {
		id   int64
		atom int
		text string
	}
	var got []shape
	for _, r := range rows {
		got = append(got, shape{r.ID, r.AtomIndex, r.Text})
	}
	want := []shape{{note, 1, "ship v1"}, {note, 2, "drop v0"}, {withAtoms, -1, "Pick sqlite"}, {plain, -1, "Use WAL"}}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
	if rows[0].Project != "alpha" || rows[0].Type != "note" || rows[0].Title != "Notes" {
		t.Errorf("card fields not filled: %+v", rows[0].ShortCardRow)
	}
}

// TestDecisionRowsReasonRejected checks that reason and rejected atoms of the card fill every row.
//
// @created-by T022
// @spec FR-022
func TestDecisionRowsReasonRejected(t *testing.T) {
	g := newDecisionSeed(t)
	g.card("manual", "note", "Outcome", `[{"type":"decision","text":"use Go"},`+
		`{"type":"reason","text":"fast builds"},{"type":"rejected","text":"Rust"},{"type":"rejected","text":"Java"}]`, 1)
	g.card("manual", "decision", "Bare", `[]`, 2)

	rows := g.rows(50)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Reason != "fast builds" || !slices.Equal(rows[0].Rejected, []string{"Rust", "Java"}) {
		t.Errorf("reason/rejected = %q %v", rows[0].Reason, rows[0].Rejected)
	}
	if rows[1].Reason != "" || rows[1].Rejected == nil || len(rows[1].Rejected) != 0 {
		t.Errorf("empty case = %q %#v, want empty reason and empty non-nil list", rows[1].Reason, rows[1].Rejected)
	}
}

// TestDecisionRowsAtomTexts checks that every row carries the texts of all atoms
// of its card, of any type, in order.
//
// @created-by T027
// @spec FR-022
func TestDecisionRowsAtomTexts(t *testing.T) {
	g := newDecisionSeed(t)
	g.card("manual", "note", "Outcome", `[{"type":"decision","text":"use Go"},`+
		`{"type":"fact","text":"uses cgo"},{"type":"rejected","text":"Rust Reason: slow"}]`, 1)
	g.card("manual", "decision", "Bare", `[{"type":"fact","text":"billing module"}]`, 2)
	g.card("manual", "decision", "Empty", `[]`, 3)

	rows := g.rows(50)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	if want := []string{"use Go", "uses cgo", "Rust Reason: slow"}; !slices.Equal(rows[0].AtomTexts, want) {
		t.Errorf("atom row AtomTexts = %v, want %v", rows[0].AtomTexts, want)
	}
	if want := []string{"billing module"}; !slices.Equal(rows[1].AtomTexts, want) {
		t.Errorf("decision card AtomTexts = %v, want %v", rows[1].AtomTexts, want)
	}
	if rows[2].AtomTexts == nil || len(rows[2].AtomTexts) != 0 {
		t.Errorf("empty card AtomTexts = %#v, want empty non-nil", rows[2].AtomTexts)
	}
}

// TestDecisionRowsSourceAndEntities checks the source kind, keywords and entity names.
//
// @created-by T022
// @spec FR-022
func TestDecisionRowsSourceAndEntities(t *testing.T) {
	g := newDecisionSeed(t)
	g.card("claude_code", "decision", "A", `[]`, 2, "sqlite", "go")
	g.card("github", "decision", "B", `[]`, 1)

	rows := g.rows(50)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].SourceKind != "github" || rows[1].SourceKind != "claude_code" {
		t.Errorf("source kinds = %q, %q", rows[0].SourceKind, rows[1].SourceKind)
	}
	if rows[0].Keywords != "kw-B" || len(rows[0].Entities) != 0 {
		t.Errorf("row B keywords/entities = %q %v", rows[0].Keywords, rows[0].Entities)
	}
	ents := slices.Clone(rows[1].Entities)
	slices.Sort(ents)
	if !slices.Equal(ents, []string{"go", "sqlite"}) {
		t.Errorf("entities = %v, want [go sqlite]", ents)
	}
}

// TestDecisionRowsOrder checks occurred_at DESC, card id DESC, then atom index.
//
// @created-by T022
// @spec FR-022
func TestDecisionRowsOrder(t *testing.T) {
	g := newDecisionSeed(t)
	atoms := `[{"type":"decision","text":"x"},{"type":"decision","text":"y"}]`
	old := g.card("manual", "note", "old", atoms, 10)
	first := g.card("manual", "note", "same-1", atoms, 5)
	second := g.card("manual", "note", "same-2", atoms, 5)

	var got []string
	for _, r := range g.rows(50) {
		got = append(got, fmt.Sprintf("%d/%d", r.ID, r.AtomIndex))
	}
	want := []string{
		fmt.Sprintf("%d/0", second), fmt.Sprintf("%d/1", second),
		fmt.Sprintf("%d/0", first), fmt.Sprintf("%d/1", first),
		fmt.Sprintf("%d/0", old), fmt.Sprintf("%d/1", old),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// TestDecisionRowsNonObjectAtoms checks that non-object elements of atoms_json are
// skipped and do not break the call.
//
// @created-by T022
// @spec FR-022
func TestDecisionRowsNonObjectAtoms(t *testing.T) {
	g := newDecisionSeed(t)
	id := g.card("manual", "note", "mixed",
		`["x", 5, null, {"type":"decision","text":"y"}, {"type":"reason","text":"because"}]`, 1)

	rows := g.rows(50)
	if len(rows) != 1 || rows[0].ID != id || rows[0].Text != "y" || rows[0].AtomIndex != 3 {
		t.Fatalf("rows = %+v, want one decision row for atom 3", rows)
	}
	if rows[0].Reason != "because" || !slices.Equal(rows[0].AtomTexts, []string{"y", "because"}) {
		t.Errorf("reason = %q, texts = %v", rows[0].Reason, rows[0].AtomTexts)
	}
}

// TestDecisionRowsBrokenAtomsAndMax checks that broken atoms_json is skipped and max caps the rows.
//
// @created-by T022
// @spec FR-022
func TestDecisionRowsBrokenAtomsAndMax(t *testing.T) {
	g := newDecisionSeed(t)
	g.card("manual", "note", "broken", `{not json`, 1)
	g.card("manual", "decision", "d1", `[]`, 2)
	g.card("manual", "decision", "d2", `[]`, 3)
	g.card("manual", "decision", "d3", `[]`, 4)

	if rows := g.rows(50); len(rows) != 3 {
		t.Errorf("rows = %d, want 3 (broken card skipped)", len(rows))
	}
	rows := g.rows(2)
	if len(rows) != 2 || rows[0].Title != "d1" || rows[1].Title != "d2" {
		t.Errorf("max 2 rows = %+v", rows)
	}
}
