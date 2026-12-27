package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sync"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/collector/codex"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// Default claude_code source row (contracts/source-config.md).
const (
	claudeCodeKind = "claude_code"
	claudeCodeName = "claude-code"
)

// ensureClaudeCodeSource creates the default claude_code source row when no
// source of that kind exists. An existing row stays unchanged.
//
// @created-by T021
// @spec FR-001
func ensureClaudeCodeSource(ctx context.Context, st *store.Store) error {
	_, _, err := st.EnsureSource(ctx, store.Source{
		Kind:       claudeCodeKind,
		Name:       claudeCodeName,
		Enabled:    true,
		ConfigJSON: claudecode.DefaultConfigJSON(runtime.GOOS),
	})
	if err != nil {
		return fmt.Errorf("ensure claude_code source: %w", err)
	}
	return nil
}

// Default codex source row (specs/013-more-agent-collectors/contracts/source-config.md).
const (
	codexKind = "codex"
	codexName = "codex"
)

// ensureCodexSource creates the default codex source row when no source of
// that kind exists. An existing row stays unchanged.
//
// @created-by T020
// @spec FR-001
// @spec FR-002
func ensureCodexSource(ctx context.Context, st *store.Store) error {
	_, _, err := st.EnsureSource(ctx, store.Source{
		Kind:       codexKind,
		Name:       codexName,
		Enabled:    true,
		ConfigJSON: codex.DefaultConfigJSON,
	})
	if err != nil {
		return fmt.Errorf("ensure codex source: %w", err)
	}
	return nil
}

// codexSet owns one Collector per codex source, so the scheduler job of a
// source always uses the same instance. It takes the shared options (probe,
// wake function and team-only gate) from the claude_code set, so both agents
// follow the same scope rules.
//
// @created-by T020
// @modified-by T020
// @spec FR-001
// @spec FR-020
type codexSet struct {
	cc *claudeCodeSet

	mu   sync.Mutex
	byID map[int64]*claudecode.Collector
}

// newCodexSet makes an empty set over the claude_code set that shares its options.
//
// @created-by T020
func newCodexSet(cc *claudeCodeSet) *codexSet {
	return &codexSet{cc: cc, byID: map[int64]*claudecode.Collector{}}
}

// collector returns the Collector of the source. It builds it on the first call
// and returns the same instance after that. A bad source config becomes a
// JobError of kind "config" with a safe text.
//
// @created-by T020
// @spec FR-001
// @spec FR-020
func (s *codexSet) collector(src store.Source) (*claudecode.Collector, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byID[src.ID]; ok {
		return c, nil
	}
	s.cc.mu.Lock()
	opts := s.cc.baseOptions(src)
	s.cc.mu.Unlock()
	c, err := codex.New(opts, src.ConfigJSON)
	if err != nil {
		return nil, &scheduler.JobError{Kind: "config", SafeMsg: "invalid codex source config", Err: err}
	}
	s.byID[src.ID] = c
	return c, nil
}

// factory is the scheduler factory of the codex kind. It shares the job
// adapter with the claude_code kind.
//
// @created-by T020
// @spec FR-001
func (s *codexSet) factory() scheduler.Factory {
	return func(src store.Source) (scheduler.Job, error) {
		c, err := s.collector(src)
		if err != nil {
			return nil, err
		}
		return claudeCodeJob{c: c}, nil
	}
}

// claudeCodeSet owns one Collector per claude_code source. The scheduler job
// and the watcher of a source use the same instance, so a MarkDirty from the
// watcher is seen by the SyncDirty run of the job.
//
// @created-by T031
// @spec FR-003
type claudeCodeSet struct {
	st     *store.Store
	cfg    config.Config
	logger *slog.Logger

	probe *repoProbe // one probe for all collectors of the set (T024)

	// md holds the markdown collectors that the job factory and the watchers share (T032).
	md *markdownSet
	// codex holds the codex collectors; they share the probe, the wake function and the gate
	// of this set (FR-020).
	codex *codexSet

	mu   sync.Mutex
	byID map[int64]*claudecode.Collector
	wake func() // wakes the scope runner; set after the runner exists (T024)
	// gate is the scope gate of team-only mode; nil in normal mode (T031).
	gate *scopeGate
}

