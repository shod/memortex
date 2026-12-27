package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// Fixed times of the seeded cards. They are at noon UTC, so a local day filter
// picks the same cards in every time zone.
var (
	decisionAt = time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	billingAt  = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	errorFixAt = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	fillerAt   = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
)

// readEnv is a temporary store with a server over it.
type readEnv struct {
	st  *store.Store
	h   http.Handler
	src store.Source
	n   int
}

// newReadEnv opens a fresh ReadWrite store in a temp directory and builds a
// server whose Deps.Store is that store.
func newReadEnv(t *testing.T) *readEnv {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &readEnv{
		st:  st,
		h:   New(Deps{Store: st}, testOptions()...).Handler(),
		src: store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true},
	}
}

// seed creates one item and one card for it, in the project slug when it is
// not empty, and returns the card as the store reads it back.
func (e *readEnv) seed(t *testing.T, c store.Card, item store.Item, slug string) store.Card {
	t.Helper()
	ctx := t.Context()
	sourceID, err := e.st.UpsertSource(ctx, e.src)
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if slug != "" {
		pid, err := e.st.UpsertProject(ctx, store.Project{Slug: slug, Name: slug})
		if err != nil {
			t.Fatalf("UpsertProject: %v", err)
		}
		c.ProjectID, item.ProjectID = &pid, &pid
	}
	e.n++
	if item.ExternalID == "" {
		item.ExternalID = fmt.Sprintf("seed-%d", e.n)
	}
	if item.Kind == "" {
		item.Kind = "note"
	}
	item.SourceID, item.OccurredAt = sourceID, c.OccurredAt
	itemID, err := e.st.CreateItem(ctx, item)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	c.ItemID, c.Seq = itemID, 1
	if c.Namespace == "" {
		c.Namespace = "personal"
	}
	if c.Importance == 0 {
		c.Importance = 2
	}
	id, err := e.st.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	got, err := e.st.GetCard(ctx, id)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	return got
}

// get sends GET path through the full handler.
func (e *readEnv) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, e.h, http.MethodGet, path)
}

// plainCard returns a note with the given title and summary.
func plainCard(title, summary string, at time.Time) store.Card {
	return store.Card{Type: "note", Title: title, Summary: summary, OccurredAt: at}
}

// searchEnv seeds the search corpus: the SQLite decision, a billing decision,
// an error fix and fillers notes that all mention sqlite in the summary.
type searchEnv struct {
	*readEnv
	decisionID, billingID, errorFixID int64
}

func newSearchEnv(t *testing.T, fillers int) *searchEnv {
	t.Helper()
	e := &searchEnv{readEnv: newReadEnv(t)}
	e.decisionID = e.seed(t, store.Card{
		Type: "decision", Title: "Why SQLite and not Postgres",
		Summary: "One-file database, no server, FTS5 for search.", OccurredAt: decisionAt,
	}, store.Item{}, "acme-store").ID
	e.billingID = e.seed(t, store.Card{
		Type: "decision", Title: "Postgres for the billing service",
		Summary: "Postgres, not sqlite, because billing needs a server.", OccurredAt: billingAt,
	}, store.Item{}, "billing").ID
	e.errorFixID = e.seed(t, store.Card{
		Type: "error_fix", Title: "SQLite database is locked",
		Summary: "Fixed the locked error with WAL mode.", OccurredAt: errorFixAt,
	}, store.Item{}, "acme-store").ID
	for i := range fillers {
		e.seed(t, plainCard(fmt.Sprintf("Tuning note %d", i), fmt.Sprintf("Note %d about sqlite tuning.", i), fillerAt), store.Item{}, "notes")
	}
	return e
}

// search sends GET /search and decodes a 200 answer.
func (e *readEnv) search(t *testing.T, query string) apiproto.SearchAnswer {
	t.Helper()
	rec := e.get(t, "/search?"+query)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /search?%s = %d, want 200 (body %q)", query, rec.Code, rec.Body.String())
	}
	return decodeJSON[apiproto.SearchAnswer](t, rec)
}

