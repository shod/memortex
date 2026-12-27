package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Setting keys and bounds read once per sync (feature 004, FR-019).
const (
	settingMinUserTurns = "cc.min_user_turns"
	settingMinChars     = "cc.min_chars"
	settingIdleMinutes  = "cc.idle_minutes"
	settingRunToolCalls = "cc.run_min_tool_calls"
	settingRunMinutes   = "cc.run_min_minutes"
	settingMaxCardChars = "llm.max_card_chars"

	defaultMinUserTurns = 2
	defaultMinChars     = 500
	maxMinUserTurns     = 1000
	maxMinChars         = 1_000_000
	defaultIdleMinutes  = 30
	maxIdleMinutes      = 10_080
	maxRunToolCalls     = 100_000
	maxRunMinutes       = 10_080
	minCardChars        = 1_000
	maxCardChars        = 200_000
)

// errNoStore is returned by New when Options has no store.
var errNoStore = errors.New("claudecode: store is required")

// Options holds the dependencies of a Collector (contracts/collector-api.md).
//
// @created-by T015
// @spec FR-001
type Options struct {
	SourceID   int64
	Config     Config // decoded config_json
	LLMWorkDir string // always excluded (FR-020)
	Store      *store.Store
	Now        func() time.Time // injected clock
	Getenv     func(string) string
	// ProjectRules are the project rules; an empty Home is filled from the environment.
	ProjectRules store.ProjectRules
	Logger       *slog.Logger // never gets collected text
	// Repos finds the git repository of a folder or a file (feature 030). Nil means no repository facts.
	//
	// @created-by T015
	Repos RepoProbe
	// Gate decides before storage whether an item may enter a team-only database (feature 034).
	// Nil means the normal mode of feature 030.
	//
	// @created-by T024
	Gate ScopeGate
	// OnRepoFacts is called after a file update that stored a new repository fact (the store
	// reports it in FileUpdateResult.NewRepoFacts). The daemon uses it to wake the scope runner. Nil means no call.
	// It must not block.
	//
	// @created-by T024
	// @modified-by review-phase-3
	OnRepoFacts func()
	// Dialect describes the session files of the agent. Nil means Claude Code.
	//
	// @created-by T003
	Dialect Dialect
	// QuietMissingRoots true: a missing root raises no root_missing warning and an
	// old one is cleared (Codex default roots, FR-021).
	//
	// @created-by T007
	QuietMissingRoots bool
}

// SyncMode tells which files a Sync processes.
//
// @created-by T015
type SyncMode int

const (
	// SyncFull processes every discovered file (timer, manual run).
	SyncFull SyncMode = iota
	// SyncDirty processes only the files marked with MarkDirty (watcher).
	SyncDirty
)

// SyncResult is the outcome of one Sync. The scheduler stores it in sync_runs.
//
// @created-by T015
// @spec FR-026
type SyncResult struct {
	ItemsSeen, ItemsNew, ItemsUpdated int
	SegmentsNew, SegmentsSkipped      int
	LinesTotal, ParseErrors           int
	Unrecognized                      int  // lines of an unknown type or without a type
	Partial                           bool // some files failed; their position is kept
}

// FileResult is the outcome of processing one file.
//
// @created-by T015
type FileResult struct {
	Path            string
	ItemCreated     bool
	ItemUpdated     bool
	SegmentsNew     int
	SegmentsSkipped int
	LinesTotal      int
	ParseErrors     int
	Unrecognized    int
}

// Collector reads Claude Code session files into the store.
//
// @created-by T015
// @modified-by T020, T043
type Collector struct {
	opts Options

	mu      sync.Mutex
	dirty   map[string]struct{}
	checked bool              // the start-up checks of the first Sync ran
	logged  map[string]string // warning kind -> message last written to the log
}

