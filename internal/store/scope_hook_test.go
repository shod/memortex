package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// scopeHookItem stores one derived item of the module with this scope and returns its item id.
func scopeHookItem(t *testing.T, s *Store, scope string) int64 {
	t.Helper()
	c := newDerivedCard("hookword")
	c.Scope = scope
	itemID, _ := upsertDerived(t, s, c)
	return itemID
}

// personalItemAndCard is the query that counts one personal item with a personal card.
const personalItemAndCard = `SELECT COUNT(*) FROM items i JOIN cards c ON c.item_id = i.id
	WHERE i.id = ? AND i.scope = 'personal' AND c.scope = 'personal'`

// TestApplyScopeKeepsTeamModuleItem checks the module_items branch of itemScopeExpr: a recompute
// keeps a derived item with a team module row team (with its card), and gives personal to one
// with a personal row.
//
// @created-by T028
// @modified-by T068
// @spec FR-026b
func TestApplyScopeKeepsTeamModuleItem(t *testing.T) {
	s := openDerivedStore(t)
	itemID := scopeHookItem(t, s, "team")
	// The module is in the build, so the core step leaves its rows alone (T068).
	inBuild := WithScopeModules([]string{"gizmod"})
	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, inBuild); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM items WHERE id = ? AND scope = 'team'`,
		`SELECT COUNT(*) FROM cards WHERE item_id = ? AND scope = 'team'`,
	} {
		if n := countRows(t, s, q, itemID); n != 1 {
			t.Errorf("%s = %d, want 1", q, n)
		}
	}

	// A personal module row turns the item personal on the next recompute.
	if _, err := s.db.ExecContext(t.Context(), `UPDATE module_items SET scope = 'personal' WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("set module scope: %v", err)
	}
	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, inBuild); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if n := countRows(t, s, personalItemAndCard, itemID); n != 1 {
		t.Errorf("personal item and card = %d, want 1", n)
	}
}

// TestApplyScopeHookRunsInsideTx checks that the hook runs inside the transaction and that the
// core steps run again after it: a module row that the hook turns personal gives a personal item
// and card in the same call, and the hook sees an empty id list (all items).
//
// @created-by T028
// @modified-by phase-5-fix
// @spec FR-026b
func TestApplyScopeHookRunsInsideTx(t *testing.T) {
	s := openDerivedStore(t)
	itemID := scopeHookItem(t, s, "team")
	var got []int64
	called := 0
	hook := func(ctx context.Context, tx *sql.Tx, ids []int64) error {
		called++
		got = ids
		_, err := tx.ExecContext(ctx, `UPDATE module_items SET scope = 'personal'`)
		return err
	}
	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, WithScopeHook(hook)); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if called != 1 || len(got) != 0 {
		t.Errorf("hook calls = %d, ids = %v, want 1 call and no ids", called, got)
	}
	if n := countRows(t, s, personalItemAndCard, itemID); n != 1 {
		t.Errorf("personal item and card = %d, want 1", n)
	}
}

