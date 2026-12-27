package mcpserver

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// marksEnv is a project "marks" with decision cards: old1 and old2 are
// superseded by fresh; fresh conflicts with clash (both ways); plain has no
// marks.
type marksEnv struct {
	st                       *store.Store
	old1, old2, fresh, clash store.Card
	plain                    store.Card
}

// newMarksEnv seeds the cards and the links.
func newMarksEnv(t *testing.T) *marksEnv {
	t.Helper()
	st := newStore(t)
	mk := func(title string, day int) store.Card {
		return store.Card{
			Namespace: "personal", Type: "decision", Title: title, Summary: "marksword " + title,
			Importance: 2, OccurredAt: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC),
		}
	}
	cards := seedCards(t, st, []store.Card{
		mk("Use Postgres", 1), mk("Use MySQL", 2), mk("Use SQLite", 20), mk("Use Mongo", 21), mk("Use files", 10),
	}, "marks", "marks", "marks", "marks", "marks")
	e := &marksEnv{st: st, old1: cards[0], old2: cards[1], fresh: cards[2], clash: cards[3], plain: cards[4]}
	link := func(src, dst int64, relation string) {
		t.Helper()
		if err := st.UpsertCardLink(t.Context(), store.CardLink{SrcCardID: src, DstCardID: dst, Relation: relation}); err != nil {
			t.Fatalf("UpsertCardLink %d->%d %s: %v", src, dst, relation, err)
		}
	}
	// supersedes: from the newer card to the older one; conflicts: stored both ways.
	link(e.fresh.ID, e.old1.ID, "supersedes")
	link(e.fresh.ID, e.old2.ID, "supersedes")
	link(e.fresh.ID, e.clash.ID, "conflicts")
	link(e.clash.ID, e.fresh.ID, "conflicts")
	return e
}

// TestMarksGetDecisions checks the marks in the get_decisions structured
// answer and in the text lines (FR-009).
//
// @created-by T020
// @spec FR-009
func TestMarksGetDecisions(t *testing.T) {
	e := newMarksEnv(t)
	cs := connectStore(t, e.st)
	text, ans := decisionsOK(t, cs, map[string]any{"project": "marks"})

	byID := map[int64]DecisionItem{}
	for _, it := range ans.Items {
		byID[it.CardID] = it
	}
	wantOld := []int64{e.fresh.ID}
	if got := byID[e.old1.ID].SupersededBy; !slices.Equal(got, wantOld) {
		t.Errorf("old1 superseded_by = %v; want %v", got, wantOld)
	}
	if got := byID[e.old2.ID].SupersededBy; !slices.Equal(got, wantOld) {
		t.Errorf("old2 superseded_by = %v; want %v", got, wantOld)
	}
	if got := byID[e.fresh.ID]; len(got.SupersededBy) != 0 || !slices.Equal(got.ConflictsWith, []int64{e.clash.ID}) {
		t.Errorf("fresh marks = %v / %v; want none / [%d]", got.SupersededBy, got.ConflictsWith, e.clash.ID)
	}
	if got := byID[e.plain.ID]; got.SupersededBy != nil || got.ConflictsWith != nil {
		t.Errorf("plain card has marks: %+v", got)
	}
	for _, want := range []string{
		"\n   Superseded by #" + itoa(e.fresh.ID),
		"\n   Conflicts with #" + itoa(e.clash.ID),
		"\n   Conflicts with #" + itoa(e.fresh.ID),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q; text:\n%s", want, text)
		}
	}
}

