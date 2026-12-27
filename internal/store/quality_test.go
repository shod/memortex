package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// qSeed holds a store and helpers that create cards for the quality tests.
//
// @created-by T013
type qSeed struct {
	t       *testing.T
	s       *Store
	sources map[string]int64 // source kind -> source id
	alpha   int64            // project id of slug "alpha"
	beta    int64            // project id of slug "beta"
	n       int
}

// qCardOpt describes one card made by qSeed.card. Zero values give a plain old llm card
// in project alpha, namespace personal.
//
// @created-by T013
type qCardOpt struct {
	kind     string // source kind: claude_code (default), manual, outcome
	project  int64  // 0 means project alpha
	ns       string // default personal
	title    string
	summary  string
	ageDays  int // default 100
	atoms    int
	pinned   bool
	imported bool // sets sync_hash
}

// newQSeed opens a temp store with three sources and two projects.
//
// @created-by T013
func newQSeed(t *testing.T) *qSeed {
	t.Helper()
	s, _ := openCardsStore(t)
	g := &qSeed{t: t, s: s, sources: map[string]int64{}}
	for _, kind := range []string{"claude_code", "outcome"} {
		res, err := s.db.ExecContext(t.Context(),
			`INSERT INTO sources(kind, name) VALUES (?, ?)`, kind, "quality-"+kind)
		if err != nil {
			t.Fatalf("insert source %s: %v", kind, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("source id: %v", err)
		}
		g.sources[kind] = id
	}
	var manual int64
	if err := s.db.QueryRowContext(t.Context(),
		`SELECT id FROM sources WHERE name = 'cards-test'`).Scan(&manual); err != nil {
		t.Fatalf("manual source id: %v", err)
	}
	g.sources["manual"] = manual
	var err error
	if g.alpha, err = s.UpsertProject(t.Context(), Project{Slug: "alpha", Name: "alpha"}); err != nil {
		t.Fatalf("UpsertProject alpha: %v", err)
	}
	if g.beta, err = s.UpsertProject(t.Context(), Project{Slug: "beta", Name: "beta"}); err != nil {
		t.Fatalf("UpsertProject beta: %v", err)
	}
	return g
}

// exec runs one SQL statement or fails the test.
//
// @created-by T013
func (g *qSeed) exec(query string, args ...any) {
	g.t.Helper()
	if _, err := g.s.db.ExecContext(g.t.Context(), query, args...); err != nil {
		g.t.Fatalf("exec %q: %v", query, err)
	}
}

// count runs a COUNT query and returns the number.
//
// @created-by T013
func (g *qSeed) count(query string, args ...any) int {
	g.t.Helper()
	var n int
	if err := g.s.db.QueryRowContext(g.t.Context(), query, args...).Scan(&n); err != nil {
		g.t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// card creates a card as described by o.
//
// @created-by T013
func (g *qSeed) card(o qCardOpt) Card {
	g.t.Helper()
	g.n++
	kind := o.kind
	if kind == "" {
		kind = "claude_code"
	}
	age := o.ageDays
	if age == 0 {
		age = 100
	}
	c := validCard(insertItem(g.t.Context(), g.t, g.s, g.sources[kind], fmt.Sprintf("q-%d", g.n)))
	c.Title = fmt.Sprintf("Card %d", g.n)
	if o.title != "" {
		c.Title = o.title
	}
	c.Summary = fmt.Sprintf("A summary of the card %d", g.n)
	if o.summary != "" {
		c.Summary = o.summary
	}
	if o.ns != "" {
		c.Namespace = o.ns
	}
	c.Pinned = o.pinned
	c.OccurredAt = time.Now().UTC().Add(-time.Duration(age) * 24 * time.Hour)
	project := o.project
	if project == 0 {
		project = g.alpha
	}
	c.ProjectID = &project
	atoms := "["
	for i := range o.atoms {
		if i > 0 {
			atoms += ","
		}
		atoms += fmt.Sprintf(`{"type":"fact","text":"atom %d"}`, i)
	}
	c.AtomsJSON = atoms + "]"
	id, err := g.s.CreateCard(g.t.Context(), c)
	if err != nil {
		g.t.Fatalf("CreateCard: %v", err)
	}
	if o.imported {
		g.exec(`UPDATE cards SET sync_hash = 'hash' WHERE id = ?`, id)
	}
	stored, err := g.s.GetCard(g.t.Context(), id)
	if err != nil {
		g.t.Fatalf("GetCard: %v", err)
	}
	return stored
}

// qrow inserts one card_quality row with raw SQL. A group of 0 means no group.
//
// @created-by T013
func (g *qSeed) qrow(cardID int64, thin bool, reason string, group int64, score int) {
	g.t.Helper()
	var grp, sc any
	if group != 0 {
		grp, sc = group, score
	}
	g.exec(`INSERT INTO card_quality(card_id, thin, thin_reason, dup_group, dup_score)
		VALUES (?, ?, ?, ?, ?)`, cardID, boolToInt(thin), reason, grp, sc)
}

// built marks the quality_state as a finished ok build.
//
// @created-by T013
func (g *qSeed) built() {
	g.t.Helper()
	g.exec(`UPDATE quality_state SET built_at = '2026-11-17T10:00:00Z', cards_checked = 7,
		duration_ms = 5, status = 'ok' WHERE id = 1`)
}

// counts seeds a card_feedback_counts row.
//
// @created-by T013
func (g *qSeed) counts(uid string, useful, wrong int) {
	g.t.Helper()
	feedbackCountsSeed(g.t, g.s, uid, useful, wrong)
}

// usage seeds a card_usage row.
//
// @created-by T013
func (g *qSeed) usage(uid string, returns, opens int) {
	g.t.Helper()
	g.exec(`INSERT INTO card_usage(card_uid, returns, opens, last_used_at)
		VALUES (?, ?, ?, '2026-11-01T00:00:00Z')`, uid, returns, opens)
}

// worstIDs returns the card ids of the worst list in order.
//
// @created-by T013
func worstIDs(r Report) []int64 {
	ids := make([]int64, 0, len(r.Worst))
	for _, w := range r.Worst {
		ids = append(ids, w.ID)
	}
	return ids
}

// qualityBuiltAt is the build time that qSeed.built writes.
var qualityBuiltAt = time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)

// TestQualityInputPages checks that QualityInput pages all cards by id and fills every field.
//
// @created-by T013
// @spec FR-001
func TestQualityInputPages(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{title: "First", summary: "First summary", atoms: 2, pinned: true})
	b := g.card(qCardOpt{project: g.beta, ns: "work"})
	c := g.card(qCardOpt{})
	g.exec(`UPDATE cards SET project_id = NULL WHERE id = ?`, c.ID)
	d := g.card(qCardOpt{})
	e := g.card(qCardOpt{})

	var all []QualityCardInput
	var after int64
	pages := 0
	for {
		page, err := g.s.QualityInput(t.Context(), after, 2)
		if err != nil {
			t.Fatalf("QualityInput(after=%d): %v", after, err)
		}
		if len(page) == 0 {
			break
		}
		if len(page) > 2 {
			t.Fatalf("page has %d cards, limit is 2", len(page))
		}
		pages++
		all = append(all, page...)
		after = page[len(page)-1].ID
	}
	if pages != 3 {
		t.Errorf("pages = %d, want 3", pages)
	}
	wantIDs := []int64{a.ID, b.ID, c.ID, d.ID, e.ID}
	var gotIDs []int64
	for _, in := range all {
		gotIDs = append(gotIDs, in.ID)
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("ids = %v, want %v", gotIDs, wantIDs)
	}
	wantA := QualityCardInput{
		ID: a.ID, Project: "alpha", Namespace: "personal",
		Title: "First", Summary: "First summary", Atoms: 2, Pinned: true,
	}
	if all[0] != wantA {
		t.Errorf("card a = %+v, want %+v", all[0], wantA)
	}
	if all[1].Project != "beta" || all[1].Namespace != "work" || all[1].Atoms != 0 || all[1].Pinned {
		t.Errorf("card b = %+v, want project beta, namespace work, 0 atoms, not pinned", all[1])
	}
	if all[2].Project != "" {
		t.Errorf("card without project has Project %q, want empty", all[2].Project)
	}
}

// TestSaveQualityReplacesRowsAndState checks that SaveQuality replaces all card_quality
// rows and writes quality_state.
//
// @created-by T013
// @spec FR-001
func TestSaveQualityReplacesRowsAndState(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{})
	b := g.card(qCardOpt{})
	c := g.card(qCardOpt{})
	g.qrow(a.ID, true, "short", 0, 0)
	g.qrow(b.ID, false, "", 0, 0)

	rows := []QualityRow{
		{CardID: c.ID, Thin: true, ThinReason: "repeats_title"},
		{CardID: b.ID, DupGroup: b.ID, DupScore: 91},
	}
	info := QualityBuildInfo{BuiltAt: qualityBuiltAt, CardsChecked: 3, DurationMS: 42}
	if err := g.s.SaveQuality(t.Context(), rows, info); err != nil {
		t.Fatalf("SaveQuality: %v", err)
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality`); n != 2 {
		t.Errorf("card_quality rows = %d, want 2", n)
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality WHERE card_id = ?`, a.ID); n != 0 {
		t.Errorf("old row of card a is still there")
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality WHERE card_id = ? AND thin = 1
		AND thin_reason = 'repeats_title' AND dup_group IS NULL AND dup_score IS NULL`, c.ID); n != 1 {
		t.Errorf("row of card c is wrong or missing")
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality WHERE card_id = ? AND thin = 0
		AND dup_group = ? AND dup_score = 91`, b.ID, b.ID); n != 1 {
		t.Errorf("row of card b is wrong or missing")
	}
	if n := g.count(`SELECT COUNT(*) FROM quality_state WHERE id = 1 AND status = 'ok'
		AND error_class = '' AND cards_checked = 3 AND duration_ms = 42
		AND built_at LIKE '2026-11-17T10:00:00%'`); n != 1 {
		t.Errorf("quality_state was not updated: status %s, built_at %s",
			sqlOne(t, g.s, `SELECT status FROM quality_state`),
			sqlOne(t, g.s, `SELECT COALESCE(built_at, 'NULL') FROM quality_state`))
	}
}

