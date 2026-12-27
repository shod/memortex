package store

import (
	"context"
	"database/sql"
	"testing"
)

// moduleScopeItem stores one derived item owned by the module with this scope.
func moduleScopeItem(t *testing.T, s *Store, module, word, scope string) int64 {
	t.Helper()
	c := newDerivedCard(word)
	c.Module, c.Scope = module, scope
	itemID, _ := upsertDerived(t, s, c)
	return itemID
}

// teamItemAndCard is the query that counts one team item with a team card.
const teamItemAndCard = `SELECT COUNT(*) FROM items i JOIN cards c ON c.item_id = i.id
	WHERE i.id = ? AND i.scope = 'team' AND c.scope = 'team'`

// TestApplyScopeModulesFailClosed checks the core step for a module that is not in the build: its
// team rows, items and cards become personal; the rows of a module in the build stay team.
//
// @created-by T068
// @spec FR-026b
func TestApplyScopeModulesFailClosed(t *testing.T) {
	s := openDerivedStore(t)
	kept := moduleScopeItem(t, s, "present", "keptword", "team")
	gone := moduleScopeItem(t, s, "missing", "goneword", "team")

	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, WithScopeModules([]string{"present"})); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if n := countRows(t, s, teamItemAndCard, kept); n != 1 {
		t.Errorf("item of the module in the build: team item and card = %d, want 1", n)
	}
	if n := countRows(t, s, personalItemAndCard, gone); n != 1 {
		t.Errorf("item of the missing module: personal item and card = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM module_items WHERE item_id = ? AND scope = 'personal'`, gone); n != 1 {
		t.Errorf("module row of the missing module personal = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM module_items WHERE item_id = ? AND scope = 'team'`, kept); n != 1 {
		t.Errorf("module row of the module in the build team = %d, want 1", n)
	}
}

// TestApplyScopeModulesEmptyListIsAllPersonal checks that an empty list, a nil list and a call
// with no WithScopeModules option all make every module row personal (fail closed).
//
// @created-by T068
// @spec FR-026b
func TestApplyScopeModulesEmptyListIsAllPersonal(t *testing.T) {
	cases := map[string][]ScopeOption{
		"empty list": {WithScopeModules([]string{})},
		"nil list":   {WithScopeModules(nil)},
		"no option":  nil,
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			s := openDerivedStore(t)
			a := moduleScopeItem(t, s, "one", "aword", "team")
			b := moduleScopeItem(t, s, "two", "bword", "team")
			if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, opts...); err != nil {
				t.Fatalf("ApplyScope: %v", err)
			}
			for _, id := range []int64{a, b} {
				if n := countRows(t, s, personalItemAndCard, id); n != 1 {
					t.Errorf("item %d: personal item and card = %d, want 1", id, n)
				}
			}
		})
	}
}

// TestApplyScopeModulesRunsBeforeHook checks that the core step runs before the module hook: a
// hook of a module in the build sees the module rows of a missing module already personal, and a
// hook that sets its own row to team still wins for its module.
//
// @created-by T068
// @spec FR-026b
func TestApplyScopeModulesRunsBeforeHook(t *testing.T) {
	s := openDerivedStore(t)
	gone := moduleScopeItem(t, s, "missing", "goneword", "team")
	own := moduleScopeItem(t, s, "present", "ownword", "personal")

	var sawGone string
	hook := func(ctx context.Context, tx *sql.Tx, _ []int64) error {
		if err := tx.QueryRowContext(ctx, `SELECT scope FROM module_items WHERE item_id = ?`, gone).Scan(&sawGone); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE module_items SET scope = 'team' WHERE item_id = ?`, own)
		return err
	}
	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"},
		WithScopeModules([]string{"present"}), WithScopeHook(hook)); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if sawGone != "personal" {
		t.Errorf("hook saw the missing module row as %q, want personal", sawGone)
	}
	if n := countRows(t, s, teamItemAndCard, own); n != 1 {
		t.Errorf("item of the module in the build: team item and card = %d, want 1", n)
	}
	if n := countRows(t, s, personalItemAndCard, gone); n != 1 {
		t.Errorf("item of the missing module: personal item and card = %d, want 1", n)
	}
}

// TestRefreshItemScopeOfMissingModuleHealsOnApply documents the per-item path: refreshItemScopeTx
// has no module list, and only items of core sources reach it (an admitted write and MoveDoc), so
// it does not touch a derived item. The derived item of a missing module that keeps a team row
// there is closed by the next ApplyScope pass, which always runs the core module step.
//
// @created-by T068
// @spec FR-026b
func TestRefreshItemScopeOfMissingModuleHealsOnApply(t *testing.T) {
	s := openDerivedStore(t)
	gone := moduleScopeItem(t, s, "missing", "goneword", "team")
	if err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		return refreshItemScopeTx(t.Context(), tx, gone)
	}); err != nil {
		t.Fatalf("refreshItemScopeTx: %v", err)
	}
	if _, err := s.ApplyScope(t.Context(), ScopeInput{BundleState: "none"}, WithScopeModules([]string{"present"})); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if n := countRows(t, s, personalItemAndCard, gone); n != 1 {
		t.Errorf("item of the missing module: personal item and card = %d, want 1", n)
	}
}
