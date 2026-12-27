package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeProbe is a LockProbe that reports a fixed lock state.
//
// @created-by T017
// @spec FR-004
type fakeProbe struct{ held bool }

func (p fakeProbe) Held(string) (bool, error) { return p.held, nil }

// fakeAutostart is an AutostartStatus that reports fixed autostart info.
//
// @created-by T017
// @spec FR-004
type fakeAutostart struct{ info AutostartInfo }

func (a fakeAutostart) Status() (AutostartInfo, error) { return a.info, nil }

// testAutostart reports an installed autostart record with an existing target.
//
// @created-by T017
// @spec FR-004
var testAutostart = fakeAutostart{AutostartInfo{Supported: true, Installed: true, Command: `"C:\bd.exe" run`, TargetExists: true}}

// statusConfig returns a Config whose data folder does not exist yet.
//
// @created-by T017
// @spec FR-004
func statusConfig(t *testing.T) config.Config {
	t.Helper()
	root := t.TempDir()
	return config.Config{ConfigPath: filepath.Join(root, "config.toml"), DataDir: filepath.Join(root, "data")}
}

// seedStatusStore creates the store in cfg.DataDir with two sources, one finished
// sync run, one pending and one failed segment and one card. It returns the
// finish time of the sync run.
//
// @created-by T017
// @spec FR-004
func seedStatusStore(t *testing.T, cfg config.Config) time.Time {
	t.Helper()
	ctx := t.Context()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	srcA, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "alpha", Enabled: true, SyncIntervalS: 300})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "beta", Enabled: false, SyncIntervalS: 900}); err != nil {
		t.Fatal(err)
	}
	finished := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	runID, err := s.StartSyncRun(ctx, srcA, "timer")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSyncRun(ctx, store.SyncRun{ID: runID, Status: "partial", FinishedAt: &finished}); err != nil {
		t.Fatal(err)
	}
	itemID, err := s.CreateItem(ctx, store.Item{SourceID: srcA, ExternalID: "s1", Kind: "session", OccurredAt: finished})
	if err != nil {
		t.Fatal(err)
	}
	for i, st := range []string{"pending", "failed"} {
		_, err := s.CreateSegment(ctx, store.Segment{
			ItemID: itemID, Seq: i + 1, Text: "text", ContentHash: "h-" + st,
			StartedAt: finished, EndedAt: finished, Status: st,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	storetest.SeedCards(t, s, []store.Card{{Type: "note", Title: "t", Summary: "s", Importance: 2}})
	return finished
}

// writeRunJSON writes a run.json file directly, without WriteRunInfo.
//
// @created-by T017
// @spec FR-004
func writeRunJSON(t *testing.T, cfg config.Config, started time.Time) {
	t.Helper()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ri := RunInfo{PID: 4242, StartedAt: started, Version: "1.2.3", Exe: "bd.exe", DataDir: cfg.DataDir}
	data, err := json.Marshal(ri)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "run.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// reportJSON writes r as JSON and decodes it into a generic map.
//
// @created-by T017
// @spec FR-004
func reportJSON(t *testing.T, r StatusReport) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	if err := r.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	return m
}

// sortedKeys returns the keys of m in sorted order.
//
// @created-by T017
// @spec FR-004
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestBuildStatusNoStore checks that a missing store gives no counters, no new
// data folder and the exact JSON key set without store fields.
//
// @created-by T017
// @spec FR-004
func TestBuildStatusNoStore(t *testing.T) {
	cfg := statusConfig(t)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if r.StorePresent || r.Running {
		t.Errorf("StorePresent=%v Running=%v, want both false", r.StorePresent, r.Running)
	}
	if r.CardsTotal != nil || r.QueuePending != nil || r.QueueFailed != nil || r.SchemaVersion != nil || len(r.Sources) != 0 {
		t.Errorf("store counters must be omitted: %+v", r)
	}
	if _, err := os.Stat(cfg.DataDir); !os.IsNotExist(err) {
		t.Errorf("data folder must not be created, Stat err = %v", err)
	}
	m := reportJSON(t, r)
	want := []string{"autostart", "config_path", "data_dir", "exchange", "log_path", "mcp_failures", "paused", "running", "store_path", "store_present"}
	if got := sortedKeys(m); !slices.Equal(got, want) {
		t.Errorf("JSON keys = %v, want %v", got, want)
	}
	if m["store_present"] != false || m["running"] != false {
		t.Errorf("store_present/running = %v/%v", m["store_present"], m["running"])
	}
}

// TestBuildStatusWithStore checks the store counters, the sources and the
// exact JSON key set for a seeded store.
//
// @created-by T017
// @spec FR-004
func TestBuildStatusWithStore(t *testing.T) {
	cfg := statusConfig(t)
	finished := seedStatusStore(t, cfg)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if !r.StorePresent || r.CardsTotal == nil || *r.CardsTotal != 1 {
		t.Fatalf("StorePresent=%v CardsTotal=%v, want true/1", r.StorePresent, r.CardsTotal)
	}
	if r.QueuePending == nil || *r.QueuePending != 1 || r.QueueFailed == nil || *r.QueueFailed != 1 {
		t.Errorf("queue pending/failed = %v/%v, want 1/1", r.QueuePending, r.QueueFailed)
	}
	if r.SchemaVersion == nil || *r.SchemaVersion != store.SchemaVersion {
		t.Errorf("SchemaVersion = %v, want %d", r.SchemaVersion, store.SchemaVersion)
	}
	if r.LastSyncAt == nil || !r.LastSyncAt.Equal(finished) {
		t.Errorf("LastSyncAt = %v, want %v", r.LastSyncAt, finished)
	}
	byName := map[string]SourceStatus{}
	for _, s := range r.Sources {
		byName[s.Name] = s
	}
	a, ok := byName["alpha"]
	if !ok {
		t.Fatalf("source alpha missing: %+v", r.Sources)
	}
	if a.Kind != "claude_code" || !a.Enabled || a.IntervalS != 300 || a.LastStatus != "partial" ||
		a.LastSyncAt == nil || !a.LastSyncAt.Equal(finished) {
		t.Errorf("alpha = %+v", a)
	}
	if b := byName["beta"]; b.Enabled || b.LastSyncAt != nil || b.LastStatus != "" {
		t.Errorf("beta = %+v, want disabled with no sync", b)
	}

	m := reportJSON(t, r)
	want := []string{
		"autostart", "carder", "cards_total", "config_path", "data_dir", "exchange", "last_sync_at", "log_path", "mcp_failures", "paused",
		"queue_failed", "queue_pending", "running", "schema_version", "scope", "sources", "store_path", "store_present",
	}
	if got := sortedKeys(m); !slices.Equal(got, want) {
		t.Errorf("JSON keys = %v, want %v", got, want)
	}
	srcs, _ := m["sources"].([]any)
	if len(srcs) == 0 {
		t.Fatal("sources empty in JSON")
	}
	for _, s := range srcs {
		sm, _ := s.(map[string]any)
		if sm["name"] != "alpha" {
			continue
		}
		wantSrc := []string{"enabled", "id", "interval_s", "kind", "last_status", "last_sync_at", "name", "warnings"}
		if got := sortedKeys(sm); !slices.Equal(got, wantSrc) {
			t.Errorf("source keys = %v, want %v", got, wantSrc)
		}
	}
	au, _ := m["autostart"].(map[string]any)
	if got, wantAu := sortedKeys(au), []string{"command", "installed", "supported", "target_exists"}; !slices.Equal(got, wantAu) {
		t.Errorf("autostart keys = %v, want %v", got, wantAu)
	}
}

// TestBuildStatusRunning checks that a held lock adds pid, started_at and
// version from run.json.
//
// @created-by T017
// @spec FR-004
func TestBuildStatusRunning(t *testing.T) {
	cfg := statusConfig(t)
	started := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	writeRunJSON(t, cfg, started)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: true}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if !r.Running || r.PID != 4242 || r.Version != "1.2.3" || r.StartedAt == nil || !r.StartedAt.Equal(started) {
		t.Errorf("report = %+v, want running pid 4242 version 1.2.3 started %v", r, started)
	}
	m := reportJSON(t, r)
	for _, k := range []string{"pid", "started_at", "version"} {
		if _, ok := m[k]; !ok {
			t.Errorf("JSON key %q missing while running", k)
		}
	}
	if m["pid"] != float64(4242) || m["running"] != true {
		t.Errorf("pid/running = %v/%v", m["pid"], m["running"])
	}
}

// TestBuildStatusStaleRunInfo checks that run.json with a free lock means not running.
//
// @created-by T017
// @spec FR-004
func TestBuildStatusStaleRunInfo(t *testing.T) {
	cfg := statusConfig(t)
	writeRunJSON(t, cfg, time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC))
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if r.Running || r.PID != 0 || r.StartedAt != nil {
		t.Errorf("stale run.json with a free lock must mean not running: %+v", r)
	}
}

