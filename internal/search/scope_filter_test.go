package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T017
// @spec FR-023, FR-024, FR-026

// scopeCards is the number of cards per scope in the scope fixture. It is above the answer size
// (8), so a filter applied after the limit would return fewer than 8 team cards.
const scopeCards = 10

// scopeFixture builds a store where personal cards rank above team cards for the query
// "scopeword" (more matches, shorter text, newer), plus one team card in the "work" namespace.
// Cards get their scope with direct SQL after they are stored. Keys: p-NN personal, t-NN team,
// w-team team in namespace work.
func scopeFixture(t *testing.T) (*Searcher, map[string]int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	var fcs []fixtureCard
	var cards []store.Card
	var slugs []string
	add := func(key, ns, title, summary string, occurred time.Time) {
		fcs = append(fcs, fixtureCard{Key: key})
		cards = append(cards, store.Card{
			Namespace: ns, Type: "note", Title: title, Summary: summary,
			AtomsJSON: "[]", Importance: 2, OccurredAt: occurred,
			Model: "test-model", PromptVersion: 1,
		})
		slugs = append(slugs, "")
	}
	for i := range scopeCards {
		add(fmt.Sprintf("p-%02d", i), "personal", "scopeword scopeword scopeword",
			"scopeword scopeword", filterNow.Add(-time.Duration(i)*time.Hour))
		add(fmt.Sprintf("t-%02d", i), "personal", "scopeword note",
			"a long unrelated description of a team card with many other words around it",
			filterNow.Add(-time.Duration(100+i)*24*time.Hour))
	}
	add("w-team", "work", "scopeword scopeword", "scopeword", filterNow.Add(-time.Hour))
	ids := seed(t, s, fcs, cards, slugs)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	for key, id := range ids {
		if !strings.HasPrefix(key, "t-") && key != "w-team" {
			continue
		}
		if _, err := db.ExecContext(context.Background(), `UPDATE cards SET scope = 'team' WHERE id = ?`, id); err != nil {
			t.Fatalf("set scope of %s: %v", key, err)
		}
	}
	return New(s, WithClock(func() time.Time { return filterNow })), ids
}

func scopeKeys(ids map[string]int64, res []Result) []string {
	byID := make(map[int64]string, len(ids))
	for k, id := range ids {
		byID[id] = k
	}
	out := make([]string, 0, len(res))
	for _, r := range res {
		out = append(out, byID[r.CardID])
	}
	return out
}

// checkPrefixes fails when a result key does not start with the wanted prefix.
func checkPrefixes(t *testing.T, ids map[string]int64, res []Result, prefix string) {
	t.Helper()
	for _, k := range scopeKeys(ids, res) {
		if !strings.HasPrefix(k, prefix) {
			t.Errorf("result %q, want only keys with prefix %q", k, prefix)
		}
	}
}

func TestScopeFilterTeam(t *testing.T) {
	s, ids := scopeFixture(t)
	res := search(t, s, Query{Text: "scopeword", Scope: "team", Limit: 50})
	if len(res) != scopeCards {
		t.Fatalf("team results = %d (%v), want %d", len(res), scopeKeys(ids, res), scopeCards)
	}
	checkPrefixes(t, ids, res, "t-")
}

func TestScopeFilterPersonal(t *testing.T) {
	s, ids := scopeFixture(t)
	res := search(t, s, Query{Text: "scopeword", Scope: "personal", Limit: 50})
	if len(res) != scopeCards {
		t.Fatalf("personal results = %d (%v), want %d", len(res), scopeKeys(ids, res), scopeCards)
	}
	checkPrefixes(t, ids, res, "p-")
}

// Empty and "all" mean no scope filter: both scopes are returned.
func TestScopeFilterAll(t *testing.T) {
	for _, scope := range []string{"", "all"} {
		t.Run("scope="+scope, func(t *testing.T) {
			s, ids := scopeFixture(t)
			res := search(t, s, Query{Text: "scopeword", Scope: scope, Limit: 50})
			if len(res) != 2*scopeCards {
				t.Fatalf("results = %d (%v), want %d", len(res), scopeKeys(ids, res), 2*scopeCards)
			}
			var personal, team int
			for _, k := range scopeKeys(ids, res) {
				switch k[:2] {
				case "p-":
					personal++
				case "t-":
					team++
				}
			}
			if personal != scopeCards || team != scopeCards {
				t.Errorf("personal = %d, team = %d, want %d each", personal, team, scopeCards)
			}
		})
	}
}

// The namespace filter still applies, and its default stays "personal".
func TestScopeFilterKeepsNamespace(t *testing.T) {
	s, ids := scopeFixture(t)

	def := search(t, s, Query{Text: "scopeword", Scope: "team", Limit: 50})
	if _, ok := keysOf(ids, def)["w-team"]; ok {
		t.Errorf("default namespace returned the work card: %v", scopeKeys(ids, def))
	}

	work := search(t, s, Query{Text: "scopeword", Namespace: "work", Scope: "team", Limit: 50})
	assertKeys(t, ids, work, "w-team")

	none := search(t, s, Query{Text: "scopeword", Namespace: "work", Scope: "personal", Limit: 50})
	assertKeys(t, ids, none)
}

// The scope filter runs before the limit: personal cards rank higher, but limit 8 still returns
// 8 team cards.
func TestScopeFilterBeforeLimit(t *testing.T) {
	s, ids := scopeFixture(t)
	res := search(t, s, Query{Text: "scopeword", Scope: "team", Limit: 8})
	if len(res) != 8 {
		t.Fatalf("results = %d (%v), want 8 team cards", len(res), scopeKeys(ids, res))
	}
	checkPrefixes(t, ids, res, "t-")

	// Control: without the filter the top 8 are personal cards, so the test is not trivial.
	top := search(t, s, Query{Text: "scopeword", Limit: 8})
	checkPrefixes(t, ids, top, "p-")
}

// An unknown scope is an error that CLI code can detect with errors.Is.
//
// @created-by T021
// @spec FR-023
func TestScopeFilterInvalid(t *testing.T) {
	s, _ := scopeFixture(t)
	for _, scope := range []string{"Team", "teams", "private", " "} {
		_, err := s.Search(t.Context(), Query{Text: "scopeword", Scope: scope})
		if !errors.Is(err, ErrInvalidScope) {
			t.Errorf("Search(scope=%q) error = %v, want ErrInvalidScope", scope, err)
		}
	}
}

// @created-by T021
// @spec FR-023
func TestValidScope(t *testing.T) {
	for scope, want := range map[string]bool{
		"": true, "all": true, "personal": true, "team": true, "Team": false, "x": false,
	} {
		if got := ValidScope(scope); got != want {
			t.Errorf("ValidScope(%q) = %v, want %v", scope, got, want)
		}
	}
}
