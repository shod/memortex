package exthost

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
)

// TestHooksCardsStoredRecoversPanic checks that a panic of a hook gives one fixed log line with
// the module name and no panic value, and that the next hook and module still run.
//
// @created-by T024
// @spec FR-026c
func TestHooksCardsStoredRecoversPanic(t *testing.T) {
	var got []int64
	h := &Host{modules: []ext.RegistryItems{
		{Module: "bad", OnCardsStored: []func(context.Context, ext.CardsStored){
			func(context.Context, ext.CardsStored) { panic("secret-panic-value") },
		}},
		{Module: "good", OnCardsStored: []func(context.Context, ext.CardsStored){
			func(_ context.Context, e ext.CardsStored) { got = append(got, e.CardIDs...) },
		}},
	}}
	var lg jobLog
	k := h.Hooks(DaemonDeps{Logger: slog.New(slog.NewTextHandler(&lg, nil))})

	k.CardsStored(t.Context(), []int64{3, 4})

	if !slices.Equal(got, []int64{3, 4}) {
		t.Fatalf("good module ids = %v, want [3 4]", got)
	}
	out := lg.String()
	if strings.Count(out, "module hook panicked") != 1 || !strings.Contains(out, "bad") {
		t.Fatalf("log = %q, want one panic line with the module name", out)
	}
	if strings.Contains(out, "secret-panic-value") {
		t.Fatalf("log holds the panic value: %q", out)
	}
}

// TestHooksNilAndEmpty checks that a nil Hooks and an empty id list do nothing.
//
// @created-by T024
func TestHooksNilAndEmpty(t *testing.T) {
	var k *Hooks
	k.CardsStored(t.Context(), []int64{1})
	k.NoteStored(t.Context(), 1)

	var nilHost *Host
	if nilHost.Hooks(DaemonDeps{}) != nil {
		t.Fatal("a nil host gave hooks")
	}
	if (&Host{modules: []ext.RegistryItems{{Module: "m"}}}).Hooks(DaemonDeps{}) != nil {
		t.Fatal("a module without hooks gave hooks")
	}
}
