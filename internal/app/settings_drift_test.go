package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/quality"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// settingReader returns the value of one setting as the production reader sees
// it. Numbers are float64, enums and text are strings.
type settingReader func(ctx context.Context, st *store.Store) any

// settingReaders maps each registry key to the production reader of its value
// (carder.ReadSettings, search.ReadSettings, claudecode.ReadSettings).
//
// @created-by T049
// @modified-by T008
// @modified-by T006
// @spec FR-022
func settingReaders() map[string]settingReader {
	cardSet := func(f func(carder.Settings) any) settingReader {
		return func(ctx context.Context, st *store.Store) any { return f(carder.ReadSettings(ctx, st)) }
	}
	searchSet := func(f func(search.Settings) any) settingReader {
		return func(ctx context.Context, st *store.Store) any { return f(search.ReadSettings(ctx, st)) }
	}
	ccSet := func(f func(claudecode.Settings) any) settingReader {
		return func(ctx context.Context, st *store.Store) any { return f(claudecode.ReadSettings(ctx, st)) }
	}

	// The contradiction detection and the card quality readers do not exist yet; these readers
	// parse the stored text and fall back to the migration 0006 and 0007 default, as the real
	// readers will. A later task replaces them with the production readers.
	contradictSet := func(key string, def float64, lo, hi float64) settingReader {
		return func(ctx context.Context, st *store.Store) any {
			raw, ok, err := st.GetSetting(ctx, key)
			if err != nil || !ok {
				return def
			}
			n, err := strconv.ParseFloat(raw, 64)
			if err != nil || n < lo || n > hi {
				return def
			}

			return n
		}
	}

	qualitySet := func(f func(quality.Config) any) settingReader {
		return func(ctx context.Context, st *store.Store) any { return f(readQualityConfig(ctx, st)) }
	}

	return map[string]settingReader{
		"llm.provider":               cardSet(func(s carder.Settings) any { return s.Provider }),
		"llm.model":                  cardSet(func(s carder.Settings) any { return s.Model }),
		"llm.timeout_s":              cardSet(func(s carder.Settings) any { return s.Timeout.Seconds() }),
		"llm.max_card_chars":         cardSet(func(s carder.Settings) any { return float64(s.MaxCardChars) }),
		"llm.price_in_usd_per_mtok":  cardSet(func(s carder.Settings) any { return s.PriceIn }),
		"llm.price_out_usd_per_mtok": cardSet(func(s carder.Settings) any { return s.PriceOut }),
		"budget.daily_cards":         cardSet(func(s carder.Settings) any { return float64(s.Limits.Cards) }),
		"budget.daily_usd":           cardSet(func(s carder.Settings) any { return s.Limits.USD }),
		"search.top_k":               searchSet(func(s search.Settings) any { return float64(s.TopK) }),
		"search.half_life_days":      searchSet(func(s search.Settings) any { return float64(s.HalfLifeDays) }),
		"cc.idle_minutes":            ccSet(func(s claudecode.Settings) any { return float64(s.IdleMinutes) }),
		"cc.min_user_turns":          ccSet(func(s claudecode.Settings) any { return float64(s.MinUserTurns) }),
		"cc.min_chars":               ccSet(func(s claudecode.Settings) any { return float64(s.MinChars) }),
		"cc.run_min_tool_calls":      ccSet(func(s claudecode.Settings) any { return float64(s.RunMinToolCalls) }),
		"cc.run_min_minutes":         ccSet(func(s claudecode.Settings) any { return float64(s.RunMinMinutes) }),
		"contradict.max_pairs":       contradictSet("contradict.max_pairs", 3, 0, 10),
		"contradict.daily_usd":       contradictSet("contradict.daily_usd", 0.20, 0, 100),
		"quality.thin_chars":         qualitySet(func(c quality.Config) any { return float64(c.ThinChars) }),
		"quality.dup_threshold_pct":  qualitySet(func(c quality.Config) any { return float64(c.DupThresholdPct) }),
		"quality.unused_days":        contradictSet("quality.unused_days", 30, 1, 3650),
		"quality.worst_limit":        contradictSet("quality.worst_limit", 20, 1, 200),
		"search.feedback_wrong_pct":  searchSet(func(s search.Settings) any { return float64(s.FeedbackWrongPct) }),
		"search.feedback_useful_pct": searchSet(func(s search.Settings) any { return float64(s.FeedbackUsefulPct) }),
		"feedback.reason_max": func(ctx context.Context, st *store.Store) any {
			return float64(readFeedbackReasonMax(ctx, st))
		},
	}
}