// TestSaveQualityDeletesOrphans checks that SaveQuality deletes feedback, counts and usage
// rows whose uid has no card, and keeps the rows of live cards.
//
// @created-by T013
// @spec FR-029
func TestSaveQualityDeletesOrphans(t *testing.T) {
	g := newQSeed(t)
	live := g.card(qCardOpt{})
	for _, uid := range []string{live.UID, qualityOrphanUID} {
		g.exec(`INSERT INTO card_feedback(card_uid, verdict, source, created_at)
			VALUES (?, 'wrong', 'user', '2026-11-01T00:00:00Z')`, uid)
		g.counts(uid, 0, 1)
		g.usage(uid, 2, 1)
	}
	err := g.s.SaveQuality(t.Context(), []QualityRow{{CardID: live.ID}},
		QualityBuildInfo{BuiltAt: time.Now().UTC(), CardsChecked: 1})
	if err != nil {
		t.Fatalf("SaveQuality: %v", err)
	}
	for _, table := range []string{"card_feedback", "card_feedback_counts", "card_usage"} {
		if n := g.count(`SELECT COUNT(*) FROM `+table+` WHERE card_uid = ?`, qualityOrphanUID); n != 0 {
			t.Errorf("%s keeps %d orphan rows", table, n)
		}
		if n := g.count(`SELECT COUNT(*) FROM `+table+` WHERE card_uid = ?`, live.UID); n != 1 {
			t.Errorf("%s has %d rows of the live card, want 1", table, n)
		}
	}
}

