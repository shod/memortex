package app

// Tests for the Phase 8 review fixes of the markdown source (spec 031): the limits reach the
// collector, config problems are reported, and watch_failed is raised and cleared.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/markdown"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// TestMarkdownLimitsReachTheCollector checks that markdown.max_file_bytes and
// markdown.max_segment_chars of the config reach the config_json of the source row, so the
// collector skips a big file with md_too_large and splits a long file at its "##" sections.
//
// @spec FR-007
func TestMarkdownLimitsReachTheCollector(t *testing.T) {
	env := newMdLifeEnv(t)
	root := mdLifeRoot(t)

	big := strings.Repeat("word ", 400) // 2,000 bytes, above the low limit below
	if err := os.WriteFile(filepath.Join(root, "big.md"), []byte("# Big\n\n"+big+"\n"), 0o600); err != nil {
		t.Fatalf("write big: %v", err)
	}

	long := "# Long\n\nintro\n\n## One\n\n" + strings.Repeat("alpha ", 40) +
		"\n\n## Two\n\n" + strings.Repeat("beta ", 40) + "\n\n## Three\n\n" + strings.Repeat("gamma ", 40) + "\n"
	if err := os.WriteFile(filepath.Join(root, "long.md"), []byte(long), 0o600); err != nil {
		t.Fatalf("write long: %v", err)
	}

	cfg := mdLifeConfig(t, map[string]string{"notes": root})
	cfg.MarkdownMaxFileBytes = 1500
	cfg.MarkdownMaxSegmentChars = 300

	rows := env.start(t, cfg)

	var rc markdownRowConfig
	if err := json.Unmarshal([]byte(rows["notes"].ConfigJSON), &rc); err != nil {
		t.Fatalf("config_json: %v", err)
	}

	if rc.MaxFileBytes != 1500 || rc.MaxSegmentChars != 300 {
		t.Fatalf("config_json limits = %d, %d, want 1500, 300", rc.MaxFileBytes, rc.MaxSegmentChars)
	}

	r := env.run(t, env.job(t, cfg, rows["notes"]))

	if r.ItemsNew != 1 {
		t.Errorf("ItemsNew = %d, want 1 (the big file is skipped)", r.ItemsNew)
	}

	if r.SegmentsNew < 2 {
		t.Errorf("SegmentsNew = %d, want at least 2 (the long file is split)", r.SegmentsNew)
	}

	warns, err := env.st.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("list warnings: %v", err)
	}

	if got := warningKinds(warns, rows["notes"].ID); !containsString(got, "md_too_large") {
		t.Errorf("warnings = %v, want md_too_large", got)
	}
}

// warningKinds returns the kinds of the warnings of one source.
func warningKinds(warns []store.SourceWarning, sourceID int64) []string {
	var out []string

	for _, w := range warns {
		if w.SourceID == sourceID {
			out = append(out, w.Kind)
		}
	}

	return out
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}

	return false
}

// mdProblemConfig returns a config with no valid entry and two reported problems.
func mdProblemConfig(t *testing.T) config.Config {
	t.Helper()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")

	return config.Config{
		DataDir:    t.TempDir(),
		ConfigPath: cfgPath,
		MarkdownProblems: []*config.Error{
			{Path: cfgPath, Line: 12, Column: 5, Msg: `markdown.sources[0].namespace must be "personal", "team" or "work"`},
			{Path: cfgPath, Line: 20, Column: 9, Msg: "markdown.sources[1].path must be absolute"},
		},
	}
}

// TestMarkdownConfigProblemsAreLogged checks that every markdown config problem is logged at
// warn level with the file, the line and the column.
//
// @spec FR-007
func TestMarkdownConfigProblemsAreLogged(t *testing.T) {
	var buf bytes.Buffer

	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := mdProblemConfig(t)

	logMarkdownProblems(logger, cfg)

	out := buf.String()
	for _, p := range cfg.MarkdownProblems {
		want := fmt.Sprintf("config.toml:%d:%d", p.Line, p.Column)
		if !strings.Contains(out, want) {
			t.Errorf("log has no %q:\n%s", want, out)
		}
	}

	if !strings.Contains(out, "level=WARN") {
		t.Errorf("log is not at warn level:\n%s", out)
	}
}

