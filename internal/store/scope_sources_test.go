package store

import (
	"reflect"
	"testing"
)

// srcStamp is the checked_at of every source seeded by seedPurgeWorld.
const srcStamp = "2026-11-01T10:00:00Z"

// Sources of seedPurgeWorld, inside the scope "all":
//
//	github.com/acme/a  repo   team      items 1,6   cards 1,7
//	github.com/acme/b  repo   personal  items 2,3   cards 2,3,4
//	/w/c               repo   personal  item 4      card 5     (no origin: the root is the name)
//	docs               folder personal  item 5      card 6     (name = last element of /docs)
var (
	srcA    = SourceRow{Kind: "repo", Name: "github.com/acme/a", Scope: "team", Rule: "pattern github.com/acme/*", Items: 2, Cards: 2, CheckedAt: srcStamp}
	srcB    = SourceRow{Kind: "repo", Name: "github.com/acme/b", Scope: "personal", Rule: "no match", Items: 2, Cards: 3, CheckedAt: srcStamp}
	srcC    = SourceRow{Kind: "repo", Name: "/w/c", Scope: "personal", Rule: "no match", Items: 1, Cards: 1, CheckedAt: srcStamp}
	srcDocs = SourceRow{Kind: "folder", Name: "docs", Scope: "personal", Rule: "no match", Items: 1, Cards: 1, CheckedAt: srcStamp}
)

// openSourcesStore opens a scope store with the purge world.
//
// @created-by T034
func openSourcesStore(t *testing.T) *Store {
	t.Helper()
	s := openScopeStore(t)
	seedPurgeWorld(t.Context(), t, s)
	return s
}

// TestListSourcesByScope checks that each scope lists only its own sources, with counts
// inside the scope, team first and then by name, and that total counts the same sources.
//
// @created-by T034
// @spec FR-028
func TestListSourcesByScope(t *testing.T) {
	s := openSourcesStore(t)
	cases := []struct {
		scope string
		want  []SourceRow
	}{
		{"all", []SourceRow{srcA, srcC, srcDocs, srcB}},
		{"team", []SourceRow{srcA}},
		{"personal", []SourceRow{srcC, srcDocs, srcB}},
	}
	for _, c := range cases {
		t.Run(c.scope, func(t *testing.T) {
			got, err := s.ListScopeSources(t.Context(), c.scope, "", 50)
			if err != nil {
				t.Fatalf("ListScopeSources: %v", err)
			}
			if !reflect.DeepEqual(got.Sources, c.want) {
				t.Errorf("sources = %+v, want %+v", got.Sources, c.want)
			}
			if got.Total != len(c.want) {
				t.Errorf("total = %d, want %d", got.Total, len(c.want))
			}
		})
	}
}

// TestListSourcesKindFilter checks the kind filter and that total follows it.
//
// @created-by T034
// @spec FR-028
func TestListSourcesKindFilter(t *testing.T) {
	s := openSourcesStore(t)
	cases := []struct {
		kind string
		want []SourceRow
	}{
		{"repo", []SourceRow{srcA, srcC, srcB}},
		{"folder", []SourceRow{srcDocs}},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			got, err := s.ListScopeSources(t.Context(), "all", c.kind, 50)
			if err != nil {
				t.Fatalf("ListScopeSources: %v", err)
			}
			if !reflect.DeepEqual(got.Sources, c.want) {
				t.Errorf("sources = %+v, want %+v", got.Sources, c.want)
			}
			if got.Total != len(c.want) {
				t.Errorf("total = %d, want %d", got.Total, len(c.want))
			}
		})
	}
}

// TestListSourcesLimitKeepsTotal checks that the limit cuts the rows but not the total, and
// that the team source stays first.
//
// @created-by T034
// @spec FR-029
func TestListSourcesLimitKeepsTotal(t *testing.T) {
	s := openSourcesStore(t)
	got, err := s.ListScopeSources(t.Context(), "all", "", 2)
	if err != nil {
		t.Fatalf("ListScopeSources: %v", err)
	}
	if want := []SourceRow{srcA, srcC}; !reflect.DeepEqual(got.Sources, want) {
		t.Errorf("sources = %+v, want %+v", got.Sources, want)
	}
	if got.Total != 4 {
		t.Errorf("total = %d, want 4", got.Total)
	}
}