// TestMarksIdsAscending checks that several ids in one mark are sorted
// ascending and joined in one line.
//
// @created-by T020
// @spec FR-009
func TestMarksIdsAscending(t *testing.T) {
	e := newMarksEnv(t)
	// plain is also superseded by fresh and by clash.
	for _, src := range []int64{e.clash.ID, e.fresh.ID} {
		if err := e.st.UpsertCardLink(t.Context(), store.CardLink{SrcCardID: src, DstCardID: e.plain.ID, Relation: "supersedes"}); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	_, card := getCard(t, e.st, e.plain.ID)
	want := []int64{e.fresh.ID, e.clash.ID}
	slices.Sort(want)
	if !slices.Equal(card.SupersededBy, want) {
		t.Errorf("superseded_by = %v; want %v", card.SupersededBy, want)
	}
	text, _ := getCard(t, e.st, e.plain.ID)
	if line := "\n   Superseded by #" + itoa(want[0]) + ", #" + itoa(want[1]); !strings.Contains(text, line) {
		t.Errorf("text lacks %q; text:\n%s", line, text)
	}
}

// TestMarksSearch checks the marks on search cards and that the order is the
// same with and without marks (FR-014).
//
// @created-by T020
// @spec FR-009
// @spec FR-014
func TestMarksSearch(t *testing.T) {
	e := newMarksEnv(t)
	cs := connectStore(t, e.st)
	res := callTool(t, cs, "search", map[string]any{"query": "marksword"})
	var withMarks SearchAnswer
	decodeStructured(t, res, &withMarks)
	text := resultText(t, res)
	if withMarks.Count != 5 {
		t.Fatalf("count = %d; want 5", withMarks.Count)
	}
	for _, c := range withMarks.Cards {
		switch c.ID {
		case e.old1.ID, e.old2.ID:
			if !slices.Equal(c.SupersededBy, []int64{e.fresh.ID}) {
				t.Errorf("card %d superseded_by = %v", c.ID, c.SupersededBy)
			}
		case e.fresh.ID:
			if !slices.Equal(c.ConflictsWith, []int64{e.clash.ID}) {
				t.Errorf("fresh conflicts_with = %v", c.ConflictsWith)
			}
		case e.plain.ID:
			if c.SupersededBy != nil || c.ConflictsWith != nil {
				t.Errorf("plain card has marks: %+v", c)
			}
		}
	}
	if !strings.Contains(text, "\n   Superseded by #"+itoa(e.fresh.ID)) {
		t.Errorf("text lacks the superseded line:\n%s", text)
	}

	// Same fixture without any links: the order must not change.
	plain := newMarksStoreNoLinks(t)
	res2 := callTool(t, connectStore(t, plain), "search", map[string]any{"query": "marksword"})
	var noMarks SearchAnswer
	decodeStructured(t, res2, &noMarks)
	if got, want := shortCardTitles(withMarks.Cards), shortCardTitles(noMarks.Cards); !slices.Equal(got, want) {
		t.Errorf("order with marks = %v; without marks = %v", got, want)
	}
}

// newMarksStoreNoLinks seeds the cards of newMarksEnv without links.
func newMarksStoreNoLinks(t *testing.T) *store.Store {
	t.Helper()
	st := newStore(t)
	mk := func(title string, day int) store.Card {
		return store.Card{
			Namespace: "personal", Type: "decision", Title: title, Summary: "marksword " + title,
			Importance: 2, OccurredAt: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC),
		}
	}
	seedCards(t, st, []store.Card{
		mk("Use Postgres", 1), mk("Use MySQL", 2), mk("Use SQLite", 20), mk("Use Mongo", 21), mk("Use files", 10),
	}, "marks", "marks", "marks", "marks", "marks")
	return st
}

// shortCardTitles returns the titles of short cards in order.
func shortCardTitles(cards []ShortCard) []string {
	out := make([]string, 0, len(cards))
	for _, c := range cards {
		out = append(out, c.Title)
	}
	return out
}