// newClaudeCodeSet makes an empty set.
//
// @created-by T031
func newClaudeCodeSet(st *store.Store, cfg config.Config, logger *slog.Logger) *claudeCodeSet {
	return &claudeCodeSet{
		st: st, cfg: cfg, logger: logger, probe: newRepoProbe(nil),
		byID: map[int64]*claudecode.Collector{},
	}
}

// setWake sets the function that the collectors call after they store new repository roots.
// It is late-bound: the scope runner is built after the collectors.
//
// @created-by T024
// @modified-by T043
func (s *claudeCodeSet) setWake(f func()) {
	s.mu.Lock()
	s.wake = f
	md := s.md
	s.mu.Unlock()
	// The markdown collectors wake the same runner (T043).
	if md != nil {
		md.setWake(f)
	}
}

// setGate sets the scope gate of team-only mode for the claude_code and the markdown
// collectors. Call it before the first collector is built; a collector that exists keeps the
// gate it was built with. A nil gate keeps the normal mode.
//
// @created-by T031
// @spec FR-020
func (s *claudeCodeSet) setGate(g *scopeGate) {
	s.mu.Lock()
	s.gate = g
	md := s.md
	s.mu.Unlock()
	if md != nil {
		md.setGate(g)
	}
}

// wakeScope calls the wake function when one is set. It never blocks.
//
// @created-by T024
func (s *claudeCodeSet) wakeScope() {
	s.mu.Lock()
	f := s.wake
	s.mu.Unlock()
	if f != nil {
		f()
	}
}

// baseOptions builds the collector options that every agent of the set shares: the store,
// the logger, the project rules, the repository probe, the wake function and the team-only
// gate. The caller holds s.mu and sets Config (and the Dialect for another agent).
//
// @created-by T020
// @spec FR-020
func (s *claudeCodeSet) baseOptions(src store.Source) claudecode.Options {
	// An unknown home gives "": the project rules then skip the home folder.
	home, _ := os.UserHomeDir()
	opts := claudecode.Options{
		SourceID:     src.ID,
		LLMWorkDir:   config.LLMWorkDir(s.cfg.DataDir),
		Store:        s.st,
		Getenv:       os.Getenv,
		Logger:       s.logger,
		ProjectRules: projectRules(s.cfg, home),
		Repos:        s.probe,
		OnRepoFacts:  s.wakeScope,
	}
	if s.gate != nil {
		opts.Gate = s.gate.claudeCode()
	}
	return opts
}

// collector returns the Collector of the source. It builds it on the first
// call and returns the same instance after that. A bad source config becomes a
// JobError of kind "config" with a safe text.
//
// @created-by T031
// @modified-by T003, T024
// @spec FR-001
// @spec FR-003
// @spec FR-009
func (s *claudeCodeSet) collector(src store.Source) (*claudecode.Collector, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byID[src.ID]; ok {
		return c, nil
	}
	ccfg, err := claudecode.ParseConfig(src.ConfigJSON)
	if err != nil {
		return nil, &scheduler.JobError{Kind: "config", SafeMsg: "invalid claude_code source config"}
	}
	opts := s.baseOptions(src)
	opts.Config = ccfg
	c, err := claudecode.New(opts)
	if err != nil {
		return nil, &scheduler.JobError{Kind: "config", SafeMsg: "cannot build claude_code collector", Err: err}
	}
	s.byID[src.ID] = c
	return c, nil
}

// factory is the scheduler factory of the claude_code kind. The job it builds
// is bound to the shared Collector of the source.
//
// @created-by T031
// @spec FR-001
func (s *claudeCodeSet) factory() scheduler.Factory {
	return func(src store.Source) (scheduler.Job, error) {
		c, err := s.collector(src)
		if err != nil {
			return nil, err
		}
		return claudeCodeJob{c: c}, nil
	}
}