// New builds a Collector. Missing clock, environment lookup and logger get defaults.
//
// @created-by T015
// @modified-by T020, T043, T004
func New(opts Options) (*Collector, error) {
	if opts.Store == nil {
		return nil, errNoStore
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.Dialect == nil {
		opts.Dialect = claudeDialect{}
	}
	return &Collector{opts: opts, dirty: map[string]struct{}{}, logged: map[string]string{}}, nil
}

// runState is what one Sync loads once and shares between its files.
//
// @created-by T020
// @modified-by T029, T006
type runState struct {
	filter filterConfig
	slugs  map[string]int64 // project slug -> ID, filled by resolveProject
	roots  []string
	files  map[string]store.SourceFile
	idle   time.Duration // cc.idle_minutes
	digest digestConfig  // kind rule and digest limits

	rebuild   map[string]bool // files read again from 0 (normalization version change)
	normStale bool            // sources.cursor must get normVersion after the sync

	droppedItems map[int64]bool // items that a gate skip dropped in this run
}

// loadRun reads the settings, projects and tracked files once (R12, FR-019).
//
// @created-by T020
// @modified-by T029, T049, T007
func (c *Collector) loadRun(ctx context.Context) (*runState, error) {
	st := c.opts.Store
	projects, err := st.ListProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("claudecode: load projects: %w", err)
	}
	tracked, err := st.ListSourceFiles(ctx, c.opts.SourceID)
	if err != nil {
		return nil, fmt.Errorf("claudecode: load tracked files: %w", err)
	}
	set := ReadSettings(ctx, st)
	run := &runState{
		slugs: map[string]int64{},
		digest: digestConfig{
			RunMinToolCalls: set.RunMinToolCalls,
			RunMinMinutes:   set.RunMinMinutes,
			MaxChars:        set.MaxCardChars,
		},
		roots:   c.expandedRoots(),
		idle:    time.Duration(set.IdleMinutes) * time.Minute,
		files:   make(map[string]store.SourceFile, len(tracked)),
		rebuild: map[string]bool{},
		filter: filterConfig{
			MinUserTurns: set.MinUserTurns,
			MinChars:     set.MinChars,
			LLMWorkDir:   c.opts.LLMWorkDir,
			// Never filled for Claude Code; a seam dialect source may set it.
			ExcludeCwdGlob: c.opts.Config.ExcludeCwdGlob,
		},
	}
	for _, p := range projects {
		run.slugs[strings.ToLower(p.Slug)] = p.ID
	}
	for _, f := range tracked {
		run.files[f.Path] = f
	}
	for _, dir := range c.opts.Config.ExcludeCwd {
		if p, ok := expandEnv(dir, c.opts.Getenv); ok {
			run.filter.ExcludeCwd = append(run.filter.ExcludeCwd, p)
		}
	}
	return run, nil
}

// Sync processes the files selected by mode. A file that fails keeps its stored
// position and sets Partial; the other files still run.
//
// @created-by T020
// @modified-by T027, T028, T029, T043, T044
// @spec FR-001, FR-006, FR-008, FR-015, FR-022, FR-023, FR-024, FR-025, FR-026
func (c *Collector) Sync(ctx context.Context, mode SyncMode) (SyncResult, error) {
	run, err := c.loadRun(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if first := c.takeFirstSync(); first || mode == SyncFull {
		if err := c.checkRoots(ctx); err != nil {
			return SyncResult{}, err
		}
		if err := c.checkRetention(ctx); err != nil {
			return SyncResult{}, err
		}
	}
	var paths []string
	if mode == SyncDirty {
		paths = c.takeDirty(run.roots)
	} else if paths, err = c.Discover(ctx); err != nil {
		return SyncResult{}, err
	}

	if mode == SyncFull {
		if err := c.checkNorm(ctx, run, paths); err != nil {
			return SyncResult{}, err
		}
	}
	if mode == SyncFull {
		if err := c.markGone(ctx, run, paths); err != nil {
			return SyncResult{}, err
		}
	}
	if err := c.register(ctx, run, paths); err != nil {
		return SyncResult{}, err
	}

	var total SyncResult
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return total, fmt.Errorf("sync: %w", err)
		}
		fr, err := c.processFile(ctx, run, path)
		if err != nil {
			if ctx.Err() != nil {
				return total, fmt.Errorf("sync: %w", ctx.Err())
			}
			// Only the class: the error text is not redacted (FR-026).
			c.opts.Logger.Warn(c.logName()+" file failed", "path", path, "class", errorClass(err))
			total.Partial = true
			if mode == SyncDirty {
				c.MarkDirty(path)
			}
			continue
		}
		total.add(fr)
	}
	if err := c.closeIdle(ctx, run); err != nil {
		return total, err
	}
	if err := c.checkFormat(ctx, total); err != nil {
		return total, err
	}
	if run.normStale && !total.Partial {
		if err := c.writeNorm(ctx); err != nil {
			return total, err
		}
	}
	return total, nil
}