// TestMarksRecent checks the marks on recent cards.
//
// @created-by T020
// @spec FR-009
func TestMarksRecent(t *testing.T) {
	e := newMarksEnv(t)
	cs := connectWith(t, e.st, WithClock(func() time.Time { return time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC) }))
	res := callTool(t, cs, "recent", map[string]any{"days": 30, "limit": 20})
	var ans RecentAnswer
	decodeStructured(t, res, &ans)
	found := false
	for _, c := range ans.Cards {
		if c.ID == e.old1.ID {
			found = true
			if !slices.Equal(c.SupersededBy, []int64{e.fresh.ID}) {
				t.Errorf("old1 superseded_by = %v", c.SupersededBy)
			}
		}
		if c.ID == e.plain.ID && (c.SupersededBy != nil || c.ConflictsWith != nil) {
			t.Errorf("plain card has marks: %+v", c)
		}
	}
	if !found {
		t.Fatalf("recent lacks old1: %+v", ans.Cards)
	}
	if text := resultText(t, res); !strings.Contains(text, "\n   Superseded by #"+itoa(e.fresh.ID)) {
		t.Errorf("text lacks the superseded line:\n%s", text)
	}
}

// TestMarksGetCard checks the marks of get_card: the lines come right after
// the title line, and the related list drops marked cards and the cards this
// card supersedes.
//
// @created-by T020
// @spec FR-009
func TestMarksGetCard(t *testing.T) {
	e := newMarksEnv(t)
	// fresh also has a plain "related" link to old1, clash and plain.
	for _, dst := range []int64{e.old1.ID, e.clash.ID, e.plain.ID} {
		if err := e.st.UpsertCardLink(t.Context(), store.CardLink{SrcCardID: e.fresh.ID, DstCardID: dst}); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	text, fresh := getCard(t, e.st, e.fresh.ID)
	if !slices.Equal(fresh.ConflictsWith, []int64{e.clash.ID}) || fresh.SupersededBy != nil {
		t.Errorf("fresh marks = %v / %v", fresh.SupersededBy, fresh.ConflictsWith)
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 3 || lines[1] != "   Conflicts with #"+itoa(e.clash.ID) || !strings.HasPrefix(lines[2], "Importance ") {
		t.Errorf("mark line is not right after the title line:\n%s", text)
	}
	var related []int64
	for _, r := range fresh.Related {
		related = append(related, r.ID)
	}
	// old1 and old2 are superseded by fresh (fresh is newer), clash conflicts: only plain stays.
	if !slices.Equal(related, []int64{e.plain.ID}) {
		t.Errorf("related = %v; want [%d]", related, e.plain.ID)
	}

	// The older card: fresh is in superseded_by and is not listed in related.
	_, old := getCard(t, e.st, e.old1.ID)
	if !slices.Equal(old.SupersededBy, []int64{e.fresh.ID}) {
		t.Errorf("old1 superseded_by = %v", old.SupersededBy)
	}
	for _, r := range old.Related {
		if r.ID == e.fresh.ID {
			t.Errorf("old1 related lists the card that supersedes it: %+v", old.Related)
		}
	}
}

// TestMarksNoMarksBytesEqual checks FR-010: a card without marks gives no mark
// keys in the JSON and no mark lines in the text.
//
// @created-by T020
// @spec FR-010
func TestMarksNoMarksBytesEqual(t *testing.T) {
	st := newMarksStoreNoLinks(t)
	cs := connectStore(t, st)
	for name, args := range map[string]map[string]any{
		"search":        {"query": "marksword"},
		"recent":        {"days": 365, "limit": 20},
		"get_decisions": {"project": "marks"},
		"get_card":      {"id": 1},
	} {
		res := callTool(t, cs, name, args)
		if res.IsError {
			t.Fatalf("%s: isError: %s", name, resultText(t, res))
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		for _, bad := range []string{"superseded_by", "conflicts_with"} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("%s JSON has %q: %s", name, bad, raw)
			}
		}
		if text := resultText(t, res); strings.Contains(text, "Superseded by") || strings.Contains(text, "Conflicts with") {
			t.Errorf("%s text has a mark line:\n%s", name, text)
		}
	}
}

// itoa formats a card id.
func itoa(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}
