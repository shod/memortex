package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// internalWriteTimeRe matches the wall-clock write time of an internal source line.
//
// @created-by T005
var internalWriteTimeRe = regexp.MustCompile(`last write \d{4}-\d\d-\d\dT[\d:]+Z,`)

// seedCollectorsOffStatus builds the status store of seedStatusStore and gives
// its Claude Code source "alpha" an active warning and an incomplete backfill.
//
// @created-by T021
// @spec FR-009
func seedCollectorsOffStatus(t *testing.T) config.Config {
	t.Helper()
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	seedBackfill(t, cfg, 3, 2)
	seedWarnings(t, cfg, "alpha", store.SourceWarning{
		Kind: "retention", Message: "old files", RaisedAt: time.Date(2026, 11, 5, 18, 0, 0, 0, time.UTC),
	})
	return cfg
}

// addStatusSource adds one more enabled source to the store of cfg.
//
// @created-by T021
// @spec FR-009
func addStatusSource(t *testing.T, cfg config.Config, kind, name string) {
	t.Helper()
	s, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.UpsertSource(t.Context(), store.Source{Kind: kind, Name: name, Enabled: true, SyncIntervalS: 900}); err != nil {
		t.Fatal(err)
	}
}

// sourcesBlock returns the "sources:" section of the status text: the header and
// all lines up to the autostart line.
//
// @created-by T021
// @spec FR-009
func sourcesBlock(t *testing.T, text string) string {
	t.Helper()
	_, rest, ok := strings.Cut(text, "\nsources:\n")
	if !ok {
		t.Fatalf("no sources section:\n%s", text)
	}
	block, _, ok := strings.Cut(rest, "autostart:")
	if !ok {
		t.Fatalf("no autostart line:\n%s", text)
	}
	return "sources:\n" + block
}

// buildReport builds the status report of cfg without a running daemon.
//
// @created-by T021
// @spec FR-009
func buildReport(t *testing.T, cfg config.Config) StatusReport {
	t.Helper()
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	return r
}

// TestStatusNoSwitchKeepsOldForm checks that with all switches on the JSON and
// the text of the sources are the same as before the switches existed.
//
// @created-by T021
// @modified-by T005
// @spec FR-009
func TestStatusNoSwitchKeepsOldForm(t *testing.T) {
	cfg := seedCollectorsOffStatus(t)
	r := buildReport(t, cfg)

	// The manual sources are internal now. Their write time is the wall clock of the seed, so
	// it is checked and cleared before the exact comparison.
	for i := range r.Sources {
		if r.Sources[i].Internal && r.Sources[i].Cards > 0 {
			if r.Sources[i].LastWriteAt == nil {
				t.Errorf("source %s: last_write_at is nil, want a time", r.Sources[i].Name)
			}
			r.Sources[i].LastWriteAt = nil
		}
	}
	got, err := json.Marshal(r.Sources)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":1,"name":"alpha","kind":"claude_code","enabled":true,"interval_s":300,` +
		`"last_sync_at":"2026-11-03T10:00:00Z","last_status":"partial","backfill":{"processed":3,"total":5},` +
		`"warnings":[{"kind":"retention","message":"old files","raised_at":"2026-11-05T18:00:00Z"}]},` +
		`{"id":2,"name":"beta","kind":"manual","enabled":false,"interval_s":900,"warnings":[],"internal":true},` +
		`{"id":3,"name":"storetest","kind":"manual","enabled":true,"interval_s":900,"warnings":[],"internal":true,"cards":1}]`
	if string(got) != want {
		t.Errorf("sources JSON:\n got %s\nwant %s", got, want)
	}
	text := statusText(t, cfg)
	wantText := "sources:\n" +
		"  alpha                claude_code  enabled  every 300s, last sync 2026-11-03T10:00:00Z (partial)\n" +
		"  backfill: 3 of 5 sessions processed\n" +
		"  warning retention: old files\n" +
		"  beta                 manual       internal last write never, 0 cards\n" +
		"  storetest            manual       internal last write <time>, 1 cards\n"
	if block := internalWriteTimeRe.ReplaceAllString(sourcesBlock(t, text), "last write <time>,"); block != wantText {
		t.Errorf("sources text:\n got %q\nwant %q", block, wantText)
	}
	for _, out := range []string{text, reportJSONString(t, r)} {
		for _, word := range []string{"collectors_off", "disabled_by_config", "disabled (config)", "stored:"} {
			if strings.Contains(out, word) {
				t.Errorf("output with no switch holds %q:\n%s", word, out)
			}
		}
	}
}

