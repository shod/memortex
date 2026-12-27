package exthost

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// @created-by T022
// @spec FR-007
func TestCommandContextUsesDeps(t *testing.T) {
	h, err := build([]ext.Module{mod("plain", nil)}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var out, errOut bytes.Buffer
	opened := 0
	var asked string
	cc, err := h.CommandContext("plain", CommandDeps{
		Stdout: &out, Stderr: &errOut,
		Store: func(context.Context) (*store.Store, error) { opened++; return st, nil },
		ResolveScope: func(_ context.Context, requested string) (ext.ScopeDecision, error) {
			asked = requested
			return ext.ScopeDecision{Scope: "team", Capped: true}, nil
		},
	})
	if err != nil {
		t.Fatalf("CommandContext: %v", err)
	}
	if opened != 0 {
		t.Fatalf("the store opened %d times before the first read", opened)
	}
	if cc.Stdout() != &out || cc.Stderr() != &errOut {
		t.Error("Stdout or Stderr is not the stream of the deps")
	}
	dec, err := cc.ResolveScope(t.Context(), "all")
	if err != nil || asked != "all" || dec.Scope != "team" || !dec.Capped {
		t.Fatalf("ResolveScope = %+v, %v (asked %q)", dec, err, asked)
	}
	if cc.Now().IsZero() || cc.Config() == nil || cc.Cards() == nil {
		t.Error("Now, Config or Cards is empty")
	}
	var n int
	if err := cc.Read(t.Context(), func(q ext.Queryer) error {
		return q.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM module_migrations`).Scan(&n)
	}); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if _, err := cc.Cards().ByIDs(t.Context(), nil); err != nil {
		t.Fatalf("Cards().ByIDs: %v", err)
	}
	if _, err := h.CommandContext("other", CommandDeps{}); err == nil {
		t.Fatal("a module that is not enabled gave a context")
	}
}

// @created-by T022
// @spec FR-007
func TestCommandContextReadNeedsLastStep(t *testing.T) {
	h, err := build([]ext.Module{trackModule("tcmod")}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	st := toolStore(t, h, 1)
	cc, err := h.CommandContext("tcmod", CommandDeps{Store: func(context.Context) (*store.Store, error) { return st, nil }})
	if err != nil {
		t.Fatalf("CommandContext: %v", err)
	}
	read := func() error { return cc.Read(t.Context(), func(ext.Queryer) error { return nil }) }
	if err := read(); !errors.Is(err, ErrStartDaemonFirst) {
		t.Fatalf("Read at step 1 of 2: err = %v, want ErrStartDaemonFirst", err)
	}
	if err := st.ApplyModuleTrack(t.Context(), mustTrack(t, h)); err != nil {
		t.Fatalf("apply all steps: %v", err)
	}
	if err := read(); err != nil {
		t.Fatalf("Read at the last step: %v", err)
	}
}

// @created-by T022
// @spec FR-007
func TestCommandContextStoreError(t *testing.T) {
	h, err := build([]ext.Module{mod("plain", nil)}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	boom := errors.New("no store")
	cc, err := h.CommandContext("plain", CommandDeps{
		Store: func(context.Context) (*store.Store, error) { return nil, boom },
		ResolveScope: func(context.Context, string) (ext.ScopeDecision, error) {
			return ext.ScopeDecision{Scope: "all"}, nil
		},
	})
	if err != nil {
		t.Fatalf("CommandContext: %v", err)
	}
	if err := cc.Read(t.Context(), func(ext.Queryer) error { return nil }); !errors.Is(err, boom) {
		t.Fatalf("Read err = %v, want the store error", err)
	}
	if _, err := cc.Cards().Page(t.Context(), ext.CardPageQuery{}); !errors.Is(err, boom) {
		t.Fatalf("Cards().Page err = %v, want the store error", err)
	}
}