// formatMinLines and formatBadPercent are the format warning rule (R14): more
// than formatBadPercent percent of the lines of a run are parse errors or
// unrecognized, and the run has at least formatMinLines lines.
const (
	formatMinLines   = 20
	formatBadPercent = 20
	warnFormat       = "format" // the warning kind of the format rule
)

// checkFormat raises the format warning when the run is mostly lines the
// collector cannot read, and clears it when a run with enough lines is not.
// A run with fewer lines says nothing and leaves the warning as it is. The
// counters hold each physical line once (see readFrom). The message holds
// only numbers, never collected text.
//
// @created-by T043
// @modified-by T043
// @spec FR-022, FR-023, FR-024, FR-026
func (c *Collector) checkFormat(ctx context.Context, run SyncResult) error {
	if run.LinesTotal < formatMinLines {
		return nil
	}
	bad := run.ParseErrors + run.Unrecognized
	if bad*100 <= run.LinesTotal*formatBadPercent {
		return c.clearWarning(ctx, warnFormat)
	}
	msg := fmt.Sprintf("the "+c.dialect().Name()+" format may have changed: "+
		"%d of %d lines in the last run were not readable (%d parse errors, %d unrecognized)",
		bad, run.LinesTotal, run.ParseErrors, run.Unrecognized)
	return c.raiseWarning(ctx, warnFormat, msg)
}

// raiseWarning stores the warning and writes it to the log once: when it is
// new for this Collector or its message changed. A run that keeps the same
// warning does not log it again (FR-026). The messages hold only kinds, root
// paths, numbers and error classes, never collected text.
//
// @created-by T043
// @spec FR-026
func (c *Collector) raiseWarning(ctx context.Context, kind, msg string) error {
	err := c.opts.Store.RaiseWarning(ctx, store.SourceWarning{
		SourceID: c.opts.SourceID, Kind: kind, Message: msg, RaisedAt: c.opts.Now(),
	})
	if err != nil {
		return fmt.Errorf("claudecode: raise %s warning: %w", kind, err)
	}
	c.mu.Lock()
	prev, seen := c.logged[kind]
	c.logged[kind] = msg
	c.mu.Unlock()
	if !seen || prev != msg {
		c.opts.Logger.Warn(c.logName()+" warning raised", "kind", kind, "message", msg)
	}
	return nil
}

// clearWarning deletes the warning; when it is raised again it is logged again.
//
// @created-by T043
// @spec FR-026
func (c *Collector) clearWarning(ctx context.Context, kind string) error {
	if err := c.opts.Store.ClearWarning(ctx, c.opts.SourceID, kind); err != nil {
		return fmt.Errorf("claudecode: clear %s warning: %w", kind, err)
	}
	c.mu.Lock()
	delete(c.logged, kind)
	c.mu.Unlock()
	return nil
}

// markGone sets state gone on the tracked files of a root that exists and that
// are no longer on disk (FR-005). Items, segments and cards stay. A file under
// a missing root is not touched: that is a root problem, not a deleted file.
// A file that is back is set to active again when it is processed.
//
// @created-by T039
// @spec FR-005
func (c *Collector) markGone(ctx context.Context, run *runState, found []string) error {
	seen := make(map[string]struct{}, len(found))
	for _, p := range found {
		seen[p] = struct{}{}
	}
	var existing []string
	for _, root := range run.roots {
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			existing = append(existing, root)
		}
	}
	var gone []string
	for path, f := range run.files {
		if _, ok := seen[path]; ok || f.State == "gone" || rootOf(path, existing) == "" {
			continue
		}
		// An excluded or unreadable file is not gone: only a missing one is.
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		gone = append(gone, path)
	}
	if err := c.opts.Store.MarkSourceFilesGone(ctx, c.opts.SourceID, gone); err != nil {
		return fmt.Errorf("claudecode: mark files gone: %w", err)
	}
	for _, path := range gone {
		f := run.files[path]
		f.State = "gone"
		run.files[path] = f
	}
	for _, path := range gone {
		if err := c.handOver(ctx, run, run.files[path]); err != nil {
			return err
		}
	}
	return nil
}