// TestStatusNoSwitchEmptyStoreHasNoSection checks that with all switches on and
// no store the report has no sources section and no new field.
//
// @created-by T021
// @spec FR-009
func TestStatusNoSwitchEmptyStoreHasNoSection(t *testing.T) {
	cfg := statusConfig(t)
	r := buildReport(t, cfg)
	if r.CollectorsOff != nil {
		t.Errorf("collectors_off = %+v, want nil", r.CollectorsOff)
	}
	if text := statusText(t, cfg); strings.Contains(text, "sources:") {
		t.Errorf("text must have no sources section:\n%s", text)
	}
	if out := reportJSONString(t, r); strings.Contains(out, "collectors_off") {
		t.Errorf("JSON must not hold collectors_off:\n%s", out)
	}
}

// TestStatusOffSource checks the report of an off collector with stored rows: the
// sources are marked, their warnings, backfill and last status are left out, the
// last sync time stays and the stored counts are listed.
//
// @created-by T021
// @modified-by T005
// @spec FR-009
func TestStatusOffSource(t *testing.T) {
	cfg := seedCollectorsOffStatus(t)
	addStatusSource(t, cfg, "codex", "gamma")
	addStatusSource(t, cfg, "claude_code", "delta")
	seedWarnings(t, cfg, "gamma", store.SourceWarning{Kind: "format", Message: "odd line"})
	cfg.Collectors = config.Collectors{ClaudeCodeOff: true}

	r := buildReport(t, cfg)
	byName := map[string]SourceStatus{}
	for _, s := range r.Sources {
		byName[s.Name] = s
	}
	alpha := byName["alpha"]
	if !alpha.DisabledByConfig || !alpha.Enabled {
		t.Errorf("alpha = %+v, want disabled_by_config and the stored enabled value", alpha)
	}
	if alpha.LastStatus != "" || alpha.Backfill != nil || alpha.Warnings == nil || len(alpha.Warnings) != 0 {
		t.Errorf("alpha = %+v, want no last status, no backfill and empty warnings", alpha)
	}
	finished := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	if alpha.LastSyncAt == nil || !alpha.LastSyncAt.Equal(finished) {
		t.Errorf("alpha last_sync_at = %v, want %v", alpha.LastSyncAt, finished)
	}
	if gamma := byName["gamma"]; gamma.DisabledByConfig || len(gamma.Warnings) != 1 {
		t.Errorf("gamma = %+v, want an unchanged source with its warning", gamma)
	}
	want := []apiproto.CollectorOff{{Kind: "claude_code", Sources: 2, Sessions: 1, Segments: 2, Cards: 0, Waiting: 1}}
	if !slices.Equal(r.CollectorsOff, want) {
		t.Errorf("collectors_off = %+v, want %+v", r.CollectorsOff, want)
	}

	out := reportJSONString(t, r)
	for _, part := range []string{`"disabled_by_config": true`, `"collectors_off": [`, `"waiting": 1`} {
		if !strings.Contains(out, part) {
			t.Errorf("JSON lacks %q:\n%s", part, out)
		}
	}
	for _, part := range []string{"old files", `"backfill"`, "partial"} {
		if strings.Contains(out, part) {
			t.Errorf("JSON of an off source holds %q:\n%s", part, out)
		}
	}

	// The stored line stands once, after the last source of the kind.
	wantText := "sources:\n" +
		"  alpha                claude_code  disabled (config) every 300s, last sync 2026-11-03T10:00:00Z (-)\n" +
		"  beta                 manual       internal last write never, 0 cards\n" +
		"  storetest            manual       internal last write <time>, 1 cards\n" +
		"  gamma                codex        enabled  every 900s, last sync never (-)\n" +
		"  warning format: odd line\n" +
		"  delta                claude_code  disabled (config) every 900s, last sync never (-)\n" +
		"  stored: 1 sessions, 2 segments, 0 cards, 1 waiting\n"
	if block := internalWriteTimeRe.ReplaceAllString(sourcesBlock(t, statusText(t, cfg)), "last write <time>,"); block != wantText {
		t.Errorf("sources text:\n got %q\nwant %q", block, wantText)
	}

	// No stored row changed: with the switch on again the report is complete.
	cfg.Collectors = config.Collectors{}
	for _, s := range buildReport(t, cfg).Sources {
		if s.Name == "alpha" && (s.LastStatus != "partial" || s.Backfill == nil || len(s.Warnings) != 1) {
			t.Errorf("alpha after the switch is on = %+v, want the stored status, backfill and warning", s)
		}
	}
}