// TestStatusReportWriteText checks the main lines of the text report.
//
// @created-by T017
// @spec FR-004
func TestStatusReportWriteText(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	writeRunJSON(t, cfg, time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC))
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: true}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := strings.Join(strings.Fields(buf.String()), " ") // collapse alignment padding
	for _, want := range []string{"running: true", "pid: 4242", "store_present: true", "cards_total: 1", "alpha"} {
		if !strings.Contains(out, want) {
			t.Errorf("text output lacks %q:\n%s", want, out)
		}
	}
}

// TestBuildStatusFreshStore checks that a present store with no sources and no
// sync runs still writes last_sync_at as null and sources as [] in JSON.
//
// @created-by T017
// @spec FR-004
func TestBuildStatusFreshStore(t *testing.T) {
	cfg := statusConfig(t)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if !r.StorePresent || r.LastSyncAt != nil || len(r.Sources) != 0 {
		t.Fatalf("StorePresent=%v LastSyncAt=%v Sources=%v, want true/nil/empty", r.StorePresent, r.LastSyncAt, r.Sources)
	}

	m := reportJSON(t, r)
	want := []string{
		"autostart", "carder", "cards_total", "config_path", "data_dir", "exchange", "last_sync_at", "log_path", "mcp_failures", "paused",
		"queue_failed", "queue_pending", "running", "schema_version", "scope", "sources", "store_path", "store_present",
	}
	if got := sortedKeys(m); !slices.Equal(got, want) {
		t.Errorf("JSON keys = %v, want %v", got, want)
	}
	if v, ok := m["last_sync_at"]; !ok || v != nil {
		t.Errorf("last_sync_at = %v (present %v), want null", v, ok)
	}
	if srcs, ok := m["sources"].([]any); !ok || len(srcs) != 0 {
		t.Errorf("sources = %#v, want []", m["sources"])
	}
}

// TestStatusReportWriteTextAligned checks that every key: value line has its
// value in the same column, including the longest key autostart_command.
//
// @created-by T017
// @spec FR-004
func TestStatusReportWriteTextAligned(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	col := -1
	for ln := range strings.SplitSeq(strings.TrimRight(buf.String(), "\n"), "\n") {
		if strings.HasPrefix(ln, " ") || strings.HasSuffix(ln, ":") {
			continue // the sources block
		}
		key, rest, ok := strings.Cut(ln, ":")
		if !ok {
			t.Fatalf("line without key: %q", ln)
		}
		c := len(key) + 1 + len(rest) - len(strings.TrimLeft(rest, " "))
		if col == -1 {
			col = c
		} else if c != col {
			t.Errorf("value column of %q = %d, want %d:\n%s", key, c, col, buf.String())
		}
	}
	if !strings.Contains(buf.String(), "autostart_command: ") {
		t.Errorf("text output lacks autostart_command:\n%s", buf.String())
	}
}