// TestStatusShowsMarkdownConfigProblems checks that the status report and the status text show
// every markdown config problem, also when there is no store yet.
//
// @spec FR-007
func TestStatusShowsMarkdownConfigProblems(t *testing.T) {
	cfg := mdProblemConfig(t)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}

	if len(r.ConfigProblems) != 2 {
		t.Fatalf("ConfigProblems = %v, want 2", r.ConfigProblems)
	}

	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}

	for _, p := range cfg.MarkdownProblems {
		want := fmt.Sprintf("! config error: %s:%d:%d: %s", p.Path, p.Line, p.Column, p.Msg)
		if !strings.Contains(buf.String(), want) {
			t.Errorf("status text has no %q:\n%s", want, buf.String())
		}
	}

	js, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if !strings.Contains(string(js), `"config_problems"`) {
		t.Errorf("status JSON has no config_problems: %s", js)
	}
}

// TestStatusWithoutMarkdownProblemsHasNoLine checks that a clean config adds nothing.
//
// @spec FR-007
func TestStatusWithoutMarkdownProblemsHasNoLine(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}

	var buf bytes.Buffer
	if err := r.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}

	if strings.Contains(buf.String(), "config error") || len(r.ConfigProblems) != 0 {
		t.Errorf("clean config shows a problem:\n%s", buf.String())
	}
}

// TestMarkdownBrokenEntryIsDisabledAndReported checks the rule of FR-007: an entry that is now
// broken is left out, so its row is disabled; the problem is reported in the status.
//
// @spec FR-007
func TestMarkdownBrokenEntryIsDisabledAndReported(t *testing.T) {
	env := newMdLifeEnv(t)
	root := mdLifeRoot(t)

	good := mdLifeConfig(t, map[string]string{"notes": root})
	if rows := env.start(t, good); !rows["notes"].Enabled {
		t.Fatal("the valid entry has no enabled row")
	}

	broken := mdProblemConfig(t)
	broken.DataDir = good.DataDir

	rows := env.start(t, broken)
	if rows["notes"].Enabled {
		t.Error("the row of the broken entry is still enabled")
	}

	if got := markdownProblemTexts(broken); len(got) != 2 {
		t.Errorf("problems = %v, want 2", got)
	}
}

// mdFakeTrigger records the scheduler requests of the error handler.
type mdFakeTrigger struct {
	mu   sync.Mutex
	reqs []scheduler.Trigger
	ids  []int64
}

func (f *mdFakeTrigger) TriggerWith(id int64, trig scheduler.Trigger) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.ids = append(f.ids, id)
	f.reqs = append(f.reqs, trig)
}

// mdWatchEnv is a source with one note, a set and its job.
type mdWatchEnv struct {
	env *mdLifeEnv
	set *markdownSet
	row store.Source
	job scheduler.Job
	cfg config.Config
}

func newMdWatchEnv(t *testing.T) *mdWatchEnv {
	t.Helper()

	env := newMdLifeEnv(t)
	root := mdLifeRoot(t)
	mdLifeWrite(t, root, "a.md", "zqwatchone")

	cfg := mdLifeConfig(t, map[string]string{"notes": root})
	rows := env.start(t, cfg)
	set := newMarkdownSet(env.st, cfg, slog.New(slog.DiscardHandler))

	job, err := set.factory()(rows["notes"])
	if err != nil {
		t.Fatalf("factory: %v", err)
	}

	return &mdWatchEnv{env: env, set: set, row: rows["notes"], job: job, cfg: cfg}
}