// handOver lets a copy of the session take over when its primary file is gone.
// The copy was a mirror: its offsets are at its end and it has no segments of
// its own. Its offsets go back to 0, so its next pass reads it all as a
// rebuild: final segments stay and the open and pending ones are built again
// from the copy, without duplicates (R7). Only the next primary file, the one
// with the lowest row ID that is not gone, takes over.
//
// @created-by T039
// @spec FR-002, FR-005, FR-006
func (c *Collector) handOver(ctx context.Context, run *runState, gone store.SourceFile) error {
	if gone.ItemID == nil {
		return nil
	}
	next, ok := primaryFile(run, *gone.ItemID)
	if !ok || next.ID < gone.ID {
		// No copy, or the gone file was a mirror itself and the primary stays.
		return nil
	}
	next.ByteOffset, next.OpenOffset, next.MTime = 0, 0, nil
	var err error
	c.saveFile(ctx, run, next, &err)
	return err
}

// add folds one file result into the sync result.
//
// @created-by T020
func (r *SyncResult) add(fr FileResult) {
	r.ItemsSeen++
	if fr.ItemCreated {
		r.ItemsNew++
	}
	if fr.ItemUpdated {
		r.ItemsUpdated++
	}
	r.SegmentsNew += fr.SegmentsNew
	r.SegmentsSkipped += fr.SegmentsSkipped
	r.LinesTotal += fr.LinesTotal
	r.ParseErrors += fr.ParseErrors
	r.Unrecognized += fr.Unrecognized
}

// Process reads one file from its stored position and stores the result.
//
// @created-by T020
// @spec FR-006, FR-007
func (c *Collector) Process(ctx context.Context, path string) (FileResult, error) {
	run, err := c.loadRun(ctx)
	if err != nil {
		return FileResult{}, err
	}
	return c.processFile(ctx, run, path)
}

// MarkDirty remembers that the file changed, for the next SyncDirty.
//
// @created-by T020
func (c *Collector) MarkDirty(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dirty[path] = struct{}{}
}

// dirtyPaths returns a copy of the marked paths without clearing them.
//
// @created-by T030
func (c *Collector) dirtyPaths() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	paths := make([]string, 0, len(c.dirty))
	for p := range c.dirty {
		paths = append(paths, p)
	}
	return paths
}

// takeDirty returns the marked session files and clears the mark set.
//
// @created-by T020
func (c *Collector) takeDirty(roots []string) []string {
	c.mu.Lock()
	marked := c.dirty
	c.dirty = map[string]struct{}{}
	c.mu.Unlock()

	var paths []string
	for p := range marked {
		if c.isSessionPath(p, roots) {
			paths = append(paths, p)
		}
	}
	return paths
}

// isSessionPath tells whether path is a session file of the dialect below a
// root and not excluded: the same files Discover returns.
//
// @created-by T020
// @modified-by T006
// @spec FR-005
func (c *Collector) isSessionPath(path string, roots []string) bool {
	d := c.dialect()
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) <= d.MaxDepth()+1 && d.IsSessionFile(parts, c.opts.Config) {
			return true
		}
	}
	return false
}

// HasOpenSegments tells whether the source has any segment with status open.
//
// @created-by T020
// @spec FR-015
func (c *Collector) HasOpenSegments(ctx context.Context) (bool, error) {
	open, err := c.opts.Store.ListOpenSegments(ctx, c.opts.SourceID)
	if err != nil {
		return false, fmt.Errorf("claudecode: list open segments: %w", err)
	}
	return len(open) > 0, nil
}

// takeFirstSync returns true once per Collector: for the first Sync after start.
// That Sync runs the root and retention checks in any mode (FR-024, FR-025).
//
// @created-by T044
func (c *Collector) takeFirstSync() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	first := !c.checked
	c.checked = true
	return first
}