// seedBackfill adds source files to the claude_code source "alpha" of the seeded
// store: processed files have an mtime, the others are only discovered.
//
// @created-by T032
// @spec FR-026
func seedBackfill(t *testing.T, cfg config.Config, processed, discovered int) {
	t.Helper()
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	sources, err := s.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var srcID int64
	for _, src := range sources {
		if src.Name == "alpha" {
			srcID = src.ID
		}
	}
	mt := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	for i := range processed + discovered {
		f := store.SourceFile{SourceID: srcID, Path: "/f" + strconv.Itoa(i) + ".jsonl"}
		if i < processed {
			f.MTime = &mt
		}
		if _, err := s.UpsertSourceFile(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBuildStatusBackfillWhileIncomplete checks that backfill is reported in JSON
// and text while processed < total, and only for the source that has files.
//
// @created-by T032
// @spec FR-026
func TestBuildStatusBackfillWhileIncomplete(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	seedBackfill(t, cfg, 3, 2)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	m := reportJSON(t, r)
	srcs, _ := m["sources"].([]any)
	byName := map[string]map[string]any{}
	for _, v := range srcs {
		src, _ := v.(map[string]any)
		name, _ := src["name"].(string)
		byName[name] = src
	}
	alpha := byName["alpha"]
	bf, _ := alpha["backfill"].(map[string]any)
	if bf["processed"] != float64(3) || bf["total"] != float64(5) {
		t.Errorf("alpha backfill = %#v, want processed 3 total 5", alpha["backfill"])
	}
	if beta, ok := byName["beta"]; !ok {
		t.Error("source beta missing")
	} else if _, has := beta["backfill"]; has {
		t.Errorf("beta has no files, backfill must be absent: %#v", beta)
	}

	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if want := "  backfill: 3 of 5 sessions processed\n"; !strings.Contains(buf.String(), want) {
		t.Errorf("text output lacks %q:\n%s", want, buf.String())
	}
}

// TestBuildStatusBackfillDone checks that backfill is absent once processed == total.
//
// @created-by T032
// @spec FR-026
func TestBuildStatusBackfillDone(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	seedBackfill(t, cfg, 4, 0)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	for _, s := range r.Sources {
		if s.Backfill != nil {
			t.Errorf("source %s: backfill = %+v, want nil", s.Name, s.Backfill)
		}
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if strings.Contains(buf.String(), "backfill") {
		t.Errorf("text output must not mention backfill:\n%s", buf.String())
	}
	if strings.Contains(reportJSONString(t, r), "backfill") {
		t.Error("JSON must not mention backfill")
	}
}

// reportJSONString returns the JSON text of r.
//
// @created-by T032
// @spec FR-026
func reportJSONString(t *testing.T, r StatusReport) string {
	t.Helper()
	var buf bytes.Buffer
	if err := r.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	return buf.String()
}

// seedWarnings raises the given warnings on the source with the given name.
//
// @created-by T042
// @spec FR-023
func seedWarnings(t *testing.T, cfg config.Config, source string, warnings ...store.SourceWarning) {
	t.Helper()
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	sources, err := s.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range sources {
		if src.Name != source {
			continue
		}
		for _, w := range warnings {
			w.SourceID = src.ID
			if err := s.RaiseWarning(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	t.Fatalf("source %q not found", source)
}

// TestBuildStatusWarningsJSON checks that warnings is an empty array when a
// source has none, and lists kind, message and raised_at when it has some.
//
// @created-by T042
// @spec FR-023
func TestBuildStatusWarningsJSON(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	raised := time.Date(2026, 11, 5, 18, 59, 0, 0, time.UTC)
	msg := `cleanupPeriodDays is missing or < 365 for root C:\Users\me\.claude\projects`
	seedWarnings(t, cfg, "alpha", store.SourceWarning{Kind: "retention", Message: msg, RaisedAt: raised})

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	m := reportJSON(t, r)
	srcs, _ := m["sources"].([]any)
	if len(srcs) == 0 {
		t.Fatal("no sources in report")
	}
	for _, v := range srcs {
		src, _ := v.(map[string]any)
		name, _ := src["name"].(string)
		ws, ok := src["warnings"].([]any)
		if !ok {
			t.Fatalf("source %s: warnings = %#v, want an array", name, src["warnings"])
		}
		if name != "alpha" {
			if len(ws) != 0 {
				t.Errorf("source %s: warnings = %#v, want []", name, ws)
			}
			continue
		}
		if len(ws) != 1 {
			t.Fatalf("alpha warnings = %#v, want 1", ws)
		}
		w, _ := ws[0].(map[string]any)
		if got := sortedKeys(w); !slices.Equal(got, []string{"kind", "message", "raised_at"}) {
			t.Errorf("warning keys = %v", got)
		}
		if w["kind"] != "retention" || w["message"] != msg || w["raised_at"] != "2026-11-05T18:59:00Z" {
			t.Errorf("warning = %#v", w)
		}
	}
	if !strings.Contains(reportJSONString(t, r), `"warnings": []`) {
		t.Error("JSON must hold \"warnings\": [] for a source without warnings")
	}
}

// TestBuildStatusWarningsText checks that the text form has one
// "warning <kind>: <message>" line per warning, ordered by kind.
//
// @created-by T042
// @spec FR-023
func TestBuildStatusWarningsText(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	raised := time.Date(2026, 11, 5, 18, 59, 0, 0, time.UTC)
	seedWarnings(t, cfg, "alpha",
		store.SourceWarning{Kind: "retention", Message: "retention is low for root /r", RaisedAt: raised},
		store.SourceWarning{Kind: "format", Message: "many lines are not recognized", RaisedAt: raised},
	)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := buf.String()
	want := "  warning format: many lines are not recognized\n  warning retention: retention is low for root /r\n"
	if !strings.Contains(out, want) {
		t.Errorf("text output lacks %q:\n%s", want, out)
	}
	if n := strings.Count(out, "warning "); n != 2 {
		t.Errorf("text output has %d warning lines, want 2:\n%s", n, out)
	}
}

// TestBuildStatusNoWarningsText checks that the text form has no warning line
// when no source has a warning.
//
// @created-by T042
// @spec FR-023
func TestBuildStatusNoWarningsText(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if strings.Contains(buf.String(), "warning") {
		t.Errorf("text output must not mention warnings:\n%s", buf.String())
	}
}

// TestBuildStatusProfileMissingWarning checks that a profile_missing warning
// raised on the profile source shows in the text form and in the JSON form.
//
// @created-by T029
// @spec FR-062
func TestBuildStatusProfileMissingWarning(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	ctx := t.Context()
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureProfileSource(ctx, st); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	raised := time.Date(2026, 11, 5, 18, 59, 0, 0, time.UTC)
	msg := "profile file not found: /home/me/profile.md"
	seedWarnings(t, cfg, profileName, store.SourceWarning{Kind: "profile_missing", Message: msg, RaisedAt: raised})

	r, err := BuildStatus(ctx, cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}

	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "  warning profile_missing: "+msg+"\n") {
		t.Errorf("text output lacks the profile_missing warning:\n%s", out)
	}
	if i, j := strings.Index(out, "profile"), strings.Index(out, "warning profile_missing"); i < 0 || j < i {
		t.Errorf("warning must follow the profile source line:\n%s", out)
	}

	m := reportJSON(t, r)
	srcs, _ := m["sources"].([]any)
	found := false
	for _, v := range srcs {
		src, _ := v.(map[string]any)
		if src["name"] != profileName {
			continue
		}
		found = true
		ws, _ := src["warnings"].([]any)
		if len(ws) != 1 {
			t.Fatalf("profile warnings = %#v, want 1", ws)
		}
		w, _ := ws[0].(map[string]any)
		if w["kind"] != "profile_missing" || w["message"] != msg || w["raised_at"] != "2026-11-05T18:59:00Z" {
			t.Errorf("warning = %#v", w)
		}
	}
	if !found {
		t.Fatalf("source %q not in JSON report", profileName)
	}
}

// Secret texts of the carder status tests: they must never reach the output.
const (
	carderSecretSegment = "SECRET-SEGMENT-TEXT-35"
	carderSecretCard    = "SECRET-CARD-TEXT-35"
)

// seedCarderStatus seeds the status store plus a carder state row, the settings
// and two llm_calls rows of the current budget day (5 cards, $0.4123, 2 calls).
// It also stores a segment and a card with secret texts.
//
// @created-by T035
// @spec FR-025
func seedCarderStatus(t *testing.T, cfg config.Config, state store.CarderState) {
	t.Helper()
	seedStatusStore(t, cfg)
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	for k, v := range map[string]string{
		"llm.provider": "claude-cli", "llm.model": "haiku",
		"budget.daily_cards": "300", "budget.daily_usd": "1.00",
	} {
		if err := s.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetCarderState(ctx, state); err != nil {
		t.Fatal(err)
	}

	srcs, err := s.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	itemID, err := s.CreateItem(ctx, store.Item{SourceID: srcs[0].ID, ExternalID: "carder-35", Kind: "session", OccurredAt: at})
	if err != nil {
		t.Fatal(err)
	}
	segID, err := s.CreateSegment(ctx, store.Segment{
		ItemID: itemID, Seq: 1, Text: carderSecretSegment, ContentHash: "h-carder-35",
		StartedAt: at, EndedAt: at, Status: "pending",
	})
	if err != nil {
		t.Fatal(err)
	}
	day := queue.BudgetDay(at, time.Local)
	call := func(cards int, cost float64) store.LLMCall {
		return store.LLMCall{
			BatchID: segID, ItemID: &itemID, Attempt: 1, Provider: "claude-cli", Model: "haiku",
			PromptVersion: 1, Outcome: "cards", Cards: cards, CostUSD: cost,
			StartedAt: at.Add(-time.Second), EndedAt: at, BudgetDay: day,
		}
	}
	seg := store.Segment{ID: segID, ItemID: itemID, Seq: 1, Text: carderSecretSegment, StartedAt: at, EndedAt: at}
	_, err = s.ApplyCardResult(ctx, store.CardResult{
		Batch: store.Batch{ID: segID, ItemID: itemID, Mode: "dialog", Segments: []store.Segment{seg}},
		Cards: []store.CardInput{{Card: store.Card{
			Type: "note", Title: carderSecretCard, Summary: carderSecretCard + " summary", Importance: 2,
			Keywords: "k", Questions: "q?", AtomsJSON: "[]", AtomsText: "",
		}}},
		Calls: []store.LLMCall{call(3, 0.25), call(2, 0.1623)},
	})
	if err != nil {
		t.Fatalf("seed llm_calls: %v", err)
	}
}

// pausedBudgetState is a paused_budget carder state with a fixed resume time.
//
// @created-by T035
func pausedBudgetState() (store.CarderState, time.Time) {
	resume := time.Date(2026, 11, 6, 23, 0, 0, 0, time.UTC)
	return store.CarderState{
		State: "paused_budget", Reason: "daily card limit reached (300)", ResumeAt: &resume,
		Provider: "claude-cli", Model: "haiku",
	}, resume
}

// textValue returns the trimmed value of the line that starts with key, or "".
//
// @created-by T035
func textValue(text, key string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if rest, ok := strings.CutPrefix(line, key); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// TestBuildStatusCarderJSON checks the carder object of contracts/status-output.md.
//
// @created-by T035
// @spec FR-025
func TestBuildStatusCarderJSON(t *testing.T) {
	cfg := statusConfig(t)
	state, resume := pausedBudgetState()
	seedCarderStatus(t, cfg, state)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	m := reportJSON(t, r)
	c, ok := m["carder"].(map[string]any)
	if !ok {
		t.Fatalf("carder object missing; keys: %v", sortedKeys(m))
	}
	want := map[string]any{
		"state": "paused_budget", "reason": "daily card limit reached (300)",
		"provider": "claude-cli", "model": "haiku",
		"resume_at": resume.In(time.Local).Format(time.RFC3339),
	}
	for k, v := range want {
		if c[k] != v {
			t.Errorf("carder.%s = %v, want %v", k, c[k], v)
		}
	}
	q, _ := c["queue"].(map[string]any)
	wantQ := map[string]any{"pending": 1.0, "processing": 0.0, "failed": 1.0, "failed_final": 1.0}
	for k, v := range wantQ {
		if q[k] != v {
			t.Errorf("carder.queue.%s = %v, want %v", k, q[k], v)
		}
	}
	today, _ := c["today"].(map[string]any)
	if day := queue.BudgetDay(time.Now(), time.Local); today["day"] != day {
		t.Errorf("carder.today.day = %v, want %v", today["day"], day)
	}
	if today["cards"] != 5.0 || today["calls"] != 2.0 {
		t.Errorf("carder.today = %v, want cards 5, calls 2", today)
	}
	if cost, _ := today["cost_usd"].(float64); cost < 0.4122 || cost > 0.4124 {
		t.Errorf("carder.today.cost_usd = %v, want 0.4123", today["cost_usd"])
	}
	lim, _ := c["limits"].(map[string]any)
	if lim["daily_cards"] != 300.0 || lim["daily_usd"] != 1.0 {
		t.Errorf("carder.limits = %v, want daily_cards 300, daily_usd 1", lim)
	}
}

// TestBuildStatusCarderResumeOnlyWhenPaused checks that resume_at and reason are
// omitted for a working carder, and that a store without a state row reads idle.
//
// @created-by T035
// @spec FR-025
func TestBuildStatusCarderResumeOnlyWhenPaused(t *testing.T) {
	cfg := statusConfig(t)
	seedCarderStatus(t, cfg, store.CarderState{State: "working", Provider: "claude-cli", Model: "haiku"})
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	c, ok := reportJSON(t, r)["carder"].(map[string]any)
	if !ok {
		t.Fatal("carder object missing")
	}
	if c["state"] != "working" {
		t.Errorf("state = %v, want working", c["state"])
	}
	for _, k := range []string{"resume_at", "reason"} {
		if _, has := c[k]; has {
			t.Errorf("carder.%s present for a working carder, want omitted", k)
		}
	}

	idle := statusConfig(t)
	seedStatusStore(t, idle)
	r, err = BuildStatus(t.Context(), idle, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	c, ok = reportJSON(t, r)["carder"].(map[string]any)
	if !ok || c["state"] != "idle" {
		t.Errorf("carder without a state row = %v, want state idle", c)
	}
}

// TestBuildStatusNoCarderWithoutStore checks that a missing store gives no carder object.
//
// @created-by T035
// @spec FR-025
func TestBuildStatusNoCarderWithoutStore(t *testing.T) {
	r, err := BuildStatus(t.Context(), statusConfig(t), fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if _, has := reportJSON(t, r)["carder"]; has {
		t.Error("carder object present without a store")
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"carder:", "provider:", "queue:", "today:"} {
		if textValue(buf.String(), key) != "" {
			t.Errorf("text has a %s line without a store", key)
		}
	}
}

// TestStatusReportCarderText checks the four carder lines of the text report.
//
// @created-by T035
// @spec FR-025
func TestStatusReportCarderText(t *testing.T) {
	cfg := statusConfig(t)
	state, resume := pausedBudgetState()
	seedCarderStatus(t, cfg, state)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	want := map[string]string{
		"carder:":   "paused (budget) until " + resume.In(time.Local).Format("2006-01-02 15:04") + " — daily card limit reached (300)",
		"provider:": "claude-cli / haiku",
		"queue:":    "1 pending, 0 processing, 1 failed (1 final)",
		"today:":    "5 cards, $0.4123, 2 calls (limits: 300 cards, $1.00)",
	}
	for key, v := range want {
		if got := textValue(text, key); got != v {
			t.Errorf("%s line = %q, want %q", key, got, v)
		}
	}
}

// TestStatusCarderOutputHasNoTexts checks that neither the JSON nor the text
// report shows segment text or card text.
//
// @created-by T035
// @spec FR-025
func TestStatusCarderOutputHasNoTexts(t *testing.T) {
	cfg := statusConfig(t)
	state, _ := pausedBudgetState()
	seedCarderStatus(t, cfg, state)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var js, tx bytes.Buffer
	if err := r.WriteJSON(&js); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteText(&tx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js.String(), `"carder"`) {
		t.Fatal("carder object missing, so the no-text check proves nothing")
	}
	for _, out := range []string{js.String(), tx.String()} {
		for _, secret := range []string{carderSecretSegment, carderSecretCard} {
			if strings.Contains(out, secret) {
				t.Errorf("output contains %q", secret)
			}
		}
	}
}

// TestAPIStatusSourceFillsLogDir checks that GET /status reports the log folder.
//
// @created-by T023
// @spec FR-024
func TestAPIStatusSourceFillsLogDir(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	src := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Dir(config.LogPath(cfg.DataDir))
	if st.LogDir != want {
		t.Errorf("LogDir = %q, want %q", st.LogDir, want)
	}
}

// seedMCPFailures creates the store of seedStatusStore and inserts the given
// failure rows with direct SQL, so the test does not depend on AddMCPFailure.
//
// @created-by T051
// @spec FR-052
func seedMCPFailures(t *testing.T, cfg config.Config, rows ...store.MCPFailure) {
	t.Helper()
	seedStatusStore(t, cfg)
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, r := range rows {
		_, err := db.ExecContext(t.Context(),
			"INSERT INTO mcp_failures (tool, error, failed_at) VALUES (?, ?, ?)",
			r.Tool, r.Error, r.FailedAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			t.Fatalf("insert mcp_failures: %v", err)
		}
	}
}

// TestBuildStatusMCPFailuresText checks the text line with one failure in the
// last 24 hours and one older failure, while the daemon does not run.
//
// @created-by T051
// @spec FR-052
func TestBuildStatusMCPFailuresText(t *testing.T) {
	cfg := statusConfig(t)
	recent := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	seedMCPFailures(t, cfg,
		store.MCPFailure{Tool: "search_context", Error: "invalid limit: must be 1-50", FailedAt: recent},
		store.MCPFailure{Tool: "old_tool", Error: "old error", FailedAt: time.Now().Add(-30 * time.Hour)},
	)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if r.Running {
		t.Fatal("report says running, want daemon not running")
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	want := "1 · last: search_context at " +
		recent.In(time.Local).Format("2006-01-02 15:04") + " — invalid limit: must be 1-50"
	got := textValue(buf.String(), "MCP failures (24 h):")
	if got != want {
		t.Errorf("MCP failures line value = %q, want %q\n%s", got, want, buf.String())
	}
}

// TestMCPFailuresTextOneLine checks that a stored error with CR, LF or a tab
// gives one line in the CLI status text.
//
// @created-by T056
// @spec FR-052
func TestMCPFailuresTextOneLine(t *testing.T) {
	at := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	got := mcpFailuresText(apiproto.MCPFailures{Count24h: 1, Last: &apiproto.MCPFailureReport{
		Tool: "se\narch", At: apiproto.Time{Time: at}, Error: "bad\r\nlimit\tvalue\n",
	}})
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("text %q holds a line break or a tab", got)
	}
	want := "1 · last: se arch at " + at.In(time.Local).Format("2006-01-02 15:04") + " — bad limit value"
	if got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
}

// TestBuildStatusMCPFailuresJSON checks the mcp_failures object of the JSON report.
//
// @created-by T051
// @spec FR-052
func TestBuildStatusMCPFailuresJSON(t *testing.T) {
	cfg := statusConfig(t)
	recent := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	seedMCPFailures(t, cfg,
		store.MCPFailure{Tool: "search_context", Error: "invalid limit: must be 1-50", FailedAt: recent},
		store.MCPFailure{Tool: "old_tool", Error: "old error", FailedAt: time.Now().Add(-30 * time.Hour)},
	)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	m := reportJSON(t, r)
	f, ok := m["mcp_failures"].(map[string]any)
	if !ok {
		t.Fatalf("mcp_failures object missing; keys: %v", sortedKeys(m))
	}
	if f["count_24h"] != float64(1) {
		t.Errorf("count_24h = %v, want 1", f["count_24h"])
	}
	last, ok := f["last"].(map[string]any)
	if !ok {
		t.Fatalf("mcp_failures.last missing: %v", f)
	}
	want := map[string]any{
		"tool": "search_context", "error": "invalid limit: must be 1-50",
		"at": recent.Format(time.RFC3339Nano),
	}
	for k, v := range want {
		if last[k] != v {
			t.Errorf("mcp_failures.last.%s = %v, want %v", k, last[k], v)
		}
	}
}

// TestBuildStatusMCPFailuresNone checks the line and the JSON when no failure is stored.
//
// @created-by T051
// @spec FR-052
func TestBuildStatusMCPFailuresNone(t *testing.T) {
	cfg := statusConfig(t)
	seedMCPFailures(t, cfg)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if got := textValue(buf.String(), "MCP failures (24 h):"); got != "0" {
		t.Errorf("MCP failures line value = %q, want %q\n%s", got, "0", buf.String())
	}
	f, ok := reportJSON(t, r)["mcp_failures"].(map[string]any)
	if !ok {
		t.Fatal("mcp_failures object missing")
	}
	if f["count_24h"] != float64(0) {
		t.Errorf("count_24h = %v, want 0", f["count_24h"])
	}
	if _, has := f["last"]; has {
		t.Errorf("mcp_failures.last present with no failures: %v", f)
	}
}

// seedExchangeStatus seeds the exchange state: the instance file, one finished
// run and two warnings. It returns the instance and the run finish time.
//
// @created-by T057
// @spec FR-017
func seedExchangeStatus(t *testing.T, cfg config.Config) (brainsync.Instance, time.Time) {
	t.Helper()
	seedStatusStore(t, cfg)
	inst, err := brainsync.LoadOrCreateInstance(cfg.DataDir, cfg.InstanceName)
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close() }()
	finished := time.Date(2026, 11, 13, 10, 15, 0, 0, time.UTC)
	err = s.SetExchangeState(ctx, store.ExchangeState{
		StartedAt: finished.Add(-2 * time.Second), FinishedAt: finished, Trigger: "timer", Status: "partial",
		Written: 3, Updated: 1, Removed: 0, TombstonesWritten: 1,
		Imported: 50, ImportUpdated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1,
	})
	if err != nil {
		t.Fatalf("SetExchangeState: %v", err)
	}
	err = s.ReplaceExchangeWarnings(ctx, []store.ExchangeWarning{
		{
			Folder: "cloudpc--01J000000000000000000000C2", RelPath: "cards/acme-b2c/a.md", Kind: "partial",
			Message: "partial file, will retry", RaisedAt: finished,
		},
		{
			Folder: "cloudpc--01J000000000000000000000C2", RelPath: "cards/acme-b2c/b.md", Kind: "bad_frontmatter",
			Message: "bad front matter", RaisedAt: finished,
		},
	}, nil)
	if err != nil {
		t.Fatalf("ReplaceExchangeWarnings: %v", err)
	}
	return inst, finished
}

// exchangeConfig returns a config with the exchange on and the instance name home-pc.
//
// @created-by T057
// @spec FR-017
func exchangeConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := statusConfig(t)
	cfg.SyncDir = t.TempDir()
	cfg.InstanceName = "home-pc"
	return cfg
}

// statusText builds the status of cfg without a running daemon and returns the text form.
//
// @created-by T057
func statusText(t *testing.T, cfg config.Config) string {
	t.Helper()
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	return buf.String()
}

// TestBuildStatusExchangeText checks the Exchange block of the status text
// (contracts/exchange-cli.md), with the daemon not running.
//
// @created-by T057
// @spec FR-017
func TestBuildStatusExchangeText(t *testing.T) {
	cfg := exchangeConfig(t)
	inst, finished := seedExchangeStatus(t, cfg)

	text := statusText(t, cfg)
	if got, want := textValue(text, "Exchange:"), "on (home-pc, "+inst.ID[:8]+"…)"; got != want {
		t.Errorf("Exchange line value = %q, want %q\n%s", got, want, text)
	}
	for _, want := range []string{
		"last run: " + finished.In(time.Local).Format("2006-01-02 15:04") + " (timer), partial",
		"export: written 3, updated 1, tombstones 1",
		"import: imported 50, updated 2, deleted 1, unchanged 940, skipped 4, failed 1",
		"warning: cloudpc--01J000000000000000000000C2/cards/acme-b2c/a.md: partial file, will retry",
		"warning: cloudpc--01J000000000000000000000C2/cards/acme-b2c/b.md: bad front matter",
	} {
		found := false
		for line := range strings.SplitSeq(text, "\n") {
			if strings.HasPrefix(line, "  ") && strings.TrimSpace(line) == want {
				found = true
			}
		}
		if !found {
			t.Errorf("no indented line %q in the status text:\n%s", want, text)
		}
	}
}

// TestBuildStatusExchangeOffText checks that the text says the exchange is off
// when sync.dir is not set.
//
// @created-by T057
// @spec FR-017
func TestBuildStatusExchangeOffText(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)

	text := statusText(t, cfg)
	if got, want := textValue(text, "Exchange:"), "off (sync.dir is not set)"; got != want {
		t.Errorf("Exchange line value = %q, want %q\n%s", got, want, text)
	}
}

// TestBuildStatusExchangeNoRunText checks the block of an enabled exchange that
// has not run yet: the header line and no run lines.
//
// @created-by T057
// @spec FR-017
func TestBuildStatusExchangeNoRunText(t *testing.T) {
	cfg := exchangeConfig(t)
	seedStatusStore(t, cfg)
	inst, err := brainsync.LoadOrCreateInstance(cfg.DataDir, cfg.InstanceName)
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}

	text := statusText(t, cfg)
	if got, want := textValue(text, "Exchange:"), "on (home-pc, "+inst.ID[:8]+"…)"; got != want {
		t.Errorf("Exchange line value = %q, want %q\n%s", got, want, text)
	}
	if strings.Contains(text, "last run:") {
		t.Errorf("last run line without a run:\n%s", text)
	}
}

// TestBuildStatusExchangeJSON checks the exchange object of the status JSON: the
// same shape as GET /status.
//
// @created-by T057
// @spec FR-017
func TestBuildStatusExchangeJSON(t *testing.T) {
	cfg := exchangeConfig(t)
	inst, _ := seedExchangeStatus(t, cfg)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	ex, ok := reportJSON(t, r)["exchange"].(map[string]any)
	if !ok {
		t.Fatalf("exchange object missing in the status JSON")
	}
	if ex["enabled"] != true {
		t.Errorf("exchange.enabled = %v, want true", ex["enabled"])
	}
	instance, _ := ex["instance"].(map[string]any)
	if instance["id"] != inst.ID || instance["name"] != "home-pc" {
		t.Errorf("exchange.instance = %v, want id %s and name home-pc", instance, inst.ID)
	}
	last, _ := ex["last_run"].(map[string]any)
	if last["status"] != "partial" || last["trigger"] != "timer" {
		t.Errorf("exchange.last_run = %v, want status partial and trigger timer", last)
	}
	if exp, _ := last["export"].(map[string]any); exp["written"] != float64(3) || exp["tombstones"] != float64(1) {
		t.Errorf("exchange.last_run.export = %v, want written 3 and tombstones 1", exp)
	}
	if imp, _ := last["import"].(map[string]any); imp["imported"] != float64(50) || imp["failed"] != float64(1) {
		t.Errorf("exchange.last_run.import = %v, want imported 50 and failed 1", imp)
	}
	ws, _ := ex["warnings"].([]any)
	if len(ws) != 2 {
		t.Fatalf("exchange.warnings = %v, want 2 items", ex["warnings"])
	}
	if w, _ := ws[0].(map[string]any); w["kind"] != "partial" || w["path"] != "cards/acme-b2c/a.md" {
		t.Errorf("exchange.warnings[0] = %v, want kind partial and path cards/acme-b2c/a.md", ws[0])
	}
}

// TestBuildStatusExchangeOffJSON checks that the status JSON has only
// enabled=false when sync.dir is not set.
//
// @created-by T057
// @spec FR-017
func TestBuildStatusExchangeOffJSON(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	ex, ok := reportJSON(t, r)["exchange"].(map[string]any)
	if !ok {
		t.Fatalf("exchange object missing in the status JSON")
	}
	if len(ex) != 1 || ex["enabled"] != false {
		t.Errorf("exchange = %v, want only enabled=false", ex)
	}
}

// TestBuildExchangeStatusExportProjects checks when ExportProjects is set.
//
// @created-by T017
// @spec FR-017
func TestBuildExchangeStatusExportProjects(t *testing.T) {
	inst := brainsync.Instance{ID: "01J000000000000000000000A1", Name: "home-pc"}
	cases := []struct {
		name    string
		syncDir string
		list    []string
		want    []string
	}{
		{"list", "sync", []string{"a", "b"}, []string{"a", "b"}},
		{"empty list", "sync", nil, nil},
		{"exchange off", "", []string{"a", "b"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildExchangeStatus(t.Context(), nil, c.syncDir, inst, c.list)
			if !slices.Equal(got.ExportProjects, c.want) || (c.want == nil && got.ExportProjects != nil) {
				t.Errorf("ExportProjects = %#v, want %#v", got.ExportProjects, c.want)
			}
		})
	}
}

// TestBuildStatusExportFilterText checks the export filter line of the offline
// status text: first detail line, "all projects", off, and one-line slugs.
//
// @created-by T017
// @spec FR-017
func TestBuildStatusExportFilterText(t *testing.T) {
	t.Run("list right after head", func(t *testing.T) {
		cfg := exchangeConfig(t)
		cfg.SyncExportProjects = []string{"a", "b"}
		seedStatusStore(t, cfg)
		lines := strings.Split(statusText(t, cfg), "\n")
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Exchange:") })
		if i < 0 || i+1 >= len(lines) || lines[i+1] != "  export filter: a, b" {
			t.Errorf("line after the Exchange head is not the filter line:\n%s", strings.Join(lines, "\n"))
		}
	})
	t.Run("all projects", func(t *testing.T) {
		cfg := exchangeConfig(t)
		seedStatusStore(t, cfg)
		if text := statusText(t, cfg); !strings.Contains(text, "\n  export filter: all projects\n") {
			t.Errorf("no 'all projects' filter line:\n%s", text)
		}
	})
	t.Run("exchange off", func(t *testing.T) {
		cfg := statusConfig(t)
		cfg.SyncExportProjects = []string{"a"}
		seedStatusStore(t, cfg)
		if text := statusText(t, cfg); strings.Contains(text, "export filter") {
			t.Errorf("filter line with the exchange off:\n%s", text)
		}
	})
	t.Run("line break in slug", func(t *testing.T) {
		cfg := exchangeConfig(t)
		cfg.SyncExportProjects = []string{"a\nb"}
		seedStatusStore(t, cfg)
		if text := statusText(t, cfg); !strings.Contains(text, "\n  export filter: a b\n") {
			t.Errorf("slug with a line break is not on one line:\n%s", text)
		}
	})
}

// TestBuildStatusExportFilterJSON checks the offline status JSON.
//
// @created-by T017
// @spec FR-017
func TestBuildStatusExportFilterJSON(t *testing.T) {
	cfg := exchangeConfig(t)
	cfg.SyncExportProjects = []string{"a", "b"}
	seedStatusStore(t, cfg)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if !slices.Equal(r.Exchange.ExportProjects, []string{"a", "b"}) {
		t.Errorf("ExportProjects = %v, want [a b]", r.Exchange.ExportProjects)
	}
}

// TestAPIStatusExportProjects checks the exchange object of GET /status.
//
// @created-by T017
// @spec FR-017
func TestAPIStatusExportProjects(t *testing.T) {
	cfg := exchangeConfig(t)
	cfg.SyncExportProjects = []string{"a", "b"}
	seedStatusStore(t, cfg)
	inst := brainsync.Instance{ID: "01J000000000000000000000A1", Name: "home-pc"}
	src := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now(), inst: inst}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Exchange == nil || !slices.Equal(st.Exchange.ExportProjects, []string{"a", "b"}) {
		t.Errorf("exchange = %+v, want ExportProjects [a b]", st.Exchange)
	}
	cfg.SyncExportProjects = nil
	src.cfg = cfg
	st, err = src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Exchange == nil || st.Exchange.ExportProjects != nil {
		t.Errorf("empty list: ExportProjects = %v, want nil", st.Exchange.ExportProjects)
	}
}

// TestQualityText checks the Quality line texts of contracts/cli.md.
//
// @created-by T020
// @spec FR-008
func TestQualityText(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *apiproto.Time { return &apiproto.Time{Time: now.Add(-d)} }
	cases := []struct {
		name string
		q    apiproto.QualityStatus
		want string
	}{
		{"never", apiproto.QualityStatus{Status: "never"}, "not built yet"},
		{
			"ok",
			apiproto.QualityStatus{Status: "ok", BuiltAt: at(12 * time.Minute), ThinPct: 7, DupGroups: 3, Unused: 41, Wrong: 2},
			"thin 7% · dup groups 3 · unused 41 · wrong 2 · built 12 min ago",
		},
		{
			"ok hours",
			apiproto.QualityStatus{Status: "ok", BuiltAt: at(5 * time.Hour)},
			"thin 0% · dup groups 0 · unused 0 · wrong 0 · built 5 h ago",
		},
		{"failed first build", apiproto.QualityStatus{Status: "failed"}, "last build failed"},
		{
			"failed with class",
			apiproto.QualityStatus{Status: "failed", ErrorClass: "store_read"},
			"last build failed (store_read)",
		},
		{
			"failed after good build",
			apiproto.QualityStatus{Status: "failed", ErrorClass: "store_write", BuiltAt: at(30 * time.Second), ThinPct: 1},
			"last build failed (store_write) · thin 1% · dup groups 0 · unused 0 · wrong 0 · built just now",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := qualityText(&c.q, now); got != c.want {
				t.Errorf("qualityText = %q, want %q", got, c.want)
			}
		})
	}
}

// TestWriteTextQualityLineAfterMCPFailures checks the position of the Quality
// line and that a report without quality data has no such line.
//
// @created-by T020
// @spec FR-008
func TestWriteTextQualityLineAfterMCPFailures(t *testing.T) {
	r := StatusReport{StorePresent: true, SchemaVersion: new(int), CardsTotal: new(int), QueuePending: new(int), QueueFailed: new(int)}
	var without bytes.Buffer
	if err := r.WriteText(&without); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if strings.Contains(without.String(), "Quality") {
		t.Errorf("text has a Quality line without data:\n%s", without.String())
	}
	r.Quality = &apiproto.QualityStatus{Status: "never"}
	var with bytes.Buffer
	if err := r.WriteText(&with); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	lines := strings.Split(with.String(), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "MCP failures (24 h)") {
			if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "Quality") || !strings.HasSuffix(lines[i+1], "not built yet") {
				t.Fatalf("line after MCP failures = %q, want the Quality line", lines[i+1])
			}
			return
		}
	}
	t.Fatalf("no MCP failures line:\n%s", with.String())
}

// TestBuildStatusReadsQuality checks that fillStoreStatus fills Quality from the
// store, and that status --json does not show it.
//
// @created-by T020
// @spec FR-008
func TestBuildStatusReadsQuality(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if r.Quality == nil || r.Quality.Status != "never" {
		t.Fatalf("Quality = %+v, want status never", r.Quality)
	}
	if _, has := reportJSON(t, r)["quality"]; has {
		t.Error("status --json shows quality, want text only (contracts/cli.md)")
	}
}

// seedCodexStatusStore creates a store with a claude_code source and a codex
// source. Each source has one finished sync run with its own counters, status
// and finish time. It returns the finish times of the claude_code and codex runs.
//
// @created-by T035
// @spec FR-022
func seedCodexStatusStore(t *testing.T, cfg config.Config) (claudeAt, codexAt time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	claudeAt = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	codexAt = time.Date(2026, 11, 3, 11, 30, 0, 0, time.UTC)
	runs := []struct {
		source store.Source
		run    store.SyncRun
	}{
		{
			store.Source{Kind: "claude_code", Name: "claude_code", Enabled: true, SyncIntervalS: 300},
			store.SyncRun{Status: "ok", FinishedAt: &claudeAt, ItemsSeen: 4, ItemsNew: 2, SegmentsNew: 5},
		},
		{
			store.Source{Kind: "codex", Name: "codex", Enabled: true, SyncIntervalS: 120},
			store.SyncRun{
				Status: "partial", FinishedAt: &codexAt, ItemsSeen: 7, ItemsNew: 3, ItemsUpdated: 1,
				SegmentsNew: 9, SegmentsSkipped: 2, LinesTotal: 100, ParseErrors: 30,
			},
		},
	}
	for _, r := range runs {
		id, err := s.UpsertSource(ctx, r.source)
		if err != nil {
			t.Fatal(err)
		}
		runID, err := s.StartSyncRun(ctx, id, "timer")
		if err != nil {
			t.Fatal(err)
		}
		r.run.ID = runID
		if err := s.FinishSyncRun(ctx, r.run); err != nil {
			t.Fatal(err)
		}
	}
	return claudeAt, codexAt
}

// TestBuildStatusCodexSourceNextToClaudeCode checks that a synced codex source
// shows in the status report next to claude_code, with its own last sync, last
// status and warning, and that the warning is not attached to claude_code.
//
// @created-by T035
// @spec FR-022
func TestBuildStatusCodexSourceNextToClaudeCode(t *testing.T) {
	cfg := statusConfig(t)
	claudeAt, codexAt := seedCodexStatusStore(t, cfg)
	raised := time.Date(2026, 11, 3, 11, 31, 0, 0, time.UTC)
	seedWarnings(t, cfg, "codex", store.SourceWarning{Kind: "format", Message: "many lines are not recognized", RaisedAt: raised})

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}

	// Structured report.
	bySource := map[string]SourceStatus{}
	for _, s := range r.Sources {
		bySource[s.Name] = s
	}
	cc, okC := bySource["claude_code"]
	cx, okX := bySource["codex"]
	if !okC || !okX {
		t.Fatalf("sources = %+v, want claude_code and codex", r.Sources)
	}
	if cx.Kind != "codex" || !cx.Enabled || cx.IntervalS != 120 {
		t.Errorf("codex source = %+v", cx)
	}
	if cx.LastSyncAt == nil || !cx.LastSyncAt.Equal(codexAt) || cx.LastStatus != "partial" {
		t.Errorf("codex last sync = %v (%q), want %v (partial)", cx.LastSyncAt, cx.LastStatus, codexAt)
	}
	if cc.LastSyncAt == nil || !cc.LastSyncAt.Equal(claudeAt) || cc.LastStatus != "ok" {
		t.Errorf("claude_code last sync = %v (%q), want %v (ok)", cc.LastSyncAt, cc.LastStatus, claudeAt)
	}
	if len(cx.Warnings) != 1 || cx.Warnings[0].Kind != "format" || cx.Warnings[0].Message != "many lines are not recognized" {
		t.Errorf("codex warnings = %+v, want one format warning", cx.Warnings)
	}
	if len(cc.Warnings) != 0 {
		t.Errorf("claude_code warnings = %+v, want none", cc.Warnings)
	}

	// JSON report.
	m := reportJSON(t, r)
	srcs, _ := m["sources"].([]any)
	var jsonNames []string
	for _, v := range srcs {
		src, _ := v.(map[string]any)
		name, _ := src["name"].(string)
		jsonNames = append(jsonNames, name)
		ws, _ := src["warnings"].([]any)
		if name == "codex" && len(ws) != 1 {
			t.Errorf("JSON codex warnings = %#v, want 1", ws)
		}
		if name == "claude_code" && len(ws) != 0 {
			t.Errorf("JSON claude_code warnings = %#v, want []", ws)
		}
	}
	if !slices.Contains(jsonNames, "codex") || !slices.Contains(jsonNames, "claude_code") {
		t.Errorf("JSON source names = %v", jsonNames)
	}

	// Text report: the codex line, then its warning, after the claude_code line.
	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := buf.String()
	lines := strings.Split(out, "\n")
	ccLine, cxLine := -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "  claude_code ") && ccLine < 0:
			ccLine = i
		case strings.HasPrefix(l, "  codex ") && cxLine < 0:
			cxLine = i
		}
	}
	if ccLine < 0 || cxLine < 0 {
		t.Fatalf("text lacks a claude_code or codex source line:\n%s", out)
	}
	if !strings.Contains(lines[cxLine], "codex") || !strings.Contains(lines[cxLine], "every 120s") ||
		!strings.Contains(lines[cxLine], "(partial)") {
		t.Errorf("codex line = %q", lines[cxLine])
	}
	if !strings.Contains(lines[ccLine], "(ok)") {
		t.Errorf("claude_code line = %q", lines[ccLine])
	}
	wantWarn := "  warning format: many lines are not recognized"
	if cxLine+1 >= len(lines) || lines[cxLine+1] != wantWarn {
		t.Errorf("line after the codex line = %q, want %q", lines[min(cxLine+1, len(lines)-1)], wantWarn)
	}
	if strings.Count(out, "warning ") != 1 {
		t.Errorf("text output has %d warning lines, want 1:\n%s", strings.Count(out, "warning "), out)
	}
	if ccLine+1 < len(lines) && strings.Contains(lines[ccLine+1], "warning") {
		t.Errorf("a warning follows the claude_code line: %q", lines[ccLine+1])
	}
}
