package exthost

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// trackModule returns a module with a two-step track and a tool.
func trackModule(name string) fakeModule {
	return mod(name, func(r *ext.Registry) {
		files := fstest.MapFS{
			"m/0001_a.sql": &fstest.MapFile{Data: []byte("CREATE TABLE tc_notes (id INTEGER PRIMARY KEY);")},
			"m/0002_b.sql": &fstest.MapFile{Data: []byte("CREATE INDEX tc_notes_id ON tc_notes(id);")},
		}
		r.Migrations(ext.MigrationTrack{FS: files, Dir: "m", Tables: []string{"tc_notes"}})
	})
}

// toolStore opens a store with the first n steps of the track of module `tcmod` applied.
func toolStore(t *testing.T, h *Host, steps int) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tracks, err := h.Tracks()
	if err != nil {
		t.Fatalf("Tracks: %v", err)
	}
	tr := tracks[0]
	tr.Steps = tr.Steps[:steps]
	if err := st.ApplyModuleTrack(t.Context(), tr); err != nil {
		t.Fatalf("ApplyModuleTrack: %v", err)
	}
	return st
}

// @created-by T020
// @spec FR-026b
func TestToolContextNeedsLastStep(t *testing.T) {
	h, err := build([]ext.Module{trackModule("tcmod")}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	st := toolStore(t, h, 1)
	if _, err := h.ToolContext(t.Context(), "tcmod", ToolDeps{Store: st}); !errors.Is(err, ErrStartDaemonFirst) {
		t.Fatalf("track at step 1 of 2: err = %v, want ErrStartDaemonFirst", err)
	}
	if err := st.ApplyModuleTrack(t.Context(), mustTrack(t, h)); err != nil {
		t.Fatalf("apply all steps: %v", err)
	}
	if _, err := h.ToolContext(t.Context(), "tcmod", ToolDeps{Store: st}); err != nil {
		t.Fatalf("track at the last step: %v", err)
	}
	if _, err := h.ToolContext(t.Context(), "other", ToolDeps{Store: st}); err == nil {
		t.Fatal("a module that is not enabled gave a context")
	}
}

func mustTrack(t *testing.T, h *Host) store.ModuleTrack {
	t.Helper()
	tracks, err := h.Tracks()
	if err != nil || len(tracks) != 1 {
		t.Fatalf("Tracks = %v, %v", tracks, err)
	}
	return tracks[0]
}

// @created-by T020
func TestToolContextUsesDeps(t *testing.T) {
	h, err := build([]ext.Module{mod("plain", nil)}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var asked string
	tc, err := h.ToolContext(t.Context(), "plain", ToolDeps{
		Store: st,
		ResolveScope: func(_ context.Context, requested string) (ext.ScopeDecision, error) {
			asked = requested
			return ext.ScopeDecision{Scope: "team", Capped: true}, nil
		},
	})
	if err != nil {
		t.Fatalf("ToolContext: %v", err)
	}
	dec, err := tc.ResolveScope(t.Context(), "all")
	if err != nil || asked != "all" || dec.Scope != "team" || !dec.Capped {
		t.Fatalf("ResolveScope = %+v, %v (asked %q)", dec, err, asked)
	}
	if tc.Now().IsZero() || tc.Config() == nil || tc.Cards() == nil {
		t.Error("Now, Config or Cards is empty")
	}
	var n int
	if err := tc.Read(t.Context(), func(q ext.Queryer) error {
		return q.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM module_migrations`).Scan(&n)
	}); err != nil {
		t.Fatalf("Read: %v", err)
	}
}
