package exthost

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// scopeCardsHost builds a host with one module that has a derived kind, and a store with one
// personal and one team card. It returns the host, the store and the ids of both cards.
func scopeCardsHost(t *testing.T) (h *Host, st *store.Store, personal, team int64) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite,
		store.WithInstance("inst-1", func() string { return fmt.Sprintf("uid-%d", uidSeq.Add(1)) }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h, err = build([]ext.Module{mod("sc", func(r *ext.Registry) {
		r.DerivedKind(ext.DerivedKind{SourceKind: "ksc", SourceName: "ssc", CardType: "tsc"})
	})}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if err := st.RegisterDerivedKinds(h.DerivedKinds()); err != nil {
		t.Fatalf("RegisterDerivedKinds: %v", err)
	}
	d, ok := h.Daemon("sc", DaemonDeps{Store: st})
	if !ok {
		t.Fatal("no daemon")
	}
	ids := map[string]int64{}
	err = d.Write(t.Context(), func(tx ext.Tx) error {
		for _, scope := range []string{"personal", "team"} {
			got, err := tx.UpsertDerivedCard(t.Context(), ext.DerivedCard{
				Kind: "ksc", ExternalID: scope, Title: scope + " card", Summary: "summary", OccurredAt: time.Now(), Scope: scope,
			})
			if err != nil {
				return err
			}
			ids[scope] = got.CardID
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return h, st, ids["personal"], ids["team"]
}

// cardIDs returns the ids of cards.
func cardIDs(cards []ext.Card) []int64 {
	var out []int64
	for _, c := range cards {
		out = append(out, c.ID)
	}
	slices.Sort(out)
	return out
}

// TestToolCardsStayInsideTheCeiling checks that toolContext.Cards returns only the cards inside
// the ceiling of the call, in Page and in ByIDs, and returns an error and no card when the scope
// cannot be resolved (fail closed).
//
// @created-by T020
// @spec FR-012
// @spec FR-025
func TestToolCardsStayInsideTheCeiling(t *testing.T) {
	h, st, personal, team := scopeCardsHost(t)
	ceiling := func(max string) func(context.Context, string) (ext.ScopeDecision, error) {
		return func(_ context.Context, requested string) (ext.ScopeDecision, error) {
			if requested != "all" || max == "" {
				return ext.ScopeDecision{}, errors.New("unexpected request")
			}
			return ext.ScopeDecision{Scope: max, Capped: max != "all"}, nil
		}
	}
	read := func(max string) ext.CardReader {
		tc, err := h.ToolContext(t.Context(), "sc", ToolDeps{Store: st, ResolveScope: ceiling(max)})
		if err != nil {
			t.Fatalf("ToolContext: %v", err)
		}
		return tc.Cards()
	}
	for max, want := range map[string][]int64{
		"team": {team}, "personal": {personal}, "all": {personal, team},
	} {
		slices.Sort(want)
		page, err := read(max).Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 10})
		if err != nil || !slices.Equal(cardIDs(page), want) {
			t.Fatalf("Page under %s = %v, %v; want ids %v", max, cardIDs(page), err, want)
		}
		byIDs, err := read(max).ByIDs(t.Context(), []int64{personal, team})
		if err != nil || !slices.Equal(cardIDs(byIDs), want) {
			t.Fatalf("ByIDs under %s = %v, %v; want ids %v", max, cardIDs(byIDs), err, want)
		}
	}

	// A scope that cannot be resolved reads no card.
	failing := errors.New("allowlist is not valid")
	tc, err := h.ToolContext(t.Context(), "sc", ToolDeps{
		Store:        st,
		ResolveScope: func(context.Context, string) (ext.ScopeDecision, error) { return ext.ScopeDecision{}, failing },
	})
	if err != nil {
		t.Fatalf("ToolContext: %v", err)
	}
	if page, err := tc.Cards().Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 10}); !errors.Is(err, failing) || len(page) != 0 {
		t.Fatalf("Page with an unresolved scope = %v, %v; want the error and no card", page, err)
	}
	if got, err := tc.Cards().ByIDs(t.Context(), []int64{personal}); err == nil || len(got) != 0 {
		t.Fatalf("ByIDs with an unresolved scope = %v, %v; want an error", got, err)
	}
	// An unknown effective scope and a missing ResolveScope fail closed too.
	for name, deps := range map[string]ToolDeps{
		"unknown scope": {Store: st, ResolveScope: ceiling("bogus")},
		"no resolver":   {Store: st},
	} {
		tc, err := h.ToolContext(t.Context(), "sc", deps)
		if err != nil {
			t.Fatalf("%s: ToolContext: %v", name, err)
		}
		if got, err := tc.Cards().Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 10}); err == nil || len(got) != 0 {
			t.Fatalf("%s: Page = %v, %v; want an error", name, got, err)
		}
	}
}

// TestCommandCardsFailClosed checks that commandContext.Cards applies the scope rule of the
// core: a resolved scope filters the cards, and an error of the rule (team-only instance with no
// valid allowlist) gives no card.
//
// @created-by T022
// @spec FR-025
func TestCommandCardsFailClosed(t *testing.T) {
	h, st, _, team := scopeCardsHost(t)
	open := func(context.Context) (*store.Store, error) { return st, nil }
	cc, err := h.CommandContext("sc", CommandDeps{
		Store:        open,
		ResolveScope: func(context.Context, string) (ext.ScopeDecision, error) { return ext.ScopeDecision{Scope: "team"}, nil },
	})
	if err != nil {
		t.Fatalf("CommandContext: %v", err)
	}
	page, err := cc.Cards().Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 10})
	if err != nil || !slices.Equal(cardIDs(page), []int64{team}) {
		t.Fatalf("Page under team = %v, %v; want only the team card", cardIDs(page), err)
	}
	hidden := errors.New("hidden")
	cc, err = h.CommandContext("sc", CommandDeps{
		Store:        open,
		ResolveScope: func(context.Context, string) (ext.ScopeDecision, error) { return ext.ScopeDecision{}, hidden },
	})
	if err != nil {
		t.Fatalf("CommandContext: %v", err)
	}
	if page, err := cc.Cards().Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 10}); !errors.Is(err, hidden) || len(page) != 0 {
		t.Fatalf("Page with a hidden scope = %v, %v; want the error and no card", page, err)
	}
}