// TestStatusOffCountsHiddenInTeamOnly checks FR-025 for the block collectors_off of the status
// report, which also feeds GET /status: in team-only mode with an allowlist state that is not ok,
// the stored counts are zero. The off kind and the number of its sources stay.
//
// @spec FR-025
// @spec 042-agent-collector-switch/FR-009
func TestStatusOffCountsHiddenInTeamOnly(t *testing.T) {
	hidden := apiproto.CollectorOff{Kind: "claude_code", Sources: 1}
	full := apiproto.CollectorOff{Kind: "claude_code", Sources: 1, Sessions: 1, Segments: 2, Waiting: 1}
	cases := []struct {
		name  string
		state string // "" leaves the fresh store (state none)
		mode  string
		want  apiproto.CollectorOff
	}{
		{"team-only none", "", instanceModeTeamOnly, hidden},
		{"team-only invalid", "invalid", instanceModeTeamOnly, hidden},
		{"team-only ok", "ok", instanceModeTeamOnly, full},
		{"normal none", "", "", full},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := seedCollectorsOffStatus(t)
			cfg.Collectors = config.Collectors{ClaudeCodeOff: true}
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

			got := buildReport(t, cfg).CollectorsOff
			if want := []apiproto.CollectorOff{tc.want}; !slices.Equal(got, want) {
				t.Errorf("collectors_off = %+v, want %+v", got, want)
			}
		})
	}
}

// TestStatusOffKindWithoutSource checks that an off kind with no source row gets
// an entry with zero counts and one line, also when the store has no source.
//
// @created-by T021
// @spec FR-009
func TestStatusOffKindWithoutSource(t *testing.T) {
	cfg := statusConfig(t)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	seedEmptyStore(t, config.StorePath(cfg.DataDir))
	cfg.Collectors = config.Collectors{CodexOff: true, CursorOff: true}

	r := buildReport(t, cfg)
	want := []apiproto.CollectorOff{{Kind: "codex"}, {Kind: "cursor"}}
	if !r.StorePresent || !slices.Equal(r.CollectorsOff, want) {
		t.Errorf("store_present = %v, collectors_off = %+v, want %+v", r.StorePresent, r.CollectorsOff, want)
	}
	wantText := "sources:\n" +
		"  -                    codex        disabled (config) no source yet\n" +
		"  -                    cursor       disabled (config) no source yet\n"
	if block := internalWriteTimeRe.ReplaceAllString(sourcesBlock(t, statusText(t, cfg)), "last write <time>,"); block != wantText {
		t.Errorf("sources text:\n got %q\nwant %q", block, wantText)
	}
}

// TestStatusOffKindWithoutStore checks that without a store the report lists the
// off kinds with zero counts, prints them without counts and creates nothing.
//
// @created-by T021
// @spec FR-009
func TestStatusOffKindWithoutStore(t *testing.T) {
	cfg := statusConfig(t)
	cfg.Collectors = config.Collectors{ClaudeCodeOff: true}

	r := buildReport(t, cfg)
	want := []apiproto.CollectorOff{{Kind: "claude_code"}}
	if r.StorePresent || !slices.Equal(r.CollectorsOff, want) {
		t.Errorf("store_present = %v, collectors_off = %+v, want %+v", r.StorePresent, r.CollectorsOff, want)
	}
	list, _ := reportJSON(t, r)["collectors_off"].([]any)
	if len(list) != 1 {
		t.Fatalf("collectors_off JSON = %#v, want one entry", list)
	}
	entry, _ := list[0].(map[string]any)
	if entry["kind"] != "claude_code" || entry["sources"] != float64(0) || entry["waiting"] != float64(0) {
		t.Errorf("collectors_off entry = %#v, want zero counts", entry)
	}
	wantText := "sources:\n  -                    claude_code  disabled (config) no source yet\n"
	if block := internalWriteTimeRe.ReplaceAllString(sourcesBlock(t, statusText(t, cfg)), "last write <time>,"); block != wantText {
		t.Errorf("sources text:\n got %q\nwant %q", block, wantText)
	}
	if _, err := os.Stat(cfg.DataDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the status created the data folder: %v", err)
	}
}

// TestStatusAPICollectorsOff checks that GET /status carries the block and holds
// no warning of a source of an off kind.
//
// @created-by T021
// @spec FR-009
func TestStatusAPICollectorsOff(t *testing.T) {
	cfg := seedCollectorsOffStatus(t)
	addStatusSource(t, cfg, "codex", "gamma")
	seedWarnings(t, cfg, "gamma", store.SourceWarning{Kind: "format", Message: "odd line"})
	source := statusSource{cfg: cfg, started: time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)}

	st, err := source.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.CollectorsOff != nil || len(st.Warnings) != 2 {
		t.Errorf("no switch: collectors_off = %+v, warnings = %+v", st.CollectorsOff, st.Warnings)
	}

	source.cfg.Collectors = config.Collectors{ClaudeCodeOff: true, CursorOff: true}
	st, err = source.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	want := []apiproto.CollectorOff{
		{Kind: "claude_code", Sources: 1, Sessions: 1, Segments: 2, Cards: 0, Waiting: 1},
		{Kind: "cursor"},
	}
	if !slices.Equal(st.CollectorsOff, want) {
		t.Errorf("collectors_off = %+v, want %+v", st.CollectorsOff, want)
	}
	if len(st.Warnings) != 1 || st.Warnings[0].Source != "gamma" {
		t.Errorf("warnings = %+v, want only the warning of gamma", st.Warnings)
	}
}
