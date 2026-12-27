package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// TestPublicReadsHideAllInTeamOnly calls the public methods that the CLI uses (Recent, Due,
// Decisions, Card). In team-only mode with the allowlist state none or invalid they return no
// item and the allowlist warning, and Card reads as missing. With the state ok, or in normal
// mode, the team items stay visible (FR-025).
//
// @created-by phase-5-review
// @spec FR-025
func TestPublicReadsHideAllInTeamOnly(t *testing.T) {
	cases := []struct {
		state    string
		teamOnly bool
		hidden   bool
	}{
		{"none", true, true},
		{"invalid", true, true},
		{"ok", true, false},
		{"none", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.state+"/teamOnly="+map[bool]string{true: "yes", false: "no"}[tc.teamOnly], func(t *testing.T) {
			st := newStore(t)
			fx := seedScopeFixture(t, st)
			seedScopeProjectCards(t, st, fx)
			setScopeBundleState(t, st, tc.state)
			open := func(context.Context) (*store.Store, error) { return st, nil }
			srv := New(open, "brain.sqlite", "test", WithTeamOnly(tc.teamOnly), WithClock(func() time.Time { return fx.Clock }))
			ctx := t.Context()

			rec, _, err := srv.Recent(ctx, RecentArgs{Scope: "team"})
			if err != nil {
				t.Fatalf("Recent: %v", err)
			}
			dec, _, err := srv.Decisions(ctx, DecisionsArgs{Project: scopeToolsProject, Scope: "team"})
			if err != nil {
				t.Fatalf("Decisions: %v", err)
			}
			due, _, err := srv.Due(ctx, DueArgs{Scope: "team"})
			if err != nil {
				t.Fatalf("Due: %v", err)
			}
			_, _, cardErr := srv.Card(ctx, fx.TeamCardID)

			if tc.hidden {
				if len(rec.Cards) != 0 || len(dec.Items) != 0 || len(due.Items) != 0 {
					t.Errorf("items: recent %d, decisions %d, due %d; want 0", len(rec.Cards), len(dec.Items), len(due.Items))
				}
				for name, text := range map[string]string{
					"recent": rec.ScopeWarningText(), "decisions": dec.ScopeWarningText(), "due": due.ScopeWarningText(),
				} {
					if text != scopeWarningAllowlist {
						t.Errorf("%s warning = %q, want %q", name, text, scopeWarningAllowlist)
					}
				}
				if cardErr == nil || !strings.Contains(cardErr.Error(), "not found") {
					t.Errorf("Card error = %v, want a not found error", cardErr)
				}
				return
			}
			if len(rec.Cards) == 0 || len(due.Items) == 0 {
				t.Errorf("visible: recent %d, due %d; want items", len(rec.Cards), len(due.Items))
			}
			if cardErr != nil {
				t.Errorf("Card error = %v, want nil", cardErr)
			}
		})
	}
}