// decodeJSON decodes the body of rec into T and fails on unknown fields.
func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %T: %v (body %q)", v, err, rec.Body.String())
	}
	return v
}

// hitIDs returns the card ids of search hits.
func hitIDs(hits []apiproto.SearchHit) []int64 {
	out := make([]int64, len(hits))
	for i, h := range hits {
		out[i] = h.ID
	}
	return out
}

// cardIDs returns the ids of short cards.
func cardIDs(cards []apiproto.ShortCard) []int64 {
	out := make([]int64, len(cards))
	for i, c := range cards {
		out[i] = c.ID
	}
	return out
}

// wantBadRequest checks a 400 bad_request that names field and does not echo secret.
func wantBadRequest(t *testing.T, rec *httptest.ResponseRecorder, field, secret string) {
	t.Helper()
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %q)", rec.Code, rec.Body.String())
	}
	e := decodeError(t, rec)
	if e.Code != apiproto.CodeBadRequest {
		t.Fatalf("code = %q, want bad_request", e.Code)
	}
	named := false
	for _, f := range e.Fields {
		named = named || f.Name == field
	}
	if !named {
		t.Errorf("fields = %+v, want one named %q", e.Fields, field)
	}
	if secret != "" && strings.Contains(rec.Body.String(), secret) {
		t.Errorf("body echoes the input value %q: %q", secret, rec.Body.String())
	}
}

// @created-by T018
// @spec FR-002
func TestSearchDefaultLimitBestFirst(t *testing.T) {
	e := newSearchEnv(t, 20)

	ans := e.search(t, "q="+url.QueryEscape("sqlite"))

	if len(ans.Hits) != 8 {
		t.Fatalf("hits = %d, want 8 (the search.top_k default)", len(ans.Hits))
	}
	for i, h := range ans.Hits {
		if h.Score <= 0 {
			t.Errorf("hit %d (%d) has score %v, want a positive score", i, h.ID, h.Score)
		}
		if i > 0 && h.Score > ans.Hits[i-1].Score {
			t.Errorf("hit %d score %v is above hit %d score %v: not best first", i, h.Score, i-1, ans.Hits[i-1].Score)
		}
	}
}

// @created-by T018
// @spec FR-002
func TestSearchFindsSQLiteDecisionFirst(t *testing.T) {
	e := newSearchEnv(t, 20)

	ans := e.search(t, "q="+url.QueryEscape("why SQLite"))

	if ans.Query != "why SQLite" {
		t.Errorf("query = %q, want the query text", ans.Query)
	}
	if len(ans.Hits) == 0 || ans.Hits[0].ID != e.decisionID {
		t.Fatalf("hit ids = %v, want the SQLite decision %d first", hitIDs(ans.Hits), e.decisionID)
	}
	top := ans.Hits[0]
	if top.Title != "Why SQLite and not Postgres" || top.Type != "decision" || top.Project != "acme-store" ||
		top.Summary == "" || !top.Date.Equal(decisionAt) || top.Score <= 0 {
		t.Errorf("top hit = %+v, want the decision card of project acme-store with a score", top)
	}
}

// @created-by T018
// @spec FR-002
func TestSearchLimit(t *testing.T) {
	e := newSearchEnv(t, 60)

	t.Run("limit 3 gives 3", func(t *testing.T) {
		if got := len(e.search(t, "q=sqlite&limit=3").Hits); got != 3 {
			t.Fatalf("hits = %d, want 3", got)
		}
	})
	t.Run("limit 500 is clamped to 50", func(t *testing.T) {
		if got := len(e.search(t, "q=sqlite&limit=500").Hits); got != 50 {
			t.Fatalf("hits = %d, want 50", got)
		}
	})
}