// TestSaveQualityIsOneTransaction checks that a failing SaveQuality leaves old rows, orphan
// rows and quality_state as they were.
//
// @created-by T013
// @spec FR-001
func TestSaveQualityIsOneTransaction(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{})
	g.qrow(a.ID, true, "short", 0, 0)
	g.counts(qualityOrphanUID, 1, 0)

	// The second row repeats the card id: the primary key fails on the second insert.
	rows := []QualityRow{{CardID: a.ID}, {CardID: a.ID}}
	err := g.s.SaveQuality(t.Context(), rows, QualityBuildInfo{BuiltAt: time.Now().UTC(), CardsChecked: 2})
	if err == nil {
		t.Fatal("SaveQuality with a repeated card id returned nil error")
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality WHERE card_id = ? AND thin = 1`, a.ID); n != 1 {
		t.Errorf("old card_quality row was not kept after a failed save")
	}
	if n := g.count(`SELECT COUNT(*) FROM card_feedback_counts WHERE card_uid = ?`, qualityOrphanUID); n != 1 {
		t.Errorf("orphan row was deleted although the transaction failed")
	}
	if got := sqlOne(t, g.s, `SELECT status FROM quality_state WHERE id = 1`); got != "never" {
		t.Errorf("quality_state.status = %q after a failed save, want never", got)
	}
}

// TestSaveQualitySkipsVanishedCard checks that a row of a card deleted during the build is
// skipped and the build still saves.
//
// @created-by T017
// @spec FR-001
func TestSaveQualitySkipsVanishedCard(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{})
	rows := []QualityRow{{CardID: a.ID, Thin: true, ThinReason: "short"}, {CardID: 987654321}}
	if err := g.s.SaveQuality(t.Context(), rows, QualityBuildInfo{BuiltAt: time.Now().UTC(), CardsChecked: 2}); err != nil {
		t.Fatalf("SaveQuality with a vanished card: %v", err)
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality`); n != 1 {
		t.Errorf("card_quality rows = %d, want 1 (vanished card skipped)", n)
	}
	if got := sqlOne(t, g.s, `SELECT status FROM quality_state WHERE id = 1`); got != "ok" {
		t.Errorf("quality_state.status = %q, want ok", got)
	}
}