// registerCollectors adds the job factories of the collectors to reg and
// returns the claude_code set, so the daemon can start the watchers on the
// same Collector instances.
//
// @created-by T021
// @modified-by T031, T020
// @spec FR-001
func registerCollectors(reg *scheduler.Registry, st *store.Store, cfg config.Config, logger *slog.Logger) *claudeCodeSet {
	set := newClaudeCodeSet(st, cfg, logger)
	reg.Register(claudeCodeKind, set.factory())
	set.md = newMarkdownSet(st, cfg, logger)
	reg.Register(markdownKind, set.md.factory())
	set.codex = newCodexSet(set)
	reg.Register(codexKind, set.codex.factory())
	return set
}

// claudeCodeFactory builds the scheduler factory of the claude_code kind over a
// new set of collectors.
//
// @created-by T021
// @modified-by T031
// @spec FR-001
func claudeCodeFactory(st *store.Store, cfg config.Config, logger *slog.Logger) scheduler.Factory {
	return newClaudeCodeSet(st, cfg, logger).factory()
}

// startClaudeCodeWatchers starts one Watcher for each enabled claude_code or
// codex source whose collector is on in the config of set. A watcher uses the
// Collector of its own source (so its own dialect and roots) and asks the
// scheduler for a "watcher" run when a session file was quiet. The returned
// function stops the watchers and waits until all of them returned; call it
// before the store closes. opts are passed to every watcher (tests set a fake
// clock).
//
// @created-by T031
// @modified-by T023
// @modified-by T010
// @spec FR-003
// @spec FR-026
// @spec 042-agent-collector-switch/FR-002
func startClaudeCodeWatchers(
	ctx context.Context, st *store.Store, sched *scheduler.Scheduler,
	set *claudeCodeSet, logger *slog.Logger, opts ...claudecode.WatcherOption,
) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	srcs, err := st.ListSources(ctx)
	if err != nil {
		logger.Warn("watchers not started: cannot list sources", "error", err.Error())
		srcs = nil
	}
	for _, src := range srcs {
		if !src.Enabled || set.cfg.Collectors.Off(src.Kind) {
			continue
		}
		var c *claudecode.Collector
		var err error
		switch src.Kind {
		case claudeCodeKind:
			c, err = set.collector(src)
		case codexKind:
			if set.codex == nil {
				continue
			}
			c, err = set.codex.collector(src)
		default:
			continue
		}
		if err != nil {
			logger.Warn("watcher not started: no collector", "source_id", src.ID)
			continue
		}
		id := src.ID
		w, err := claudecode.NewWatcher(c, c.Roots(), func() {
			sched.TriggerWith(id, scheduler.TriggerWatcher)
		}, opts...)
		if err != nil {
			logger.Warn("watcher not started", "source_id", id, "error", err.Error())
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := w.Run(ctx); err != nil {
				logger.Warn("watcher ended with an error", "source_id", id, "error", err.Error())
			}
		}()
	}
	return func() {
		cancel()
		wg.Wait()
	}
}

// syncer is the part of the Collector the job uses.
type syncer interface {
	Sync(ctx context.Context, mode claudecode.SyncMode) (claudecode.SyncResult, error)
}

// claudeCodeJob adapts a Collector to scheduler.Job.
//
// @created-by T021
type claudeCodeJob struct{ c syncer }

// Run maps the trigger to a sync mode and copies the counters.
//
// @created-by T021
func (j claudeCodeJob) Run(ctx context.Context, trig scheduler.Trigger) (scheduler.Result, error) {
	mode := claudecode.SyncFull
	if trig == scheduler.TriggerWatcher {
		mode = claudecode.SyncDirty
	}
	r, err := j.c.Sync(ctx, mode)
	return scheduler.Result{
		ItemsSeen:       r.ItemsSeen,
		ItemsNew:        r.ItemsNew,
		ItemsUpdated:    r.ItemsUpdated,
		SegmentsNew:     r.SegmentsNew,
		SegmentsSkipped: r.SegmentsSkipped,
		LinesTotal:      r.LinesTotal,
		ParseErrors:     r.ParseErrors,
		Partial:         r.Partial,
	}, err
}
