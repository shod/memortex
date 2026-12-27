package app

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestModuleCardEmitterCallsOnCardsStored checks the carder path of OnCardsStored: the emitter
// passes the event on, calls the hook of the module with the id of a card.created event whose
// attributes are the ones that the carder emits (card_id is an int64), and calls no hook for
// another event or for a card_id of another type.
//
// @created-by T024
// @spec FR-026c
func TestModuleCardEmitterCallsOnCardsStored(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var mu sync.Mutex
	var got []int64
	host := moduleHost(t, testModule{name: "hookmod", reg: func(r *ext.Registry) error {
		r.OnCardsStored(func(_ context.Context, e ext.CardsStored) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, e.CardIDs...)
		})
		return nil
	}})
	hooks := host.Hooks(exthost.DaemonDeps{Store: st})
	if hooks == nil {
		t.Fatal("the host gave no hooks for a module with OnCardsStored")
	}
	var passed []string
	emit := moduleCardEmitter(t.Context(), func(name string, _ map[string]any) { passed = append(passed, name) }, hooks)

	// The attributes of the event that the carder emits (internal/carder/batch.go).
	emit(apiproto.EventCardCreated, map[string]any{"card_id": int64(41), "title": "t", "project": "p", "type": "note"})
	emit(apiproto.EventSyncStarted, map[string]any{"card_id": int64(42)})
	emit(apiproto.EventCardCreated, map[string]any{"card_id": 43}) // an int is not what the carder emits

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(got, []int64{41}) {
		t.Fatalf("OnCardsStored got ids %v, want [41]", got)
	}
	if len(passed) != 3 {
		t.Fatalf("the wrapped emitter saw %d events, want 3", len(passed))
	}
	if moduleCardEmitter(t.Context(), nil, nil) != nil {
		t.Fatal("a nil hooks value must return the emitter as it is")
	}
}