// TestListSourcesCountsOnlyItemsInScope checks that a team source with a personal item
// (an inconsistent row) does not count that item or its card in the team scope.
//
// @created-by T034
// @spec FR-028
func TestListSourcesCountsOnlyItemsInScope(t *testing.T) {
	s := openSourcesStore(t)
	ctx := t.Context()
	if err := execSQL(ctx, s, `UPDATE items SET scope = 'personal' WHERE id = 6`); err != nil {
		t.Fatalf("set item scope: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE cards SET scope = 'personal' WHERE id = 7`); err != nil {
		t.Fatalf("set card scope: %v", err)
	}
	got, err := s.ListScopeSources(ctx, "team", "", 50)
	if err != nil {
		t.Fatalf("ListScopeSources: %v", err)
	}
	want := srcA
	want.Items, want.Cards = 1, 1
	if !reflect.DeepEqual(got.Sources, []SourceRow{want}) {
		t.Errorf("sources = %+v, want [%+v]", got.Sources, want)
	}
}

// TestListSourcesEmptyStore checks an empty list and a zero total.
//
// @created-by T034
// @spec FR-028
func TestListSourcesEmptyStore(t *testing.T) {
	s := openScopeStore(t)
	got, err := s.ListScopeSources(t.Context(), "all", "", 50)
	if err != nil {
		t.Fatalf("ListScopeSources: %v", err)
	}
	if len(got.Sources) != 0 || got.Total != 0 {
		t.Errorf("got %+v, want no sources and total 0", got)
	}
}

// TestExplainSourceIndexed checks the stored facts of a repository found by root, by origin,
// of a repository without origin and of a folder.
//
// @created-by T034
// @spec FR-027
func TestExplainSourceIndexed(t *testing.T) {
	s := openSourcesStore(t)
	cases := []struct {
		name         string
		root, origin string
		want         SourceExplain
	}{
		{"repo by root", "/w/a", "", SourceExplain{
			Indexed: true, Kind: "repo", Scope: "team", Origin: "github.com/acme/a",
			Reason: "pattern github.com/acme/*", CheckedAt: srcStamp,
		}},
		{"repo by origin", "", "github.com/acme/b", SourceExplain{
			Indexed: true, Kind: "repo", Scope: "personal", Origin: "github.com/acme/b",
			Reason: "no match", CheckedAt: srcStamp,
		}},
		{"repo without origin", "/w/c", "", SourceExplain{
			Indexed: true, Kind: "repo", Scope: "personal", Reason: "no match", CheckedAt: srcStamp,
		}},
		{"folder by root", "/docs", "", SourceExplain{
			Indexed: true, Kind: "folder", Scope: "personal", Reason: "no match", CheckedAt: srcStamp,
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.ExplainScopeSource(t.Context(), c.root, c.origin)
			if err != nil {
				t.Fatalf("ExplainScopeSource: %v", err)
			}
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestExplainSourceNotIndexed checks that an unknown root, an unknown origin and an empty
// input give Indexed = false and no other field.
//
// @created-by T034
// @spec FR-027
func TestExplainSourceNotIndexed(t *testing.T) {
	s := openSourcesStore(t)
	cases := []struct{ name, root, origin string }{
		{"unknown root", "/w/none", ""},
		{"unknown origin", "", "github.com/acme/none"},
		{"empty input", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.ExplainScopeSource(t.Context(), c.root, c.origin)
			if err != nil {
				t.Fatalf("ExplainScopeSource: %v", err)
			}
			if got != (SourceExplain{}) {
				t.Errorf("got %+v, want the zero value (indexed = false)", got)
			}
		})
	}
}

// TestCardSources checks the sources of a card inside the scope. Card 4 is on item 3, whose
// item_repos rows add the team repository 1 to its repository 2.
//
// @created-by T034
// @spec FR-027
func TestCardSources(t *testing.T) {
	s := openSourcesStore(t)
	ctx := t.Context()
	if err := execSQL(ctx, s, `INSERT INTO item_repos(item_id, repo_id) VALUES (3, 2), (3, 1)`); err != nil {
		t.Fatalf("seed item_repos: %v", err)
	}
	cases := []struct {
		name   string
		cardID int64
		scope  string
		want   []string // source names, in order
	}{
		{"card of two repos, all", 4, "all", []string{"github.com/acme/a", "github.com/acme/b"}},
		{"card of two repos, team", 4, "team", []string{"github.com/acme/a"}},
		{"card of two repos, personal", 4, "personal", []string{"github.com/acme/b"}},
		{"card of a folder", 6, "all", []string{"docs"}},
		{"card of a repo without origin", 5, "personal", []string{"/w/c"}},
		{"team source seen from personal", 1, "personal", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.CardScopeSources(ctx, c.cardID, c.scope)
			if err != nil {
				t.Fatalf("CardScopeSources: %v", err)
			}
			var names []string
			for _, r := range got {
				names = append(names, r.Name)
			}
			if !reflect.DeepEqual(names, c.want) {
				t.Errorf("names = %v, want %v", names, c.want)
			}
		})
	}
}

// TestCardSourcesRow checks the full row of a card source and that a missing card has none.
//
// @created-by T034
// @spec FR-027
func TestCardSourcesRow(t *testing.T) {
	s := openSourcesStore(t)
	got, err := s.CardScopeSources(t.Context(), 1, "team")
	if err != nil {
		t.Fatalf("CardScopeSources: %v", err)
	}
	if want := []SourceRow{srcA}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	none, err := s.CardScopeSources(t.Context(), 999, "all")
	if err != nil {
		t.Fatalf("CardScopeSources of a missing card: %v", err)
	}
	if len(none) != 0 {
		t.Errorf("missing card gave %+v, want no sources", none)
	}
}
