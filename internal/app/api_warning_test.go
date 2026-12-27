package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestWarningEventName checks the map from warning kinds to event names: only
// format and retention give an event (contracts/events.md).
//
// @created-by T036
// @spec FR-030
func TestWarningEventName(t *testing.T) {
	tests := []struct {
		kind   string
		want   string
		wantOK bool
	}{
		{"format", apiproto.EventFormatWarning, true},
		{"retention", apiproto.EventRetentionWarning, true},
		{"root_missing", "", false},
		{"watch_failed", "", false},
		{"profile_missing", "", false},
	}
	for _, tt := range tests {
		got, ok := warningEventName(tt.kind)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("warningEventName(%q) = %q, %v; want %q, %v", tt.kind, got, ok, tt.want, tt.wantOK)
		}
	}
}

// TestWarningHookPublishesFromHookValue checks that the hook publishes a
// retention warning with the source name of the hook value, without a store
// read, and publishes nothing for a kind without an event.
//
// @created-by T036
// @spec FR-030
// @spec FR-031
func TestWarningHookPublishesFromHookValue(t *testing.T) {
	hub := api.NewHub()
	sub, err := hub.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer hub.Unsubscribe(sub)
	hook := warningHook(hub)

	hook(store.SourceWarning{SourceID: 1, Kind: "root_missing", Message: "no root", SourceName: "cc"})
	hook(store.SourceWarning{SourceID: 1, Kind: "retention", Message: "files removed", SourceName: "cc"})

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	ev, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Name != apiproto.EventRetentionWarning {
		t.Fatalf("event name = %q, want %q (root_missing must give no event)", ev.Name, apiproto.EventRetentionWarning)
	}
	var data map[string]any
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatalf("unmarshal data %s: %v", ev.Data, err)
	}
	if data["source"] != "cc" || data["message"] != "files removed" || len(data) != 2 {
		t.Errorf("event data = %v, want source cc and message only", data)
	}

	short, cancelShort := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancelShort()
	if ev, err := sub.Next(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("extra event = %+v, %v; want no more events", ev, err)
	}
}