// settingProbe is one JSON input of PATCH /settings and the value the reader
// must return after the normalized text of that input is stored.
type settingProbe struct {
	input json.RawMessage
	want  any
}

// probeString returns s as a JSON string.
func probeString(t *testing.T, s string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal %q: %v", s, err)
	}

	return b
}

// probesFor returns the edge inputs for one registry entry: min and max of a
// number (and -0 and 0.0 for a float with minimum 0), every allowed value of
// an enum, the shortest and longest text and a text with outer spaces.
//
// @created-by T049
// @modified-by T055
func probesFor(t *testing.T, spec api.SettingSpec) []settingProbe {
	t.Helper()
	switch spec.Type {
	case "int", "float":
		out := make([]settingProbe, 0, 4)
		for _, n := range []float64{spec.Min, spec.Max} {
			out = append(out, settingProbe{input: json.RawMessage(strconv.FormatFloat(n, 'f', -1, 64)), want: n})
		}
		if spec.Type == "float" && spec.Min == 0 {
			out = append(out,
				settingProbe{input: json.RawMessage(`-0`), want: 0.0},
				settingProbe{input: json.RawMessage(`-0.00`), want: 0.0},
				settingProbe{input: json.RawMessage(`0.0`), want: 0.0},
			)
		}

		return out
	case "enum":
		out := make([]settingProbe, 0, len(spec.Values))
		for _, v := range spec.Values {
			out = append(out, settingProbe{input: probeString(t, v), want: v})
		}

		return out
	case "text":
		short := strings.Repeat("a", int(spec.Min))
		long := strings.Repeat("b", int(spec.Max))

		return []settingProbe{
			{input: probeString(t, short), want: short},
			{input: probeString(t, long), want: long},
			{input: probeString(t, " x "), want: "x"},
		}
	default:
		t.Fatalf("setting %s: unknown type %q", spec.Key, spec.Type)

		return nil
	}
}

// defaultWant converts the registry default text to the type a reader returns.
func defaultWant(t *testing.T, spec api.SettingSpec) any {
	t.Helper()
	if spec.Type == "int" || spec.Type == "float" {
		f, err := strconv.ParseFloat(spec.Default, 64)
		if err != nil {
			t.Fatalf("setting %s: default %q is not a number: %v", spec.Key, spec.Default, err)
		}

		return f
	}

	return spec.Default
}

// openDriftStore opens an empty read-write store in a temporary folder.
func openDriftStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), config.StorePath(t.TempDir()), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	return st
}

// TestSettingsRegistryMatchesReaders feeds edge inputs of every registry key
// (min and max, -0 of a float, outer spaces of a text, each allowed value)
// through api.NormalizeSetting, stores its output and checks that the
// production reader returns the normalized value, not its default. It also
// checks that the reader default equals the registry default when the key is
// not stored.
//
// @created-by T049
// @modified-by T055
// @spec FR-022, FR-023
func TestSettingsRegistryMatchesReaders(t *testing.T) {
	specs := api.SettingSpecs()
	readers := settingReaders()
	if len(specs) != len(readers) {
		t.Fatalf("registry has %d keys, the drift test has %d readers", len(specs), len(readers))
	}

	for _, spec := range specs {
		read, ok := readers[spec.Key]
		if !ok {
			t.Errorf("registry key %s has no reader in the drift test", spec.Key)
			continue
		}

		t.Run(spec.Key+"/default", func(t *testing.T) {
			st := openDriftStore(t)
			if got, want := read(t.Context(), st), defaultWant(t, spec); got != want {
				t.Errorf("reader default = %v, registry default = %v", got, want)
			}
		})

		for _, p := range probesFor(t, spec) {
			name := fmt.Sprintf("%s/%.20s", spec.Key, p.input)
			t.Run(name, func(t *testing.T) {
				stored, err := api.NormalizeSetting(spec.Key, p.input)
				if err != nil {
					t.Fatalf("NormalizeSetting rejected the edge input: %v", err)
				}
				st := openDriftStore(t)
				if err := st.SetSetting(t.Context(), spec.Key, stored); err != nil {
					t.Fatalf("SetSetting: %v", err)
				}
				if got := read(t.Context(), st); got != p.want {
					t.Errorf("reader returned %v after storing %q, want %v (reader fell back to its default or its range differs from the registry)",
						got, stored, p.want)
				}
			})
		}
	}
}