// TestSaveQualityFailureKeepsRows checks that SaveQualityFailure keeps card_quality rows and
// marks the state failed with the error class.
//
// @created-by T013
// @spec FR-001
func TestSaveQualityFailureKeepsRows(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{})
	g.qrow(a.ID, true, "short", 0, 0)
	g.built()

	if err := g.s.SaveQualityFailure(t.Context(), "input_failed"); err != nil {
		t.Fatalf("SaveQualityFailure: %v", err)
	}
	if n := g.count(`SELECT COUNT(*) FROM card_quality WHERE card_id = ?`, a.ID); n != 1 {
		t.Errorf("card_quality rows = %d after a failure, want the old row kept", n)
	}
	if got := sqlOne(t, g.s, `SELECT status FROM quality_state WHERE id = 1`); got != "failed" {
		t.Errorf("status = %q, want failed", got)
	}
	if got := sqlOne(t, g.s, `SELECT error_class FROM quality_state WHERE id = 1`); got != "input_failed" {
		t.Errorf("error_class = %q, want input_failed", got)
	}
	if got := sqlOne(t, g.s, `SELECT built_at FROM quality_state WHERE id = 1`); got != "2026-11-17T10:00:00Z" {
		t.Errorf("built_at = %q, want the old build time kept", got)
	}
	sum, err := g.s.QualitySummary(t.Context())
	if err != nil {
		t.Fatalf("QualitySummary: %v", err)
	}
	if sum.Status != "failed" || sum.ErrorClass != "input_failed" {
		t.Errorf("summary status, class = %q, %q; want failed, input_failed", sum.Status, sum.ErrorClass)
	}
}

