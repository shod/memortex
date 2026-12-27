package store

import (
	"context"
	"testing"
)

// scopeSnapshot reads the state that a failed ApplyScope must leave unchanged: the scope of
// every row of the scoped tables, the scope_changes rows and the scope_state row.
func scopeSnapshot(ctx context.Context, t *testing.T, s *Store) map[string]int {
	t.Helper()
	out := map[string]int{}
	for name, q := range map[string]string{
		"repos team":      `SELECT COUNT(*) FROM scope_repos WHERE scope = 'team'`,
		"items team":      `SELECT COUNT(*) FROM items WHERE scope = 'team'`,
		"segments team":   `SELECT COUNT(*) FROM segments WHERE scope = 'team'`,
		"cards team":      `SELECT COUNT(*) FROM cards WHERE scope = 'team'`,
		"entities team":   `SELECT COUNT(*) FROM entities WHERE scope = 'team'`,
		"links team":      `SELECT COUNT(*) FROM card_links WHERE scope = 'team'`,
		"scope_changes":   `SELECT COUNT(*) FROM scope_changes`,
		"state checked":   `SELECT COUNT(*) FROM scope_state WHERE checked_at IS NOT NULL`,
		"state bundle ok": `SELECT COUNT(*) FROM scope_state WHERE bundle_state = 'ok'`,
	} {
		out[name] = scopeCount(ctx, t, s, q)
	}
	return out
}

// TestScopeChangeFailsInTheMiddle makes ApplyScope fail after the item update (a trigger on
// segments raises an error, so the repository, history and item steps have already run).
// The transaction must roll back: no scope, no history row and no state changes. The next call,
// without the fault, reaches the final state and writes exactly one history row per changed
// repository.
//
// @created-by T033
// @spec FR-021
// @spec SC-005
func TestScopeChangeFailsInTheMiddle(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedScopeWorld(ctx, t, s)
	before := scopeSnapshot(ctx, t, s)

	if err := execSQL(ctx, s, `CREATE TRIGGER fake_failure BEFORE UPDATE OF scope ON segments
		BEGIN SELECT RAISE(ABORT, 'fake failure after the item update'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	in := ScopeInput{BundleState: "ok", Repos: teamTargets()}
	if _, err := s.ApplyScope(ctx, in); err == nil {
		t.Fatal("ApplyScope with a fault in the segment step returned nil, want an error")
	}
	after := scopeSnapshot(ctx, t, s)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("PARTIAL STATE after a failed ApplyScope: %s = %d, want %d (unchanged)", k, after[k], v)
		}
	}
	if got := scopeOf(ctx, t, s, "items", 1); got != "personal" {
		t.Errorf("item 1 scope after the failed run = %q, want personal (rolled back)", got)
	}

	if err := execSQL(ctx, s, `DROP TRIGGER fake_failure`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	res, err := s.ApplyScope(ctx, in)
	if err != nil {
		t.Fatalf("ApplyScope after the fault is gone: %v", err)
	}
	if want := (ScopeResult{Repos: 1, Items: 2, Cards: 2, Entities: 1, Links: 1}); res != want {
		t.Errorf("result of the next run = %+v, want the full change %+v", res, want)
	}
	final := scopeSnapshot(ctx, t, s)
	for k, want := range map[string]int{
		"repos team": 1, "items team": 2, "segments team": 2, "cards team": 2,
		"entities team": 1, "links team": 1, "scope_changes": 1,
	} {
		if final[k] != want {
			t.Errorf("final state: %s = %d, want %d", k, final[k], want)
		}
	}
}
