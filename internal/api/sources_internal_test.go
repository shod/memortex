package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// internalAt is the write time of the seeded note and outcome.
var internalAt = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

// internalSourcesEnv is an overview environment on a real store with a note, an outcome
// (one outcome card and one decision card) and a claude_code collector source.
//
// @created-by T002
// @spec tiny/261207-internal-sources
type internalSourcesEnv struct {
	*overviewEnv
}

// newInternalSourcesEnv seeds the store with storetest.SeedInternalSources. A non-nil opts
// replaces the server options.
//
// @created-by T002
// @modified-by tiny/261207-internal-sources (shared seed helper)
func newInternalSourcesEnv(t *testing.T, opts ...Option) *internalSourcesEnv {
	t.Helper()
	st := storetest.New(t)
	storetest.SeedInternalSources(t, st, internalAt)
	return &internalSourcesEnv{&overviewEnv{st: st, h: New(Deps{Store: st}, append(testOptions(), opts...)...).Handler()}}
}

// rawSources decodes GET /sources into the raw JSON object of each source, keyed by name.
//
// @created-by T002
func rawSources(t *testing.T, e *overviewEnv) map[string]map[string]any {
	t.Helper()
	var body struct {
		Sources []map[string]any `json:"sources"`
	}
	if err := json.Unmarshal(e.get(t, "/sources").Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /sources: %v", err)
	}
	out := map[string]map[string]any{}
	for _, s := range body.Sources {
		out[s["name"].(string)] = s
	}
	return out
}

// TestSourcesInternalFields checks that the note and outcome sources carry internal, the exact
// card count and the last write time, and that a collector source has none of the three keys.
//
// @created-by T002
// @spec tiny/261207-internal-sources
func TestSourcesInternalFields(t *testing.T) {
	e := newInternalSourcesEnv(t)
	list := decodeJSON[apiproto.SourceList](t, e.get(t, "/sources"))

	for _, c := range []struct {
		kind  string
		cards int
	}{{"manual", 1}, {"outcome", 2}} {
		var got *apiproto.Source
		for i := range list.Sources {
			if list.Sources[i].Kind == c.kind {
				got = &list.Sources[i]
			}
		}
		if got == nil {
			t.Fatalf("no %s source in %+v", c.kind, list.Sources)
		}
		if !got.Internal || got.Cards != c.cards {
			t.Errorf("%s source = internal %v, cards %d, want true and %d", c.kind, got.Internal, got.Cards, c.cards)
		}
		if got.LastWriteAt == nil || got.LastWriteAt.IsZero() {
			t.Errorf("%s source last_write_at = %v, want a time", c.kind, got.LastWriteAt)
		}
	}

	raw := rawSources(t, e.overviewEnv)[storetest.CollectorSourceName]
	if raw == nil {
		t.Fatal("no claude_code source in the answer")
	}
	for _, key := range []string{"internal", "cards", "last_write_at"} {
		if _, ok := raw[key]; ok {
			t.Errorf("collector source has key %q, want none", key)
		}
	}
}

// TestSourcesInternalHidden checks the fail-closed rule: when the read endpoints hide every
// item, an internal source keeps internal but has no cards and no last_write_at.
//
// @created-by T002
// @spec tiny/261207-internal-sources
func TestSourcesInternalHidden(t *testing.T) {
	e := newInternalSourcesEnv(t, WithTeamOnly(true))
	raw := rawSources(t, e.overviewEnv)
	for _, name := range []string{storetest.NoteSourceName, storetest.OutcomeSourceName} {
		src := raw[name]
		if src == nil {
			t.Fatalf("no source %q in the answer", name)
		}
		if src["internal"] != true {
			t.Errorf("%s internal = %v, want true", name, src["internal"])
		}
		for _, key := range []string{"cards", "last_write_at"} {
			if _, ok := src[key]; ok {
				t.Errorf("%s has key %q while hidden, want none", name, key)
			}
		}
	}
}
