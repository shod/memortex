package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Names of the sources that seedDueNotes creates.
const (
	dueEnabledSource  = "due-notes"
	dueDisabledSource = "due-notes-off"
	dueSessionSource  = "due-cc"
	// dueSessionPath is the key of the session item in the map that seedDueNotes returns.
	dueSessionPath = "session:due-fixture"
)

// dueSeed describes one markdown note for seedDueNotes.
//
// @created-by T002
type dueSeed struct {
	Path  string
	Title string
	// Frontmatter is stored as {"frontmatter": {...}} in items.meta_json. A nil map stores "{}".
	Frontmatter map[string]any
	OccurredAt  time.Time
	// Scope is "personal" or "team". An empty value keeps the default "personal".
	Scope string
	// Disabled puts the note into the disabled markdown source.
	Disabled bool
	// Stale marks the item stale with MarkDocsStale.
	Stale bool
	// Cards is the number of cards to insert for the item (0, 1 or 2).
	Cards int
}

// seedDueNotes creates an enabled markdown source, a disabled one (only when a note asks for
// it) and the notes in them through ApplyDocUpdate. It marks the stale notes, inserts the
// requested cards and sets the scope. It also adds one kind = 'session' item of a claude_code
// source, which a due query must never return. It returns the item ids by path; the session
// item is under dueSessionPath.
//
// @created-by T002
func seedDueNotes(t *testing.T, s *Store, notes []dueSeed) map[string]int64 {
	t.Helper()
	ctx := t.Context()
	srcIDs := map[bool]int64{}
	sourceFor := func(disabled bool) int64 {
		if id, ok := srcIDs[disabled]; ok {
			return id
		}
		name := dueEnabledSource
		if disabled {
			name = dueDisabledSource
		}
		id, err := s.UpsertSource(ctx, Source{Kind: "markdown", Name: name, Enabled: !disabled})
		if err != nil {
			t.Fatalf("UpsertSource %s: %v", name, err)
		}
		srcIDs[disabled] = id
		return id
	}

	ids := make(map[string]int64, len(notes)+1)
	for _, n := range notes {
		if n.Cards < 0 || n.Cards > 2 {
			t.Fatalf("dueSeed %q: Cards must be 0, 1 or 2, got %d", n.Path, n.Cards)
		}
		if _, dup := ids[n.Path]; dup {
			t.Fatalf("dueSeed: duplicate path %q", n.Path)
		}
		srcID := sourceFor(n.Disabled)
		meta := "{}"
		if n.Frontmatter != nil {
			b, err := json.Marshal(map[string]any{"frontmatter": n.Frontmatter})
			if err != nil {
				t.Fatalf("encode frontmatter of %q: %v", n.Path, err)
			}
			meta = string(b)
		}
		res := applyDoc(ctx, t, s, DocUpdate{
			SourceID: srcID, Path: n.Path, Title: n.Title, MetaJSON: meta, OccurredAt: n.OccurredAt,
			File: SourceFile{
				SourceID: srcID, Path: n.Path, SizeBytes: 64, State: "active",
				FileHash: "sha256:" + sha256Hex(n.Path),
			},
			Parts: docParts("Body of " + n.Path),
		})
		ids[n.Path] = res.ItemID

		if n.Scope != "" {
			if err := execSQL(ctx, s, `UPDATE items SET scope = ? WHERE id = ?`, n.Scope, res.ItemID); err != nil {
				t.Fatalf("set scope of %q: %v", n.Path, err)
			}
		}
		if n.Stale {
			marked, err := s.MarkDocsStale(ctx, srcID, []string{n.Path}, n.OccurredAt.Add(time.Hour))
			if err != nil {
				t.Fatalf("MarkDocsStale %q: %v", n.Path, err)
			}
			if marked != 1 {
				t.Fatalf("MarkDocsStale %q: marked %d items, want 1", n.Path, marked)
			}
		}
		for i := 1; i <= n.Cards; i++ {
			word := fmt.Sprintf("%s-%d", strings.NewReplacer("/", "-", ".", "-").Replace(n.Path), i)
			cardID, err := s.CreateCard(ctx, Card{
				ItemID: res.ItemID, Seq: i, Type: "note", Title: "Card " + word,
				Summary: "Summary of " + word + " in two sentences.", Importance: 2, OccurredAt: n.OccurredAt,
			})
			if err != nil {
				t.Fatalf("CreateCard %s: %v", word, err)
			}
			if n.Scope != "" {
				if err := execSQL(ctx, s, `UPDATE cards SET scope = ? WHERE id = ?`, n.Scope, cardID); err != nil {
					t.Fatalf("set scope of card %s: %v", word, err)
				}
			}
		}
	}

	ccID, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: dueSessionSource, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", dueSessionSource, err)
	}
	sessionID, err := s.CreateItem(ctx, Item{
		SourceID: ccID, ExternalID: "due-session-1", Kind: "session", Title: "Session with a due-like title",
		MetaJSON: `{"frontmatter":{"due":"2026-11-01"}}`, OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem session: %v", err)
	}
	ids[dueSessionPath] = sessionID
	return ids
}

// TestSeedDueNotes checks that the fixture stores what the caller asked for.
//
// @created-by T002
func TestSeedDueNotes(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	at := collectorBase
	ids := seedDueNotes(t, s, []dueSeed{
		{Path: "notes/a.md", Title: "A", Frontmatter: map[string]any{"due": "2026-12-01"}, OccurredAt: at, Cards: 2},
		{Path: "notes/b.md", Title: "B", OccurredAt: at, Scope: "team", Stale: true, Cards: 1},
		{Path: "off/c.md", Title: "C", OccurredAt: at, Disabled: true},
	})
	if len(ids) != 4 {
		t.Fatalf("got %d ids, want 4 (three notes and one session): %v", len(ids), ids)
	}

	type row struct {
		kind, scope, meta string
		stale             bool
		enabled           bool
		cards             int
	}
	read := func(id int64) row {
		var r row
		var stale *string
		err := s.db.QueryRowContext(ctx,
			`SELECT i.kind, i.scope, i.meta_json, i.stale_at, src.enabled,
			        (SELECT COUNT(*) FROM cards c WHERE c.item_id = i.id)
			 FROM items i JOIN sources src ON src.id = i.source_id WHERE i.id = ?`, id).
			Scan(&r.kind, &r.scope, &r.meta, &stale, &r.enabled, &r.cards)
		if err != nil {
			t.Fatalf("read item %d: %v", id, err)
		}
		r.stale = stale != nil
		return r
	}

	a, b, c, sess := read(ids["notes/a.md"]), read(ids["notes/b.md"]), read(ids["off/c.md"]), read(ids[dueSessionPath])
	if a.kind != "file" || a.scope != "personal" || a.stale || !a.enabled || a.cards != 2 {
		t.Errorf("note a = %+v", a)
	}
	var fm struct {
		Frontmatter map[string]any `json:"frontmatter"`
	}
	if err := json.Unmarshal([]byte(a.meta), &fm); err != nil || fm.Frontmatter["due"] != "2026-12-01" {
		t.Errorf("note a meta_json = %q (err %v)", a.meta, err)
	}
	if b.scope != "team" || !b.stale || b.cards != 1 {
		t.Errorf("note b = %+v", b)
	}
	if c.enabled || c.cards != 0 {
		t.Errorf("note c = %+v", c)
	}
	if sess.kind != "session" {
		t.Errorf("session item kind = %q, want session", sess.kind)
	}
}