// TestQualityReportCounts checks totals, origin rules, the unused rule, marks and the worst
// list of one mixed data set. A card counts as useful when useful > wrong and as wrong when
// wrong > useful.
//
// @created-by T013
// @spec FR-008
func TestQualityReportCounts(t *testing.T) {
	g := newQSeed(t)
	c1 := g.card(qCardOpt{})                            // llm, thin, old, no usage
	c2 := g.card(qCardOpt{})                            // llm, duplicate, used
	c3 := g.card(qCardOpt{})                            // llm, duplicate, used
	c4 := g.card(qCardOpt{kind: "manual", ageDays: 1})  // own, fresh
	c5 := g.card(qCardOpt{imported: true})              // imported, old, useful
	c6 := g.card(qCardOpt{})                            // llm, old, zero usage, marked wrong
	g.card(qCardOpt{ageDays: 1})                        // llm, fresh, no quality row
	c8 := g.card(qCardOpt{kind: "outcome", ageDays: 1}) // own, fresh
	g.qrow(c1.ID, true, "short", 0, 0)
	g.qrow(c2.ID, false, "", c2.ID, 88)
	g.qrow(c3.ID, false, "", c2.ID, 88)
	g.qrow(c4.ID, false, "", 0, 0)
	g.qrow(c5.ID, false, "", 0, 0)
	g.qrow(c6.ID, false, "", 0, 0)
	g.qrow(c8.ID, false, "", 0, 0)
	g.built()
	g.usage(c2.UID, 1, 0)
	g.usage(c3.UID, 0, 2)
	g.usage(c6.UID, 0, 0)
	g.counts(c5.UID, 2, 0)
	g.counts(c6.UID, 1, 3)
	g.counts(qualityOrphanUID, 9, 9) // an orphan is never counted

	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if r.Status != "ok" || r.BuiltAt == nil || !r.BuiltAt.Equal(qualityBuiltAt) {
		t.Errorf("status/built_at = %q / %v, want ok / %v", r.Status, r.BuiltAt, qualityBuiltAt)
	}
	checks := []struct {
		name      string
		got, want int
	}{
		{"total", r.Total, 8},
		{"not_checked", r.NotChecked, 1},
		{"thin", r.Thin, 1},
		{"dup_groups", r.DupGroups, 1},
		{"dup_cards", r.DupCards, 2},
		{"unused", r.Unused, 3},
		{"useful", r.Useful, 1},
		{"wrong", r.Wrong, 1},
		{"unused_days", r.UnusedDays, 30},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	wantOrigin := map[string]QualityCounts{
		"llm":      {Total: 5, Thin: 1, DupCards: 2, Unused: 2, Wrong: 1},
		"own":      {Total: 2},
		"imported": {Total: 1, Unused: 1},
	}
	for origin, want := range wantOrigin {
		if got := r.ByOrigin[origin]; got != want {
			t.Errorf("by_origin[%s] = %+v, want %+v", origin, got, want)
		}
	}
	// Worst: wrong first (c6), then thin (c1), then unused (c5).
	if got, want := worstIDs(r), []int64{c6.ID, c1.ID, c5.ID}; !slices.Equal(got, want) {
		t.Fatalf("worst ids = %v, want %v", got, want)
	}
	w := r.Worst[0]
	if w.Title != c6.Title || w.Project != "alpha" || w.Type != "note" || w.Origin != "llm" ||
		w.Useful != 1 || w.Wrong != 3 || w.Date.IsZero() {
		t.Errorf("worst[0] = %+v, want c6 fields", w)
	}
	if want := []string{"wrong", "unused"}; !slices.Equal(w.Reasons, want) {
		t.Errorf("worst[0] reasons = %v, want %v", w.Reasons, want)
	}
	if want := []string{"thin", "unused"}; !slices.Equal(r.Worst[1].Reasons, want) {
		t.Errorf("worst[1] reasons = %v, want %v", r.Worst[1].Reasons, want)
	}
	if want := []string{"unused"}; !slices.Equal(r.Worst[2].Reasons, want) {
		t.Errorf("worst[2] reasons = %v, want %v", r.Worst[2].Reasons, want)
	}
	if r.Worst[2].Origin != "imported" {
		t.Errorf("worst[2] origin = %q, want imported", r.Worst[2].Origin)
	}
}

// TestQualityReportNeverBuilt checks that a report before the first build has status never,
// no build time and every card not checked, while marks are still counted.
//
// @created-by T013
// @spec FR-008
func TestQualityReportNeverBuilt(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{ageDays: 1})
	g.card(qCardOpt{ageDays: 1})
	g.counts(a.UID, 3, 0)

	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if r.Status != "never" || r.BuiltAt != nil {
		t.Errorf("status/built_at = %q / %v, want never / nil", r.Status, r.BuiltAt)
	}
	if r.Total != 2 || r.NotChecked != 2 || r.Thin != 0 || r.DupGroups != 0 || r.DupCards != 0 {
		t.Errorf("report = %+v, want total 2, not_checked 2, no thin or duplicates", r)
	}
	if r.Useful != 1 || r.Wrong != 0 {
		t.Errorf("useful/wrong = %d/%d, want 1/0 (marks are counted before a build)", r.Useful, r.Wrong)
	}
}