// TestApplyScopeHookSeesNewCardScope checks that the hook runs after the core card step: the
// module row of a derived item is personal, so the item and the card turn personal in this
// call, and the hook reads the new scope personal, not the old one. A hook that reads the old
// scope would keep a case team for one more pass (fail open).
//
// @created-by phase-5-fix
// @spec FR-026b
func TestApplyScopeHookSeesNewCardScope(t *testing.T) {
	s := openDerivedStore(t)
	itemID := scopeHookItem(t, s, "team")
	if _, err := s.db.ExecContext(t.Context(), `UPDATE module_items SET scope = 'personal' WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("set module scope: %v", err)
	}
	var seen string
	hook := func(ctx context.Context, tx *sql.Tx, _ []int64) error {
		return tx.QueryRowContext(ctx, `SELECT scope FROM cards WHERE item_id = ?`, itemID).Scan(&seen)
	}
	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, WithScopeHook(hook)); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if seen != "personal" {
		t.Errorf("card scope seen by the hook = %q, want personal", seen)
	}
}

// TestApplyScopeHookChangeFollowsInSamePass checks the second run of the core steps: a module row
// that the hook turns personal gives a personal item and card in the same call, and the result
// counts the changed rows.
//
// @created-by phase-5-fix
// @spec FR-026b
func TestApplyScopeHookChangeFollowsInSamePass(t *testing.T) {
	s := openDerivedStore(t)
	itemID := scopeHookItem(t, s, "team")
	hook := func(ctx context.Context, tx *sql.Tx, _ []int64) error {
		_, err := tx.ExecContext(ctx, `UPDATE module_items SET scope = 'personal' WHERE item_id = ?`, itemID)
		return err
	}
	res, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, WithScopeHook(hook))
	if err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if n := countRows(t, s, personalItemAndCard, itemID); n != 1 {
		t.Errorf("personal item and card = %d, want 1", n)
	}
	if res.Items != 1 || res.Cards != 1 {
		t.Errorf("result items = %d, cards = %d, want 1 and 1", res.Items, res.Cards)
	}
}

// TestApplyScopeHookErrorRollsBack checks that a hook error rolls the whole pass back: the
// repository scope, the scope state and the module row keep their old values.
//
// @created-by T028
// @spec FR-026b
func TestApplyScopeHookErrorRollsBack(t *testing.T) {
	s := openDerivedStore(t)
	itemID := scopeHookItem(t, s, "team")
	repoID, err := s.UpsertScopeRepo(t.Context(), "/work/app", "")
	if err != nil {
		t.Fatalf("UpsertScopeRepo: %v", err)
	}
	boom := errors.New("boom")
	in := ScopeInput{
		BundleState: "ok", BundleID: "team-a",
		Repos: []ScopeTarget{{ID: repoID, Scope: "team", Reason: "pattern x"}},
	}
	hook := func(ctx context.Context, tx *sql.Tx, _ []int64) error {
		if _, err := tx.ExecContext(ctx, `UPDATE module_items SET scope = 'personal'`); err != nil {
			return err
		}
		return boom
	}
	if _, err := s.ApplyScope(t.Context(), in, WithScopeHook(hook)); !errors.Is(err, boom) {
		t.Fatalf("ApplyScope error = %v, want boom", err)
	}
	checks := []struct {
		query string
		arg   int64
		want  int64
	}{
		{`SELECT COUNT(*) FROM scope_repos WHERE id = ? AND scope = 'personal'`, repoID, 1},
		{`SELECT COUNT(*) FROM module_items WHERE item_id = ? AND scope = 'team'`, itemID, 1},
		{`SELECT COUNT(*) FROM scope_state WHERE id = ? AND bundle_state = 'none'`, 1, 1},
		{`SELECT COUNT(*) FROM scope_changes WHERE ? > 0`, 1, 0},
	}
	for _, c := range checks {
		if n := countRows(t, s, c.query, c.arg); n != int(c.want) {
			t.Errorf("%s = %d, want %d", c.query, n, c.want)
		}
	}
}

// TestRefreshItemScopeHook checks that refreshItemScope calls the hook with the item id after
// its steps (the hook sees the new card scope) and runs the steps again after the hook, and that
// a hook error leaves the item as the failed pass found it.
//
// @created-by T028
// @spec FR-026b
func TestRefreshItemScopeHook(t *testing.T) {
	s := openDerivedStore(t)
	itemID := scopeHookItem(t, s, "team")
	// The module row is already personal: the card turns personal in the first run of the steps,
	// and the hook must see that. The hook then turns the module row team again, so the second
	// run must give the item and the card team back.
	if _, err := s.db.ExecContext(t.Context(), `UPDATE module_items SET scope = 'personal' WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("set module scope: %v", err)
	}
	var got []int64
	var seen string
	err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		return refreshItemScope(t.Context(), tx, itemID, false, func(ctx context.Context, tx *sql.Tx, ids []int64) error {
			got = ids
			if err := tx.QueryRowContext(ctx, `SELECT scope FROM cards WHERE item_id = ?`, itemID).Scan(&seen); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE module_items SET scope = 'team'`)
			return err
		})
	})
	if err != nil {
		t.Fatalf("refreshItemScope: %v", err)
	}
	if len(got) != 1 || got[0] != itemID {
		t.Errorf("hook ids = %v, want [%d]", got, itemID)
	}
	if seen != "personal" {
		t.Errorf("card scope seen by the hook = %q, want personal", seen)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items i JOIN cards c ON c.item_id = i.id
		WHERE i.id = ? AND i.scope = 'team' AND c.scope = 'team'`, itemID); n != 1 {
		t.Errorf("team item and card after the second run = %d, want 1", n)
	}
	if _, err := s.db.ExecContext(t.Context(), `UPDATE module_items SET scope = 'personal' WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("set module scope: %v", err)
	}
	if err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		return refreshItemScope(t.Context(), tx, itemID, false, nil)
	}); err != nil {
		t.Fatalf("refreshItemScope: %v", err)
	}
	if n := countRows(t, s, personalItemAndCard, itemID); n != 1 {
		t.Errorf("personal item and card = %d, want 1", n)
	}

	boom := errors.New("boom")
	err = s.WithTx(t.Context(), func(tx *sql.Tx) error {
		return refreshItemScope(t.Context(), tx, itemID, true, func(context.Context, *sql.Tx, []int64) error { return boom })
	})
	if !errors.Is(err, boom) {
		t.Fatalf("refreshItemScope error = %v, want boom", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE id = ? AND scope = 'personal'`, itemID); n != 1 {
		t.Errorf("item changed after a hook error")
	}
}