func (w *mdWatchEnv) hasWatchFailed(t *testing.T) bool {
	t.Helper()

	warns, err := w.env.st.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("list warnings: %v", err)
	}

	return containsString(warningKinds(warns, w.row.ID), markdownWatchFailed)
}

func (w *mdWatchEnv) handler(t *testing.T, trig markdownTrigger) func(error) {
	t.Helper()

	return markdownErrorHandler(t.Context(), w.env.st, trig, w.set, slog.New(slog.DiscardHandler), w.row.ID)
}

// TestMarkdownWatchErrorRaisesWarningAndAsksFullRun checks that EVERY watcher error (not only
// an overflow) raises watch_failed and asks for a full run.
//
// @spec FR-013
func TestMarkdownWatchErrorRaisesWarningAndAsksFullRun(t *testing.T) {
	for name, cause := range map[string]error{
		"overflow":    markdown.ErrEventOverflow,
		"other error": errors.New("windows buffer assumed larger than it is"),
	} {
		t.Run(name, func(t *testing.T) {
			w := newMdWatchEnv(t)
			trig := &mdFakeTrigger{}

			w.handler(t, trig)(cause)

			if !w.hasWatchFailed(t) {
				t.Error("watch_failed was not raised")
			}

			if len(trig.reqs) != 1 || trig.reqs[0] != scheduler.TriggerManual || trig.ids[0] != w.row.ID {
				t.Errorf("requests = %v for %v, want one manual full run of source %d", trig.reqs, trig.ids, w.row.ID)
			}
		})
	}
}

// TestMarkdownWatchFailedClearedByFullPass checks the cycle: warning raised, a dirty pass keeps
// it, the next successful full pass clears it.
//
// @spec FR-013
func TestMarkdownWatchFailedClearedByFullPass(t *testing.T) {
	w := newMdWatchEnv(t)

	w.handler(t, &mdFakeTrigger{})(markdown.ErrEventOverflow)

	if !w.hasWatchFailed(t) {
		t.Fatal("watch_failed was not raised")
	}

	if _, err := w.job.Run(t.Context(), scheduler.TriggerWatcher); err != nil {
		t.Fatalf("dirty run: %v", err)
	}

	if !w.hasWatchFailed(t) {
		t.Fatal("a dirty pass cleared watch_failed; only a full pass may")
	}

	w.env.run(t, w.job)

	if w.hasWatchFailed(t) {
		t.Error("watch_failed is still there after a full pass")
	}
}

// TestMarkdownWatchFailedStaysWhileFolderNotWatched checks that a folder that cannot be
// watched keeps the warning through full passes, until a watcher start adds every watch.
//
// @spec FR-013
func TestMarkdownWatchFailedStaysWhileFolderNotWatched(t *testing.T) {
	w := newMdWatchEnv(t)

	w.handler(t, &mdFakeTrigger{})(fmt.Errorf("%w: x: denied", markdown.ErrWatchFolder))
	w.env.run(t, w.job)

	if !w.hasWatchFailed(t) {
		t.Fatal("a full pass cleared watch_failed while a folder is not watched")
	}

	w.set.markWatchStarted(w.row.ID)
	w.env.run(t, w.job)

	if w.hasWatchFailed(t) {
		t.Error("watch_failed is still there after the watcher watched every folder")
	}
}

// TestMarkdownFullPassThatBeganBeforeTheErrorDoesNotClear checks that a pass that started
// before the last watcher error does not clear the warning: it may have missed the lost events.
//
// @spec FR-013
func TestMarkdownFullPassThatBeganBeforeTheErrorDoesNotClear(t *testing.T) {
	w := newMdWatchEnv(t)
	started := w.env.clk.Now()

	w.set.markWatchError(w.row.ID, false, started.Add(1))

	if w.set.canClearWatch(w.row.ID, started) {
		t.Error("canClearWatch = true for a pass that began before the error")
	}

	if !w.set.canClearWatch(w.row.ID, started.Add(2)) {
		t.Error("canClearWatch = false for a pass that began after the error")
	}
}