// TestQualityReportWorstOrderAndLimit checks that ties sort newest first and that
// quality.worst_limit cuts the list.
//
// @created-by T013
// @spec FR-008
func TestQualityReportWorstOrderAndLimit(t *testing.T) {
	g := newQSeed(t)
	old60 := g.card(qCardOpt{ageDays: 60})
	old40 := g.card(qCardOpt{ageDays: 40})
	old50 := g.card(qCardOpt{ageDays: 50})
	g.card(qCardOpt{ageDays: 1}) // fresh: never in the worst list
	g.built()

	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if got, want := worstIDs(r), []int64{old40.ID, old50.ID, old60.ID}; !slices.Equal(got, want) {
		t.Errorf("worst ids = %v, want newest first %v", got, want)
	}

	if err := g.s.SetSetting(t.Context(), "quality.worst_limit", "2"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	r, err = g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport (limit 2): %v", err)
	}
	if got, want := worstIDs(r), []int64{old40.ID, old50.ID}; !slices.Equal(got, want) {
		t.Errorf("worst ids with limit 2 = %v, want %v", got, want)
	}
	// The limit cuts the list only; the unused count stays full.
	if r.Unused != 3 {
		t.Errorf("unused = %d, want 3", r.Unused)
	}
}

// TestQualityReportUnusedDaysSetting checks that quality.unused_days moves the unused border.
//
// @created-by T013
// @spec FR-008
func TestQualityReportUnusedDaysSetting(t *testing.T) {
	g := newQSeed(t)
	g.card(qCardOpt{ageDays: 20})
	g.card(qCardOpt{ageDays: 40})
	if err := g.s.SetSetting(t.Context(), "quality.unused_days", "10"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if r.Unused != 2 || r.UnusedDays != 10 {
		t.Errorf("unused/unused_days = %d/%d, want 2/10", r.Unused, r.UnusedDays)
	}
}

// TestQualityReportGroups checks the duplicate groups with their cards and the supersedes link.
//
// @created-by T013
// @spec FR-008
func TestQualityReportGroups(t *testing.T) {
	g := newQSeed(t)
	a := g.card(qCardOpt{ageDays: 5})
	b := g.card(qCardOpt{ageDays: 4})
	c := g.card(qCardOpt{ageDays: 3})
	d := g.card(qCardOpt{ageDays: 2})
	e := g.card(qCardOpt{ageDays: 1})
	g.qrow(a.ID, false, "", a.ID, 86)
	g.qrow(b.ID, false, "", a.ID, 86)
	g.qrow(c.ID, false, "", a.ID, 86)
	g.qrow(d.ID, false, "", d.ID, 93)
	g.qrow(e.ID, false, "", d.ID, 93)
	g.built()
	// b is newer than a and supersedes it (links go from the newer to the older card).
	g.exec(`INSERT INTO card_links(src_card_id, dst_card_id, relation, origin)
		VALUES (?, ?, 'supersedes', 'auto')`, b.ID, a.ID)

	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if r.DupGroups != 2 || r.DupCards != 5 {
		t.Errorf("dup_groups/dup_cards = %d/%d, want 2/5", r.DupGroups, r.DupCards)
	}
	if len(r.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(r.Groups))
	}
	g1, g2 := r.Groups[0], r.Groups[1]
	if g1.Group != a.ID || g1.Score != 86 || g2.Group != d.ID || g2.Score != 93 {
		t.Errorf("groups = {%d %d} {%d %d}, want {%d 86} {%d 93}",
			g1.Group, g1.Score, g2.Group, g2.Score, a.ID, d.ID)
	}
	var ids1 []int64
	supersedes := map[int64]int64{}
	for _, cc := range g1.Cards {
		ids1 = append(ids1, cc.ID)
		supersedes[cc.ID] = cc.Supersedes
	}
	if want := []int64{a.ID, b.ID, c.ID}; !slices.Equal(ids1, want) {
		t.Fatalf("group 1 card ids = %v, want %v", ids1, want)
	}
	if supersedes[b.ID] != a.ID || supersedes[a.ID] != 0 || supersedes[c.ID] != 0 {
		t.Errorf("supersedes = %v, want only b -> a", supersedes)
	}
	if first := g1.Cards[0]; first.Title != a.Title || first.Project != "alpha" ||
		first.Type != "note" || first.Date.IsZero() {
		t.Errorf("group card = %+v, want title, project, type and date of card a", first)
	}
	if len(g2.Cards) != 2 {
		t.Errorf("group 2 has %d cards, want 2", len(g2.Cards))
	}
}

