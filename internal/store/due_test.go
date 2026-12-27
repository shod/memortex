package store

import (
	"sort"
	"testing"
	"time"
)

// dueByPath indexes notes by Path and fails the test on a duplicate.
func dueByPath(t *testing.T, notes []DueNote) map[string]DueNote {
	t.Helper()
	m := make(map[string]DueNote, len(notes))
	for _, n := range notes {
		if _, dup := m[n.Path]; dup {
			t.Fatalf("duplicate path %q in result", n.Path)
		}
		m[n.Path] = n
	}
	return m
}

func duePaths(notes []DueNote) []string {
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		out = append(out, n.Path)
	}
	sort.Strings(out)
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestDueNotesFilter checks which items DueNotes returns and which it never returns.
//
// @created-by T005
func TestDueNotesFilter(t *testing.T) {
	s := openProjectsStore(t)
	at := collectorBase
	fm := map[string]any{"due": "2026-12-01"}
	seedDueNotes(t, s, []dueSeed{
		{Path: "notes/active.md", Title: "Active", Frontmatter: fm, OccurredAt: at},
		{Path: "notes/stale.md", Title: "Stale", Frontmatter: fm, OccurredAt: at, Stale: true},
		{Path: "off/disabled.md", Title: "Disabled", Frontmatter: fm, OccurredAt: at, Disabled: true},
		{Path: "notes/plain.md", Title: "Plain", OccurredAt: at},
	})

	got, err := s.DueNotes(t.Context(), "all")
	if err != nil {
		t.Fatalf("DueNotes: %v", err)
	}
	want := []string{"notes/active.md"}
	if paths := duePaths(got); !equalStrings(paths, want) {
		t.Fatalf("paths = %v, want %v (no session, stale, disabled or frontmatter-less note)", paths, want)
	}
}

// TestDueNotesFields checks the mapping of every DueNote field.
//
// @created-by T005
func TestDueNotesFields(t *testing.T) {
	s := openProjectsStore(t)
	at := collectorBase.Add(36 * time.Hour)
	ids := seedDueNotes(t, s, []dueSeed{
		{
			Path: "notes/a.md", Title: "Note A", Scope: "team", OccurredAt: at, Cards: 2,
			Frontmatter: map[string]any{"owner": "Anna", "due": "2026-12-01"},
		},
		{Path: "notes/b.md", Title: "Note B", Frontmatter: map[string]any{"owner": "Bob"}, OccurredAt: at},
	})

	got, err := s.DueNotes(t.Context(), "all")
	if err != nil {
		t.Fatalf("DueNotes: %v", err)
	}
	byPath := dueByPath(t, got)
	if len(byPath) != 2 {
		t.Fatalf("got %d notes, want 2: %v", len(byPath), duePaths(got))
	}

	a := byPath["notes/a.md"]
	if a.ItemID != ids["notes/a.md"] || a.Title != "Note A" || a.Source != dueEnabledSource || a.Scope != "team" {
		t.Errorf("note a = %+v", a)
	}
	if !a.ChangedAt.Equal(at) || a.ChangedAt.Location() != time.UTC {
		t.Errorf("ChangedAt = %v (%v), want %v in UTC", a.ChangedAt, a.ChangedAt.Location(), at)
	}
	if a.Frontmatter["owner"] != "Anna" || a.Frontmatter["due"] != "2026-12-01" {
		t.Errorf("Frontmatter = %v", a.Frontmatter)
	}

	var minCard int64
	if err := s.db.QueryRowContext(t.Context(), `SELECT MIN(id) FROM cards WHERE item_id = ?`, ids["notes/a.md"]).Scan(&minCard); err != nil {
		t.Fatalf("read min card id: %v", err)
	}
	if a.CardID == 0 || a.CardID != minCard {
		t.Errorf("CardID = %d, want MIN(cards.id) = %d", a.CardID, minCard)
	}

	b := byPath["notes/b.md"]
	if b.CardID != 0 || b.Scope != "personal" {
		t.Errorf("note b: CardID = %d, Scope = %q, want 0 and personal", b.CardID, b.Scope)
	}
}

// TestDueNotesScope checks the scope filter and the error for an unknown scope.
//
// @created-by T005
func TestDueNotesScope(t *testing.T) {
	s := openProjectsStore(t)
	at := collectorBase
	fm := map[string]any{"owner": "Anna"}
	seedDueNotes(t, s, []dueSeed{
		{Path: "notes/team.md", Title: "Team", Frontmatter: fm, OccurredAt: at, Scope: "team"},
		{Path: "notes/personal.md", Title: "Personal", Frontmatter: fm, OccurredAt: at, Scope: "personal"},
	})

	cases := []struct {
		scope string
		want  []string
	}{
		{"team", []string{"notes/team.md"}},
		{"personal", []string{"notes/personal.md"}},
		{"all", []string{"notes/personal.md", "notes/team.md"}},
	}
	for _, c := range cases {
		t.Run(c.scope, func(t *testing.T) {
			got, err := s.DueNotes(t.Context(), c.scope)
			if err != nil {
				t.Fatalf("DueNotes(%q): %v", c.scope, err)
			}
			if paths := duePaths(got); !equalStrings(paths, c.want) {
				t.Errorf("DueNotes(%q) paths = %v, want %v", c.scope, paths, c.want)
			}
		})
	}

	for _, bad := range []string{"", "everyone", "TEAM"} {
		t.Run("invalid_"+bad, func(t *testing.T) {
			if _, err := s.DueNotes(t.Context(), bad); err == nil {
				t.Errorf("DueNotes(%q) returned no error, want an error", bad)
			}
		})
	}
}

// TestDueNotesBrokenMeta checks that a row with a broken meta_json is skipped, not fatal.
//
// @created-by T005
func TestDueNotesBrokenMeta(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	fm := map[string]any{"owner": "Anna"}
	ids := seedDueNotes(t, s, []dueSeed{
		{Path: "notes/good.md", Title: "Good", Frontmatter: fm, OccurredAt: collectorBase},
		{Path: "notes/broken.md", Title: "Broken", Frontmatter: fm, OccurredAt: collectorBase},
	})
	if err := execSQL(ctx, s, `UPDATE items SET meta_json = ? WHERE id = ?`, `{"frontmatter": [oops`, ids["notes/broken.md"]); err != nil {
		t.Fatalf("break meta_json: %v", err)
	}

	got, err := s.DueNotes(ctx, "all")
	if err != nil {
		t.Fatalf("DueNotes must not fail on one broken row: %v", err)
	}
	want := []string{"notes/good.md"}
	if paths := duePaths(got); !equalStrings(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}