// @created-by T018
// @spec FR-002
func TestSearchFilters(t *testing.T) {
	e := newSearchEnv(t, 5)
	cases := []struct {
		name  string
		query string
		want  []int64
	}{
		{"project", "q=sqlite&project=billing", []int64{e.billingID}},
		{"type", "q=sqlite&type=error_fix", []int64{e.errorFixID}},
		{"type outcome is accepted", "q=sqlite&type=outcome", []int64{}},
		{"from", "q=sqlite&from=2026-11-04", []int64{e.errorFixID}},
		{"from and to", "q=sqlite&from=2026-10-15&to=2026-11-04", []int64{e.decisionID}},
		{"from after to", "q=sqlite&from=2026-11-05&to=2026-11-01", []int64{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hitIDs(e.search(t, c.query).Hits)
			if !slices.Equal(got, c.want) {
				t.Fatalf("hit ids = %v, want %v", got, c.want)
			}
		})
	}
}

// @created-by T018
// @spec FR-012
func TestSearchQueryWithoutWordsIsEmptyList(t *testing.T) {
	e := newSearchEnv(t, 1)

	rec := e.get(t, "/search?q="+url.QueryEscape("(*"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"hits":[]`) {
		t.Errorf("body = %q, want \"hits\":[] and not null", rec.Body.String())
	}
	if ans := decodeJSON[apiproto.SearchAnswer](t, rec); len(ans.Hits) != 0 {
		t.Errorf("hits = %v, want none", ans.Hits)
	}
}

// @created-by T018
// @spec FR-024
func TestSearchBadInputIs400(t *testing.T) {
	e := newSearchEnv(t, 1)
	cases := []struct {
		name, query, field, secret string
	}{
		{"missing q", "limit=3", "q", ""},
		{"empty q", "q=", "q", ""},
		{"bad type", "q=sqlite&type=Bogus_Type_Value", "type", "Bogus_Type_Value"},
		{"bad from", "q=sqlite&from=2026-13-45", "from", "2026-13-45"},
		{"bad to", "q=sqlite&to=yesterday", "to", "yesterday"},
		{"bad limit", "q=sqlite&limit=many-cards", "limit", "many-cards"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantBadRequest(t, e.get(t, "/search?"+c.query), c.field, c.secret)
		})
	}
}

// @created-by T018
// @spec FR-024
func TestSearchQueryTooLongIs413(t *testing.T) {
	e := newSearchEnv(t, 1)
	long := strings.Repeat("a", 1001)

	rec := e.get(t, "/search?q="+long)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	if got := decodeError(t, rec).Code; got != apiproto.CodeTooLarge {
		t.Errorf("code = %q, want too_large", got)
	}
	if strings.Contains(rec.Body.String(), long) {
		t.Error("body echoes the query")
	}
	if ok := e.get(t, "/search?q="+strings.Repeat("a", 1000)); ok.Code != http.StatusOK {
		t.Errorf("a query of 1 000 characters = %d, want 200", ok.Code)
	}
}

// cardsEnv seeds total cards, one per hour, newest last, in the project "alpha"
// (even index) or "beta" (odd index).
func newCardsEnv(t *testing.T, total int) *readEnv {
	t.Helper()
	e := newReadEnv(t)
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for i := range total {
		slug, typ := "alpha", "note"
		if i%2 == 1 {
			slug, typ = "beta", "task"
		}
		c := plainCard(fmt.Sprintf("card %03d", i), "summary", base.Add(time.Duration(i)*time.Hour))
		c.Type = typ
		e.seed(t, c, store.Item{}, slug)
	}
	return e
}

// page sends GET /cards and decodes a 200 answer.
func (e *readEnv) page(t *testing.T, query string) apiproto.CardPage {
	t.Helper()
	rec := e.get(t, "/cards?"+query)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /cards?%s = %d, want 200 (body %q)", query, rec.Code, rec.Body.String())
	}
	return decodeJSON[apiproto.CardPage](t, rec)
}

// @created-by T018
// @spec FR-002
func TestCardsDefaultPageAndCursor(t *testing.T) {
	e := newCardsEnv(t, 25)

	first := e.page(t, "")

	if len(first.Cards) != 20 {
		t.Fatalf("first page = %d cards, want 20 (the default)", len(first.Cards))
	}
	if first.Cards[0].Title != "card 024" || first.Cards[19].Title != "card 005" {
		t.Errorf("first page runs %q .. %q, want newest first: card 024 .. card 005",
			first.Cards[0].Title, first.Cards[19].Title)
	}
	if first.NextCursor == "" {
		t.Fatal("next_cursor is empty on a page that is not the last")
	}

	last := e.page(t, "cursor="+url.QueryEscape(first.NextCursor))

	if len(last.Cards) != 5 || last.Cards[0].Title != "card 004" || last.Cards[4].Title != "card 000" {
		t.Errorf("last page = %v, want card 004 .. card 000", cardIDs(last.Cards))
	}
	if last.NextCursor != "" {
		t.Errorf("next_cursor = %q on the last page, want empty", last.NextCursor)
	}
	if !strings.Contains(e.get(t, "/cards?cursor="+url.QueryEscape(first.NextCursor)).Body.String(), `"next_cursor":""`) {
		t.Error("the last page does not carry \"next_cursor\":\"\"")
	}
}

// @created-by T018
// @spec FR-002
func TestCardsLimit(t *testing.T) {
	e := newCardsEnv(t, 105)

	t.Run("limit 500 is clamped to 100", func(t *testing.T) {
		p := e.page(t, "limit=500")
		if len(p.Cards) != 100 || p.NextCursor == "" {
			t.Fatalf("page = %d cards, cursor %q, want 100 cards and a cursor", len(p.Cards), p.NextCursor)
		}
	})
	t.Run("limit 3 gives 3", func(t *testing.T) {
		if got := len(e.page(t, "limit=3").Cards); got != 3 {
			t.Fatalf("cards = %d, want 3", got)
		}
	})
}

// @created-by T018
// @spec FR-002
func TestCardsFilters(t *testing.T) {
	e := newCardsEnv(t, 10)

	t.Run("project", func(t *testing.T) {
		p := e.page(t, "project=beta")
		if len(p.Cards) != 5 {
			t.Fatalf("cards = %d, want 5", len(p.Cards))
		}
		for _, c := range p.Cards {
			if c.Project != "beta" {
				t.Errorf("card %d has project %q, want beta", c.ID, c.Project)
			}
		}
	})
	t.Run("type", func(t *testing.T) {
		p := e.page(t, "type=task")
		if len(p.Cards) != 5 {
			t.Fatalf("cards = %d, want 5", len(p.Cards))
		}
		for _, c := range p.Cards {
			if c.Type != "task" {
				t.Errorf("card %d has type %q, want task", c.ID, c.Type)
			}
		}
	})
	t.Run("period", func(t *testing.T) {
		// All cards of the seed fall on 2026-10-01 UTC (hours 0..9); a later day is empty.
		if p := e.page(t, "from=2026-10-20&to=2026-10-25"); len(p.Cards) != 0 {
			t.Fatalf("cards = %v, want none", cardIDs(p.Cards))
		}
	})
}

// @created-by T018
// @spec FR-024
func TestCardsBadInputIs400(t *testing.T) {
	e := newCardsEnv(t, 3)
	cases := []struct {
		name, query, field, secret string
	}{
		{"cursor is not base64", "cursor=%21%21not-a-cursor%21%21", "cursor", "not-a-cursor"},
		// "bm90LWEtY3Vyc29y" is valid base64 of "not-a-cursor", but not "occurred_at|id".
		{"cursor has the wrong content", "cursor=bm90LWEtY3Vyc29y", "cursor", "bm90LWEtY3Vyc29y"},
		{"bad type", "type=Bogus_Type_Value", "type", "Bogus_Type_Value"},
		{"bad from", "from=2026-02-31", "from", "2026-02-31"},
		{"bad to", "to=tomorrow", "to", "tomorrow"},
		{"bad limit", "limit=many-cards", "limit", "many-cards"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantBadRequest(t, e.get(t, "/cards?"+c.query), c.field, c.secret)
		})
	}
}

// goldenCard seeds the card of testdata/card.golden.json as the first card of
// the store (id 1), with two entities, two related cards and a session source.
func goldenCard(t *testing.T, e *readEnv) int64 {
	t.Helper()
	main := e.seed(t, store.Card{
		Type: "decision", Title: "SQLite chosen over Postgres",
		Summary:  "One file, no server, FTS5 for search. Only the daemon writes.",
		Keywords: "sqlite, postgres, database",
		AtomsJSON: `[{"type":"decision","text":"Use SQLite with WAL; only the daemon writes."},` +
			`{"type":"command","text":"go test ./internal/store/..."},` +
			`{"type":"error","text":"database is locked"}]`,
		Importance: 3, Pinned: true, OccurredAt: decisionAt.Add(-2 * time.Hour),
	}, store.Item{
		ExternalID: "5f1c0000-session", Kind: "session", Title: "Pick a database",
		URL: "/home/user/.claude/projects/p/5f1c0000-session.jsonl",
	}, "acme-store")
	wal := e.seed(t, plainCard("WAL tuning", "summary of WAL tuning", time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)), store.Item{}, "")
	backup := e.seed(t, plainCard("Backup plan", "summary of Backup plan", time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)), store.Item{}, "")
	for _, name := range []string{"sqlite", "postgres"} {
		eid, err := e.st.UpsertEntity(t.Context(), store.Entity{Kind: "tech", Name: name})
		if err != nil {
			t.Fatalf("UpsertEntity: %v", err)
		}
		if err := e.st.LinkCardEntity(t.Context(), main.ID, eid); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	for _, l := range []store.CardLink{
		{SrcCardID: main.ID, DstCardID: wal.ID, Weight: 0.3},
		{SrcCardID: backup.ID, DstCardID: main.ID, Weight: 0.9},
	} {
		if err := e.st.UpsertCardLink(t.Context(), l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	return main.ID
}

// @created-by T018
// @spec FR-002
func TestCardByIDReturnsGoldenFullCard(t *testing.T) {
	e := newReadEnv(t)
	id := goldenCard(t, e)

	rec := e.get(t, fmt.Sprintf("/cards/%d", id))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q, want %q", ct, jsonContentType)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, bytes.TrimSpace(rec.Body.Bytes()), "", "  "); err != nil {
		t.Fatalf("body is not JSON: %v (body %q)", err, rec.Body.String())
	}
	pretty.WriteByte('\n')
	compareStatusGolden(t, "card.golden.json", pretty.Bytes())
}

// TestCardByIDCodexSource checks that the card view names the codex source of the item.
//
// @created-by T036
// @spec FR-024
func TestCardByIDCodexSource(t *testing.T) {
	e := newReadEnv(t)
	e.src = store.Source{Kind: "codex", Name: "codex", Enabled: true}
	c := e.seed(t, plainCard("Codex card", "summary of the codex card", time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)),
		store.Item{ExternalID: "codex-session-1", Kind: "session", Title: "Codex session"}, "")

	got := decodeJSON[apiproto.FullCard](t, e.get(t, fmt.Sprintf("/cards/%d", c.ID)))

	if got.Source.Name != "codex" || got.Source.RecordKind != "session" || got.Source.ExternalID != "codex-session-1" {
		t.Errorf("source = %+v, want name codex, kind session, id codex-session-1", got.Source)
	}
}

// @created-by T018
// @spec FR-002
func TestCardByIDErrors(t *testing.T) {
	e := newReadEnv(t)
	goldenCard(t, e)

	t.Run("unknown id is 404", func(t *testing.T) {
		rec := e.get(t, "/cards/4242")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		if got := decodeError(t, rec).Code; got != apiproto.CodeNotFound {
			t.Errorf("code = %q, want not_found", got)
		}
	})
	for _, id := range []string{"0", "-5", "abc", "1.5"} {
		t.Run("id "+id+" is 400", func(t *testing.T) {
			wantBadRequest(t, e.get(t, "/cards/"+id), "id", "")
		})
	}
}

// @created-by T018
// @spec FR-002
func TestGraphOfCard(t *testing.T) {
	e := newReadEnv(t)
	cards := []store.Card{
		plainCard("center", "s", decisionAt), plainCard("out", "s", decisionAt.Add(-time.Hour)),
		plainCard("in", "s", decisionAt.Add(-2*time.Hour)), plainCard("alone", "s", decisionAt.Add(-3*time.Hour)),
	}
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = e.seed(t, c, store.Item{}, "alpha").ID
	}
	center, out, in, alone := ids[0], ids[1], ids[2], ids[3]
	goID, err := e.st.UpsertEntity(t.Context(), store.Entity{Kind: "tech", Name: "Go"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	if err := e.st.LinkCardEntity(t.Context(), center, goID); err != nil {
		t.Fatalf("LinkCardEntity: %v", err)
	}
	for _, l := range []store.CardLink{
		{SrcCardID: center, DstCardID: out, Relation: "continues"},
		{SrcCardID: in, DstCardID: center, Relation: "fixes"},
	} {
		if err := e.st.UpsertCardLink(t.Context(), l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	cardNode := func(id int64) string { return fmt.Sprintf("card:%d", id) }

	t.Run("card, entity and linked cards", func(t *testing.T) {
		rec := e.get(t, fmt.Sprintf("/graph?card=%d", center))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
		}
		g := decodeJSON[apiproto.Graph](t, rec)

		nodes := map[string]apiproto.GraphNode{}
		for _, n := range g.Nodes {
			nodes[n.ID] = n
		}
		entityID := fmt.Sprintf("entity:%d", goID)
		wantIDs := []string{cardNode(center), cardNode(out), cardNode(in), entityID}
		if len(nodes) != len(g.Nodes) || len(nodes) != len(wantIDs) {
			t.Fatalf("nodes = %+v, want exactly %v", g.Nodes, wantIDs)
		}
		for _, id := range wantIDs {
			if _, ok := nodes[id]; !ok {
				t.Errorf("node %q is missing", id)
			}
		}
		if n := nodes[cardNode(center)]; n.Kind != apiproto.NodeCard || n.Label != "center" || n.Type != "note" {
			t.Errorf("center node = %+v, want kind card, label center, type note", n)
		}
		if n := nodes[entityID]; n.Kind != apiproto.NodeEntity || n.Label == "" || n.Type != "tech" {
			t.Errorf("entity node = %+v, want kind entity, a label and type tech", n)
		}

		// The direction of a link edge is not part of this check: each edge must
		// touch the center card and name the other end and the link kind.
		type edge struct{ other, kind string }
		var got []edge
		for _, ed := range g.Edges {
			switch {
			case ed.From == cardNode(center):
				got = append(got, edge{ed.To, ed.Kind})
			case ed.To == cardNode(center):
				got = append(got, edge{ed.From, ed.Kind})
			default:
				t.Errorf("edge %+v does not touch the center card", ed)
			}
		}
		want := []edge{{entityID, apiproto.EdgeMentions}, {cardNode(out), "continues"}, {cardNode(in), "fixes"}}
		cmp := func(a, b edge) int { return strings.Compare(a.other+a.kind, b.other+b.kind) }
		slices.SortFunc(got, cmp)
		slices.SortFunc(want, cmp)
		if !slices.Equal(got, want) {
			t.Errorf("edges = %+v, want %+v", got, want)
		}
	})
	t.Run("card without links has only itself", func(t *testing.T) {
		g := decodeJSON[apiproto.Graph](t, e.get(t, fmt.Sprintf("/graph?card=%d", alone)))
		if len(g.Nodes) != 1 || g.Nodes[0].ID != cardNode(alone) {
			t.Errorf("nodes = %+v, want only %s", g.Nodes, cardNode(alone))
		}
		if len(g.Edges) != 0 {
			t.Errorf("edges = %+v, want none", g.Edges)
		}
	})
	t.Run("unknown card is 404", func(t *testing.T) {
		rec := e.get(t, "/graph?card=4242")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		if got := decodeError(t, rec).Code; got != apiproto.CodeNotFound {
			t.Errorf("code = %q, want not_found", got)
		}
	})
	for _, q := range []string{"", "card=0", "card=abc", "card=-1"} {
		t.Run("bad query "+q, func(t *testing.T) {
			wantBadRequest(t, e.get(t, "/graph?"+q), "card", "")
		})
	}
}

// TestMarkdownFieldsInSearchAndCard checks that a hit of GET /search and the answer of
// GET /cards/{id} carry source, path, section and stale_since of a markdown card whose file is
// gone, and that a plain card has none of them.
//
// @created-by T031
// @spec FR-014, FR-016
func TestMarkdownFieldsInSearchAndCard(t *testing.T) {
	e := newReadEnv(t)
	ctx := t.Context()
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	srcID, err := e.st.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "markdown:notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	res, err := e.st.ApplyDocUpdate(ctx, store.DocUpdate{
		SourceID: srcID, ExternalID: "md:api-1", Path: "adr/0003.md", Title: "ADR 3",
		MetaJSON: `{"frontmatter":{"title":"ADR 3","tags":["db"]}}`, OccurredAt: now, File: store.SourceFile{Path: "adr/0003.md"},
		Parts: []store.DocPart{{Text: "Use SQLite FTS5 for search.", Heading: "Decision", Part: 1, Parts: 1}},
	})
	if err != nil {
		t.Fatalf("ApplyDocUpdate: %v", err)
	}
	batch, err := e.st.NextBatch(ctx, now, func(segs []store.Segment) []store.Segment { return segs })
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	batchID := batch.ID
	mdID, err := e.st.CreateCard(ctx, store.Card{
		ItemID: res.ItemID, SegmentID: &batch.Segments[0].ID, BatchID: &batchID, Seq: 1,
		Namespace: "personal", Type: "decision", Title: "mdapiword markdown decision",
		Summary: "mdapiword stored in a file", AtomsJSON: "[]", Importance: 2, OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("create markdown card: %v", err)
	}
	staleAt := time.Date(2026, 11, 22, 8, 30, 0, 0, time.UTC)
	if _, err := e.st.MarkDocsStale(ctx, srcID, []string{"adr/0003.md"}, staleAt); err != nil {
		t.Fatalf("MarkDocsStale: %v", err)
	}
	plain := e.seed(t, plainCard("mdapiword plain note", "mdapiword in a session", now), store.Item{}, "")

	hits := map[int64]apiproto.SearchHit{}
	for _, h := range e.search(t, "q=mdapiword").Hits {
		hits[h.ID] = h
	}
	md, pl := hits[mdID], hits[plain.ID]
	if md.Path != "adr/0003.md" || md.Section != "Decision" || md.Source != "markdown:notes" || md.StaleSince != "2026-11-22T08:30:00Z" {
		t.Errorf("markdown hit = path %q, section %q, source %q, stale_since %q", md.Path, md.Section, md.Source, md.StaleSince)
	}
	if pl.Path != "" || pl.Section != "" || pl.Source != "" || pl.StaleSince != "" {
		t.Errorf("plain hit = %+v, want no markdown fields", pl)
	}

	rec := e.get(t, fmt.Sprintf("/cards/%d", mdID))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /cards/%d = %d", mdID, rec.Code)
	}
	card := decodeJSON[apiproto.FullCard](t, rec)
	if card.Path != "adr/0003.md" || card.Section != "Decision" || card.Source.Name != "markdown:notes" || card.StaleSince != "2026-11-22T08:30:00Z" {
		t.Errorf("markdown card = path %q, section %q, source %q, stale_since %q", card.Path, card.Section, card.Source.Name, card.StaleSince)
	}
	// T038: the frontmatter object is part of the card; a plain card has none.
	if want := map[string]any{"title": "ADR 3", "tags": []any{"db"}}; !reflect.DeepEqual(card.Frontmatter, want) {
		t.Errorf("markdown card frontmatter = %#v, want %#v", card.Frontmatter, want)
	}
	plainCardView := decodeJSON[apiproto.FullCard](t, e.get(t, fmt.Sprintf("/cards/%d", plain.ID)))
	if plainCardView.Frontmatter != nil {
		t.Errorf("plain card frontmatter = %v, want none", plainCardView.Frontmatter)
	}
}
