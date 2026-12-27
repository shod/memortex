package mcpserver

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// TestToShortCardCarriesScope checks that a formatted card keeps the scope of the store row
// and writes it as the JSON field `scope`.
//
// @created-by T009
// @spec FR-002
func TestToShortCardCarriesScope(t *testing.T) {
	for _, scope := range []string{"personal", "team"} {
		t.Run(scope, func(t *testing.T) {
			c := toShortCard(store.ShortCardRow{
				ID: 1, Title: "T", Summary: "S", Type: "note", Scope: scope,
				OccurredAt: time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC),
			})
			if c.Scope != scope {
				t.Fatalf("Scope = %q, want %q", c.Scope, scope)
			}
			b, err := json.Marshal(c)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if m["scope"] != scope {
				t.Errorf("json scope = %v, want %q", m["scope"], scope)
			}
		})
	}
}
