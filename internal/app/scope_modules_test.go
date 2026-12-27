package app

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// scopeModulesStore opens a store with one team derived item of the module and returns both.
func scopeModulesStore(t *testing.T, module string) (*store.Store, int64) {
	t.Helper()
	ctx := t.Context()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "kb.db"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.RegisterDerivedKinds([]store.DerivedKind{{SourceKind: "gizmo", SourceName: "gizmos", CardType: "gizmo"}}); err != nil {
		t.Fatalf("RegisterDerivedKinds: %v", err)
	}
	var itemID int64
	err = s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		itemID, _, err = s.UpsertDerivedCardTx(ctx, tx, store.DerivedCard{
			Module: module, Kind: "gizmo", ExternalID: "g-1", Title: "Gizmo", Summary: "Summary",
			OccurredAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Scope: "team",
		})
		return err
	})
	if err != nil {
		t.Fatalf("UpsertDerivedCardTx: %v", err)
	}
	return s, itemID
}

// TestScopeRunnerPassesModuleNames checks that the scope runner hands the module names of the
// build to ApplyScope: the item of a module in the build stays team, and the item of a module
// that the build lacks (or any item when the runner has no module) becomes personal. It fails
// when recompute does not pass runner.modules.
//
// @created-by T068
// @spec FR-026b
func TestScopeRunnerPassesModuleNames(t *testing.T) {
	cases := []struct {
		name    string
		modules []string
		want    string
	}{
		{"module in the build", []string{"gizmod"}, "team"},
		{"other module in the build", []string{"other"}, "personal"},
		{"no module in the build", nil, "personal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, itemID := scopeModulesStore(t, "gizmod")
			runner := newScopeRunner(newFakeExportClock(), s, "", nil, discardLog())
			runner.modules = tc.modules
			runner.recompute(t.Context())
			var got string
			err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
				return tx.QueryRowContext(t.Context(), `SELECT scope FROM items WHERE id = ?`, itemID).Scan(&got)
			})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("item scope = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDaemonStartDemotesMissingModules checks that the daemon sets the rows of a module that the
// build lacks to personal at start, before any scope pass: the scope runner has a clock that never
// fires, so only the start step can change the rows. It fails when run.go does not call
// DemoteMissingModules.
//
// @created-by T068
// @spec FR-026b
func TestDaemonStartDemotesMissingModules(t *testing.T) {
	cfg := moduleCfg(t)
	ctx := t.Context()
	seed, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.RegisterDerivedKinds([]store.DerivedKind{{SourceKind: "gizmo", SourceName: "gizmos", CardType: "gizmo"}}); err != nil {
		t.Fatalf("RegisterDerivedKinds: %v", err)
	}
	var itemID, cardID int64
	err = seed.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		itemID, cardID, err = seed.UpsertDerivedCardTx(ctx, tx, store.DerivedCard{
			Module: "lostmod", Kind: "gizmo", ExternalID: "g-1", Title: "Gizmo", Summary: "Summary",
			OccurredAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Scope: "team",
		})
		return err
	})
	if err != nil {
		t.Fatalf("UpsertDerivedCardTx: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	var st *store.Store
	hooks := &runHooks{
		scopeClock: newFakeExportClock(),
		afterStart: func(_ *scheduler.Scheduler, s *store.Store) { st = s },
	}
	if code := runModuleDaemon(t, cfg, moduleHost(t), &stderr, hooks); code != -1 {
		t.Fatalf("daemon ended with %d\nstderr: %s", code, stderr.String())
	}
	for _, q := range []struct{ name, sql string }{
		{"module_items", `SELECT scope FROM module_items WHERE item_id = ?`},
		{"items", `SELECT scope FROM items WHERE id = ?`},
		{"cards", `SELECT scope FROM cards WHERE id = ?`},
	} {
		id := itemID
		if q.name == "cards" {
			id = cardID
		}
		var got string
		err := st.WithTx(ctx, func(tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, q.sql, id).Scan(&got)
		})
		if err != nil {
			t.Fatalf("%s: %v", q.name, err)
		}
		if got != "personal" {
			t.Errorf("%s scope = %q after start, want personal", q.name, got)
		}
	}
}