// TestQualityReportFilters checks the project and namespace filters and an unknown project.
//
// @created-by T013
// @spec FR-008
func TestQualityReportFilters(t *testing.T) {
	g := newQSeed(t)
	g.card(qCardOpt{})
	g.card(qCardOpt{})
	g.card(qCardOpt{project: g.beta, ns: "work"})
	g.card(qCardOpt{project: g.beta})
	g.built()

	cases := []struct {
		name   string
		filter QualityFilter
		total  int
	}{
		{"none", QualityFilter{}, 4},
		{"project beta", QualityFilter{Project: "beta"}, 2},
		{"namespace personal", QualityFilter{Namespace: "personal"}, 3},
		{"project beta and namespace work", QualityFilter{Project: "beta", Namespace: "work"}, 1},
		{"unknown project", QualityFilter{Project: "no-such-project"}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := g.s.QualityReport(t.Context(), c.filter)
			if err != nil {
				t.Fatalf("QualityReport: %v", err)
			}
			if r.Total != c.total {
				t.Errorf("total = %d, want %d", r.Total, c.total)
			}
			if r.Filter != c.filter {
				t.Errorf("filter = %+v, want %+v", r.Filter, c.filter)
			}
			if c.total == 0 && (r.Thin != 0 || r.Unused != 0 || r.NotChecked != 0 || r.DupGroups != 0 ||
				r.Useful != 0 || r.Wrong != 0 || len(r.Worst) != 0 || len(r.Groups) != 0) {
				t.Errorf("unknown project report = %+v, want zero counts", r)
			}
		})
	}
}

// TestQualitySummaryData checks the status line data after a build.
//
// @created-by T013
// @spec FR-008
func TestQualitySummaryData(t *testing.T) {
	g := newQSeed(t)
	cards := make([]Card, 10)
	for i := range cards {
		cards[i] = g.card(qCardOpt{ageDays: 1})
	}
	g.qrow(cards[0].ID, true, "short", 0, 0)
	g.qrow(cards[1].ID, true, "short", 0, 0)
	g.qrow(cards[2].ID, false, "", cards[2].ID, 90)
	g.qrow(cards[3].ID, false, "", cards[2].ID, 90)
	g.card(qCardOpt{}) // old, no usage: the only unused card
	g.built()
	g.counts(cards[4].UID, 0, 2)

	sum, err := g.s.QualitySummary(t.Context())
	if err != nil {
		t.Fatalf("QualitySummary: %v", err)
	}
	if sum.Status != "ok" || sum.BuiltAt == nil || !sum.BuiltAt.Equal(qualityBuiltAt) {
		t.Errorf("status/built_at = %q / %v, want ok / %v", sum.Status, sum.BuiltAt, qualityBuiltAt)
	}
	// 2 thin of 11 cards is 18% (rounded); one duplicate group; one unused; one wrong.
	if sum.ThinPct != 18 || sum.DupGroups != 1 || sum.Unused != 1 || sum.Wrong != 1 {
		t.Errorf("summary = %+v, want thin 18%%, dup groups 1, unused 1, wrong 1", sum)
	}
}

// TestQualitySummaryNeverBuilt checks that the summary before a build has status never and no time.
//
// @created-by T013
// @spec FR-008
func TestQualitySummaryNeverBuilt(t *testing.T) {
	g := newQSeed(t)
	sum, err := g.s.QualitySummary(t.Context())
	if err != nil {
		t.Fatalf("QualitySummary: %v", err)
	}
	if sum.Status != "never" || sum.BuiltAt != nil {
		t.Errorf("summary = %+v, want status never and no build time", sum)
	}
}

// TestQualityWritesReadOnly checks that every quality write fails with ErrReadOnly on a
// read-only store.
//
// @created-by T013
// @spec FR-007
func TestQualityWritesReadOnly(t *testing.T) {
	g := newQSeed(t)
	g.s.mode = ReadOnly
	if err := g.s.SaveQuality(t.Context(), nil, QualityBuildInfo{}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("SaveQuality err = %v, want ErrReadOnly", err)
	}
	if err := g.s.SaveQualityFailure(t.Context(), "x"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("SaveQualityFailure err = %v, want ErrReadOnly", err)
	}
}
