package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// internalStatusAt is the occurrence time of the seeded note and outcome.
var internalStatusAt = time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)

// seedInternalStatus creates the status store and seeds it with
// storetest.SeedInternalSources: a note, an outcome (two cards) and a Claude Code collector.
//
// @created-by T005
// @modified-by tiny/261207-internal-sources (shared seed helper)
// @spec tiny/261207-internal-sources
func seedInternalStatus(t *testing.T) config.Config {
	t.Helper()
	cfg := statusConfig(t)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	storetest.SeedInternalSources(t, s, internalStatusAt)
	return cfg
}

// rawStatusSources decodes the JSON of the status report into the raw object of each source,
// keyed by name.
//
// @created-by T005
func rawStatusSources(t *testing.T, cfg config.Config) map[string]map[string]any {
	t.Helper()
	raw, err := json.Marshal(buildReport(t, cfg))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Sources []map[string]any `json:"sources"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, s := range body.Sources {
		out[s["name"].(string)] = s
	}
	return out
}

// sourceLine returns the line of the sources block that starts with the source name.
func sourceLine(t *testing.T, text, name string) string {
	t.Helper()
	for l := range strings.SplitSeq(sourcesBlock(t, text), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), name+" ") {
			return l
		}
	}
	t.Fatalf("no line for source %q:\n%s", name, text)
	return ""
}

// TestStatusInternalSourcesJSON checks that the note and outcome sources carry internal, the
// exact card count and the last write time, and that a collector has none of the three keys.
//
// @created-by T005
// @spec tiny/261207-internal-sources
func TestStatusInternalSourcesJSON(t *testing.T) {
	got := rawStatusSources(t, seedInternalStatus(t))

	for name, wantCards := range map[string]float64{storetest.NoteSourceName: 1, storetest.OutcomeSourceName: 2} {
		src, ok := got[name]
		if !ok {
			t.Fatalf("source %q missing: %v", name, got)
		}
		if src["internal"] != true || src["cards"] != wantCards {
			t.Errorf("%s: internal = %v, cards = %v, want true, %v", name, src["internal"], src["cards"], wantCards)
		}
		// last_write_at is the write time (items.updated_at), not the occurrence time.
		at, _ := src["last_write_at"].(string)
		if w, err := time.Parse(time.RFC3339Nano, at); err != nil || time.Since(w) > time.Hour || !strings.HasSuffix(at, "Z") {
			t.Errorf("%s: last_write_at = %v, want a recent UTC time", name, src["last_write_at"])
		}
		if _, ok := src["interval_s"]; !ok {
			t.Errorf("%s: interval_s must stay for old consumers", name)
		}
	}
	collector := got[storetest.CollectorSourceName]
	for _, key := range []string{"internal", "cards", "last_write_at"} {
		if _, ok := collector[key]; ok {
			t.Errorf("collector has key %q: %v", key, collector)
		}
	}
}

// TestStatusInternalSourcesText checks the status text: an internal line shows internal, the
// last write and the card count, with no interval and no last sync; a collector line is as before.
//
// @created-by T005
// @spec tiny/261207-internal-sources
func TestStatusInternalSourcesText(t *testing.T) {
	text := statusText(t, seedInternalStatus(t))

	for name, cards := range map[string]string{storetest.NoteSourceName: "1 cards", storetest.OutcomeSourceName: "2 cards"} {
		line := sourceLine(t, text, name)
		for _, want := range []string{"internal", "last write ", cards} {
			if !strings.Contains(line, want) {
				t.Errorf("%s line %q: missing %q", name, line, want)
			}
		}
		for _, bad := range []string{"every ", "last sync", "enabled"} {
			if strings.Contains(line, bad) {
				t.Errorf("%s line %q: must not contain %q", name, line, bad)
			}
		}
	}
	line := sourceLine(t, text, storetest.CollectorSourceName)
	if !strings.Contains(line, "every 300s") || !strings.Contains(line, "last sync") || strings.Contains(line, "internal") {
		t.Errorf("collector line changed: %q", line)
	}
}

// TestStatusInternalSourcesHiddenInTeamOnly checks that in team-only mode with a bundle state
// that is not ok, an internal source stays internal but its counts are left out (fail closed),
// and that the state ok shows them.
//
// @created-by T005
// @spec tiny/261207-internal-sources
func TestStatusInternalSourcesHiddenInTeamOnly(t *testing.T) {
	cases := []struct {
		name  string
		state string // "" leaves the fresh store (state none)
		mode  string
		shown bool
	}{
		{"team-only none", "", instanceModeTeamOnly, false},
		{"team-only invalid", "invalid", instanceModeTeamOnly, false},
		{"team-only ok", "ok", instanceModeTeamOnly, true},
		{"normal none", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := seedInternalStatus(t)
			cfg.InstanceMode = tc.mode
			if tc.state != "" {
				s, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = s.Close() }()
				if _, err := s.ApplyScope(t.Context(), store.ScopeInput{BundleState: tc.state}); err != nil {
					t.Fatalf("ApplyScope: %v", err)
				}
			}

			src := rawStatusSources(t, cfg)["manual"]
			if src["internal"] != true {
				t.Errorf("internal = %v, want true", src["internal"])
			}
			_, hasCards := src["cards"]
			_, hasWrite := src["last_write_at"]
			if hasCards != tc.shown || hasWrite != tc.shown {
				t.Errorf("cards present = %v, last_write_at present = %v, want both %v", hasCards, hasWrite, tc.shown)
			}
			line := sourceLine(t, statusText(t, cfg), "manual")
			if !strings.Contains(line, "internal") || strings.Contains(line, "every ") {
				t.Errorf("manual line = %q, want an internal line", line)
			}
			if !tc.shown && !strings.Contains(line, "last write never, 0 cards") {
				t.Errorf("hidden manual line = %q, want no counts", line)
			}
		})
	}
}
