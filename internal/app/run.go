package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// errStopSignal is the cancel cause when a stop signal ends the run.
//
// @created-by T020
// @spec FR-003
var errStopSignal = errors.New("stop signal")

// errStopRequest is the cancel cause when POST /shutdown ends the run. It acts
// like the first stop signal (clean stop, exit code 0).
//
// @created-by T032
// @spec FR-025
var errStopRequest = errors.New("stop request")

// exitForcedStop is the exit code of a second stop signal (FR-018).
//
// @created-by T030
// @spec FR-018
const exitForcedStop = 130

// slowStopEnv is a test-only variable (a Go duration): the stop sequence sleeps
// that long, so a test can send a second signal during a stop. It is not a user
// setting (contracts/config.md, "Test-only environment").
//
// @created-by T030
// @spec FR-018
const slowStopEnv = "MEMORTEX_TEST_SLOW_STOP"

// stopLimitEnv is a test-only variable (a Go duration): it replaces the time
// limit of the stop watchdog, so a test sees the limit end within a short time.
// It is not a user setting.
//
// @created-by T003
const stopLimitEnv = "MEMORTEX_TEST_STOP_LIMIT"

// stopDumpFile is the file of the goroutine dump of the stop watchdog, in the
// logs folder of the data folder.
//
// @created-by T003
const stopDumpFile = "memortex-stop-dump.txt"

// tickEnv is a test-only variable (a Go duration): it replaces the 30 s
// scheduler tick, so a test sees a run within a short time. It is not a user
// setting (contracts/config.md, "Test-only environment").
//
// @created-by T036
// @spec FR-028
const tickEnv = "MEMORTEX_TEST_TICK"

// claudeCommandEnv is a test-only variable: it replaces the command of the
// claude-cli provider, so subprocess tests can point it at a missing command
// and never make a paid LLM call. It is not a user setting (contracts/config.md,
// "Test-only environment").
//
// @created-by T027
// @spec FR-001
const claudeCommandEnv = "MEMORTEX_TEST_CLAUDE_COMMAND"

// codexCommandEnv is a test-only variable like claudeCommandEnv, for the command
// of the codex-cli provider.
//
// @created-by T010
// @spec FR-001
const codexCommandEnv = "MEMORTEX_TEST_CODEX_COMMAND"

// minTestTick is the lowest accepted MEMORTEX_TEST_TICK. A lower value would make
// the planning loop query the store in a tight loop; it is ignored with a
// warning and the default tick is kept.
//
// @created-by T036
// @spec FR-028
const minTestTick = 10 * time.Millisecond

// idleMemoryLimit is the soft limit of the Go heap of the run command (research
// R14, NFR-03): the daemon is a background process of a desktop user.
//
// @created-by T051
// @spec NFR-03
// @spec SC-007
const idleMemoryLimit = 64 << 20

// errRunnerFailed is the cancel cause when the runner (the scheduler) fails.
//
// @created-by T036
// @spec FR-028
var errRunnerFailed = errors.New("runner failed")

// runHooks connects runCommand with runDaemon.
//
// @created-by T030
// @modified-by T023
// @spec FR-018
type runHooks struct {
	// host holds the enabled modules (nil = none). runDaemonWith applies their tracks
	// and calls their start hooks after the store opens.
	//
	// @created-by T016
	host *exthost.Host
	// moduleNames lists the names of all modules of the build, enabled or not. The start log
	// warns about a [modules.<name>] table that none of them owns.
	//
	// @created-by T030
	moduleNames []string
	// logger is set by runDaemon once the log is open. The forced-stop path
	// logs "forced stop" to it when it is set and always prints to stderr.
	logger atomic.Pointer[slog.Logger]
	// slowStop is the test-only delay of the stop sequence (0 = none).
	slowStop time.Duration
	// stopLimit is the test-only limit of the stop watchdog (0 = default),
	// MEMORTEX_TEST_STOP_LIMIT.
	//
	// @created-by T003
	stopLimit time.Duration
	// exit is the test-only exit function of the stop watchdog (nil =
	// os.Exit, as in production).
	//
	// @created-by T003
	exit func(code int)
	// tick is the test-only scheduler tick (0 = default), MEMORTEX_TEST_TICK.
	tick time.Duration
	// afterLogOpen, beforeStoreOpen and beforeStart are test-only hooks: each
	// is called (when not nil) at its start-up step, so a test can cancel the
	// run there. Production code leaves them nil.
	afterLogOpen    func()
	beforeStoreOpen func()
	beforeStart     func()
	// afterReady is a test-only hook: it is called (when not nil) right after
	// the "ready" record with the daemon logger, so a test can observe the
	// running log level. Production code leaves it nil.
	afterReady func(logger *slog.Logger)
	// registry is a test-only job registry for the scheduler (nil = empty, as
	// in production), so a test can run a fake job end to end.
	registry *scheduler.Registry
	// afterTick is a test-only hook: the scheduler calls it after every
	// planning pass driven by its ticker, so a test can count ticks instead of
	// sleeping. Production code leaves it nil.
	afterTick func()
	// afterStart is a test-only hook: it is called (when not nil) once the
	// runner is started, with the scheduler and the daemon store, so a test can
	// trigger a sync or raise a warning. Production code leaves it nil.
	//
	// @created-by T029
	afterStart func(sched *scheduler.Scheduler, st *store.Store)
	// provider is a test-only carder provider (nil = the provider of the
	// llm.provider setting, as in production), so a test can run the carder
	// with a fake.
	provider carder.Provider
	// claudeCommand is the test-only command of the claude-cli provider
	// ("" = claude from PATH), MEMORTEX_TEST_CLAUDE_COMMAND.
	claudeCommand string
	// codexCommand is the test-only command of the codex-cli provider
	// ("" = codex from PATH), MEMORTEX_TEST_CODEX_COMMAND.
	//
	// @created-by T010
	codexCommand string
	// exportClock is a test-only clock of the export Runner (nil = real
	// clock), so a test does not wait the real 30 s debounce. Production code
	// leaves it nil.
	//
	// @created-by T021
	// @spec FR-013
	exportClock carder.Clock
	// exchangeClock is a test-only clock of the exchange Runner (nil = real
	// clock).
	//
	// @created-by T032
	// @spec FR-006
	exchangeClock carder.Clock
	// contradictClock is a test-only clock of the contradiction Runner (nil =
	// real clock).
	//
	// @created-by T018
	// @spec FR-001
	contradictClock carder.Clock
	// scopeClock is a test-only clock of the scope Runner (nil = real clock), so a test does not
	// wait the real first delay and interval.
	//
	// @created-by T028
	// @spec FR-026b
	scopeClock carder.Clock
	// jobClock is a test-only clock of the module job runners (nil = real clock), so a test moves
	// the time of the job ticks.
	//
	// @created-by T023
	jobClock exthost.JobClock
	// moduleClock is a test-only clock of the module daemon, command and tool contexts (nil =
	// real time), so a test moves the time that a module reads.
	//
	// @created-by T052
	moduleClock func() time.Time
}

// runCommand implements the run command: it runs the daemon until a stop signal
// arrives. The first signal starts a clean stop (the context of the jobs is
// cancelled). A second signal logs "forced stop" and ends the process with
// code 130 at once.
//
// It sets the soft memory limit here, not in runDaemonWith: the limit is
// process-wide, so only the real run command may change it, and unit tests that
// call runDaemonWith in the same process stay unaffected.
//
// @created-by T020
// @modified-by T030
// @modified-by T051
// @modified-by T003
// @modified-by T010
// @spec FR-003
// @spec FR-018
// @spec NFR-03
func runCommand(ctx context.Context, env cmdEnv, _ []string) int {
	debug.SetMemoryLimit(idleMemoryLimit)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	hooks := &runHooks{host: env.Host, moduleNames: env.ModuleNames}
	if env.Getenv != nil {
		if d, err := time.ParseDuration(env.Getenv(slowStopEnv)); err == nil && d > 0 {
			hooks.slowStop = d
		}
		if d, err := time.ParseDuration(env.Getenv(stopLimitEnv)); err == nil && d > 0 {
			hooks.stopLimit = d
		}
		if d, err := time.ParseDuration(env.Getenv(tickEnv)); err == nil && d > 0 {
			hooks.tick = d
		}
		hooks.claudeCommand = env.Getenv(claudeCommandEnv)
		hooks.codexCommand = env.Getenv(codexCommandEnv)
	}
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	stop := make(chan struct{})
	defer close(stop)
	go watchSignals(sigs, stop, cancel, func() {
		if l := hooks.logger.Load(); l != nil {
			l.Error("forced stop")
		}
		_, _ = fmt.Fprintln(env.Stderr, "memortex: forced stop")
		os.Exit(exitForcedStop)
	})

	return runDaemonWith(ctx, env.Config, env.Stderr, hooks)
}

// watchSignals cancels the run on the first signal and calls forced on the
// second one. It ends when stop is closed.
//
// @created-by T030
// @spec FR-018
func watchSignals(sigs <-chan os.Signal, stop <-chan struct{}, cancel func(error), forced func()) {
	select {
	case <-sigs:
		cancel(errStopSignal)
	case <-stop:
		return
	}
	select {
	case <-sigs:
		forced()
	case <-stop:
	}
}

// lockRetryWindow is how long run waits for the lock of a daemon that is
// stopping or was just killed (FR-015).
//
// @created-by T026
// @spec FR-015
const lockRetryWindow = time.Second

// lockRetryStep is the pause between two lock attempts.
//
// @created-by T026
// @spec FR-015
const lockRetryStep = 100 * time.Millisecond

// runDaemon runs the daemon in the foreground until ctx is done. It prepares the
// data folder, takes the single-instance lock, publishes run.json at once (so a
// second run sees the real pid during start-up), opens the log file and the
// store, starts the Lifecycle (recovery, runner), logs "ready", waits, then
// stops through the Lifecycle and shuts down in reverse order. If another
// daemon holds the lock, it prints the "already running" message and returns
// ExitAlreadyRunning without touching the log, the store or run.json. If ctx
// ends while it waits for the lock, it returns ExitOK without a message. A disk
// or permission error goes to stderr and returns ExitFailure; run.json is
// removed before the lock is released.
//
// @created-by T020
// @modified-by T022
// @modified-by T026
// @modified-by T029
// @modified-by T030
// @modified-by T036
// @modified-by T047
// @modified-by T031
// @modified-by T051
// @modified-by T026
// @modified-by T021
// @modified-by T036
// @modified-by T057
// @modified-by T032
// @modified-by T021
// @modified-by T010
// @spec FR-003
// @spec FR-004
// @spec FR-012
// @spec FR-013
// @spec FR-014
// @spec FR-015
// @spec FR-016
// @spec FR-017
// @spec FR-018
// @spec FR-023
// @spec FR-027
// @spec FR-028
// @spec FR-034
// @spec 007-local-api/FR-021
// @spec 010-obsidian-export/FR-001
func runDaemon(ctx context.Context, cfg config.Config, stderr io.Writer) int {
	return runDaemonWith(ctx, cfg, stderr, &runHooks{})
}

// runDaemonWith is runDaemon with the hooks of runCommand. It checks ctx between
// the start-up steps and after a failed store open or recovery: a stop signal
// during start-up ends the run with ExitOK, no stderr message and no store
// change; when the log is open, it logs "stopped" (FR-018).
//
// @created-by T030
// @modified-by T020
// @modified-by phase-4-review
// @modified-by REVIEW-FIX-032
// @modified-by T010
// @modified-by T017
// @modified-by T031
// @modified-by T003
// @modified-by T002
// @spec FR-018
// @spec 042-agent-collector-switch/FR-007
func runDaemonWith(ctx context.Context, cfg config.Config, stderr io.Writer, hooks *runHooks) int {
	// A runner failure cancels this context with errRunnerFailed as the cause.
	ctx, cancelRun := context.WithCancelCause(ctx)
	defer cancelRun(nil)
	// Config validates the value (1s..120s); a zero value (a hand-built Config) gets the same
	// default as config.Resolve. With zero the stop would not wait for the running jobs.
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = config.DefaultShutdownTimeout
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		fail(stderr, fmt.Errorf("create data folder %s: %w", cfg.DataDir, err))
		return ExitFailure
	}
	lock, err := acquireLockWithRetry(ctx, config.LockPath(cfg.DataDir))
	if errors.Is(err, platform.ErrLocked) {
		_, _ = fmt.Fprintln(stderr, alreadyRunningMessage(cfg.DataDir))
		return ExitAlreadyRunning
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// A stop signal during start-up: a clean exit, nothing was started.
		return ExitOK
	}
	if err != nil {
		fail(stderr, fmt.Errorf("take run lock: %w", err))
		return ExitFailure
	}
	// Registered first, so it runs last: after the store and the log are closed.
	defer func() { _ = lock.Release() }()
	if ctx.Err() != nil {
		return ExitOK // a stop signal before anything was written
	}

	// run.json is written right after the lock. On a failure path the deferred
	// remove runs before the lock release, so no live-looking run.json is left.
	runPath := config.RunInfoPath(cfg.DataDir)
	runInfoRemoved := false
	defer func() {
		if !runInfoRemoved {
			_ = retryRunInfoOp(func() error { return RemoveRunInfo(runPath) })
		}
	}()
	if err := writeOwnRunInfo(runPath, cfg.DataDir); err != nil {
		fail(stderr, err)
		return ExitFailure
	}

	logger, closeLog, err := newLogger(cfg, stderr, logModeRun)
	if err != nil {
		fail(stderr, err)
		return ExitFailure
	}
	defer func() { _ = closeLog() }()
	hooks.logger.Store(logger)
	// earlyStop ends a run that a stop signal cut during start-up: run.json is
	// removed, "stopped" is logged, and the deferred calls close the log and
	// release the lock. There is no stderr message (FR-018).
	earlyStop := func() int {
		runInfoRemoved = true
		code := ExitOK
		if err := retryRunInfoOp(func() error { return RemoveRunInfo(runPath) }); err != nil {
			logger.Error("run info remove failed", "error", err.Error())
			code = ExitFailure
		}
		logger.Info("stopped", "reason", stopReason(ctx))
		return code
	}
	callHook(hooks.afterLogOpen)
	if ctx.Err() != nil {
		// A stop signal during start-up, before the store is open.
		return earlyStop()
	}

	// The first run writes the config template (FR-001, FR-005, FR-006). It runs under the
	// instance lock, so two daemons never write at once. The daemon keeps the Config
	// it resolved: the template has no active setting, so no reload is needed (R3).
	// A failure is only a warning and never stops the daemon.
	// @modified-by T010
	// @spec FR-001, FR-005, FR-006, FR-007, FR-008
	if cfg.ConfigPath != "" {
		created, err := config.EnsureFile(cfg.ConfigPath, runtime.GOOS)
		switch {
		case err != nil:
			logger.Warn("config file not created", "path", cfg.ConfigPath, "reason", err.Error())
		case created:
			logger.Info("config file created", "path", cfg.ConfigPath)
		}
	}

	callHook(hooks.beforeStoreOpen)
	// One hub per run feeds GET /events. With the API off it has no stream.
	hub := api.NewHub()
	inst, instOpt, err := loadInstance(cfg)
	if err != nil {
		logger.Error("instance load failed", "error", err.Error())
		fail(stderr, err)
		return ExitFailure
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, store.WithLogger(logger),
		store.WithWarningHook(warningHook(hub)), instOpt)
	if err != nil && ctx.Err() != nil {
		// A stop signal during the store open: the open fails with the
		// cancelled context; the migration rolls back.
		return earlyStop()
	}
	if err != nil {
		logger.Error("store open failed", "error", err.Error())
		fail(stderr, storeOpenError(config.StorePath(cfg.DataDir), err))
		return ExitFailure
	}

	// Team-only mode needs a database without personal rows (FR-023). The check runs before
	// any collector, runner or the API starts.
	if code := checkTeamOnlyStart(ctx, cfg, st, stderr); code != ExitOK {
		_ = st.Close()
		if ctx.Err() != nil {
			return earlyStop()
		}
		return code
	}

	// A new value of the config key [llm] provider is stored before a collector, the
	// carder or the contradiction check starts. A failure stops the start: the daemon
	// must not run with another provider than the config names.
	if err := applyConfigProvider(ctx, st, cfg.LLMProvider, logger); err != nil {
		_ = st.Close()
		if ctx.Err() != nil {
			return earlyStop()
		}
		logger.Error("start failed", "error", err.Error())
		fail(stderr, err)
		return ExitFailure
	}

	// The default registry holds the claude_code collector; sources of unknown
	// kind are skipped with a warning. Features 007 and 008 add their job kinds
	// (FR-034). A test registry replaces the default one.
	// The stored user pause is read once; the cache serves the scheduler and the
	// carder from then on (FR-021).
	pause, err := newPauseCache(ctx, st)
	if err != nil {
		_ = st.Close()
		if ctx.Err() != nil {
			return earlyStop()
		}
		logger.Error("start failed", "error", err.Error())
		fail(stderr, err)
		return ExitFailure
	}
	// Module tracks, derived kinds and start hooks run after the store opens and before any
	// runner starts (T016). A failure stops the start with a fixed message.
	moduleDeps := exthost.DaemonDeps{
		Store: st, Publish: hub.Publish, Paused: pause.Paused, Logger: logger,
		Scope: moduleScopeState(cfg), Now: hooks.moduleClock,
	}
	logModuleProblems(logger, cfg, hooks.moduleNames, hooks.host)
	if hooks.host != nil {
		if err := hooks.host.Prepare(ctx, moduleDeps); err != nil {
			_ = st.Close()
			if ctx.Err() != nil {
				return earlyStop()
			}
			logger.Error("module start failed", "error", err.Error())
			fail(stderr, err)
			return ExitFailure
		}
	}
	// Fail closed: the rows of a module that this build lacks become personal now, before the
	// API and MCP serve requests. The first scope pass runs only after scopeFirstDelay.
	if err := st.DemoteMissingModules(ctx, hooks.host.Names()); err != nil {
		_ = st.Close()
		if ctx.Err() != nil {
			return earlyStop()
		}
		logger.Error("module scope demotion failed", "error_class", "store_write")
		fail(stderr, errors.New("cannot set the scope of module data"))
		return ExitFailure
	}
	// The card and note hooks of the modules (T024); nil without a module hook.
	modHooks := hooks.host.Hooks(moduleDeps)
	// The export Runner exists only when export.obsidian_dir is set (FR-001).
	// Its Wake is wired straight into the scheduler receiver and the carder
	// emitter, not through the hub, so it works with the API off too.
	expRunner := buildExportRunner(ctx, cfg, logger, hooks, instOpt)
	// The exchange Runner exists only when sync.dir is set (T032). Both Runners
	// start their quiet time on the same wake.
	exchRunner := buildExchangeRunner(ctx, st, inst, instOpt, cfg, logger, hooks)
	wakeExport := func() {
		if expRunner != nil {
			expRunner.Wake()
		}
		if exchRunner != nil {
			exchRunner.Wake()
		}
	}
	// The contradiction check picks its provider like the carder (T018). The
	// contradiction Runner is always built; a provider that is not ready only
	// delays its passes.
	provider := newProvider(cfg, hooks.provider, hooks.claudeCommand)
	contradictClock := hooks.contradictClock
	if contradictClock == nil {
		contradictClock = newCarderClock(scheduler.RealClock(), ctx.Done())
	}
	var contradictDeps *carder.Deps
	if hooks.provider == nil {
		d := hooks.providerDeps(cfg, logger)
		contradictDeps = &d
	}
	contradictRun := buildContradictRunner(st, provider, contradictDeps, contradictClock, pause.Paused, logger)
	// wakeCards starts the quiet time of every Runner that reacts to a new card.
	wakeCards := func() {
		wakeExport()
		contradictRun.Wake()
	}
	// An off collector gets no default source row, no run and no watcher (research R4).
	logCollectorSwitches(logger, cfg)
	schedOpts := []scheduler.Option{
		scheduler.WithLogger(logger), scheduler.WithEvents(schedulerEvents(hub, wakeExport)),
		scheduler.WithPaused(pause.Paused), scheduler.WithOffKinds(cfg.Collectors.OffKinds()),
	}
	switch {
	case hooks.tick >= minTestTick:
		schedOpts = append(schedOpts, scheduler.WithTick(hooks.tick))
	case hooks.tick > 0:
		logger.Warn("test tick below the minimum; default tick used",
			"env", tickEnv, "value", hooks.tick.String(), "minimum", minTestTick.String())
	}
	if hooks.afterTick != nil {
		schedOpts = append(schedOpts, scheduler.WithAfterTick(hooks.afterTick))
	}
	reg := hooks.registry
	var ccSet *claudeCodeSet
	if reg == nil {
		if err := ensureAgentSources(ctx, st, cfg.Collectors); err != nil {
			logger.Error("start failed", "error", err.Error())
			_ = st.Close()
			fail(stderr, err)
			return ExitFailure
		}
		// One sources row for each [[markdown.sources]] entry (T020); rows without an entry are
		// disabled, so a removed source is not read or watched (FR-021).
		if err := prepareMarkdownSources(ctx, st, cfg, time.Now().UTC()); err != nil {
			logger.Error("start failed", "error", err.Error())
			_ = st.Close()
			fail(stderr, err)
			return ExitFailure
		}
		// A broken [[markdown.sources]] entry is disabled; the log says where it is (FR-007).
		logMarkdownProblems(logger, cfg)
		reg = scheduler.NewRegistry()
		if err := registerProfileKind(ctx, reg, st, cfg, logger); err != nil {
			logger.Error("start failed", "error", err.Error())
			_ = st.Close()
			fail(stderr, err)
			return ExitFailure
		}
		ccSet = registerCollectors(reg, st, cfg, logger)
	}
	sched := scheduler.New(st, reg, schedOpts...)
	group := runnerGroup{sched}
	// The profile Runner loads the bundle profiles for the carder (T022). With no
	// bundle path it does not exist and the carder uses the default profile. It
	// loads the catalog once here, before the carder starts (REVIEW-FIX-032).
	var profileRun *profileRunner
	var profileFn carder.ProfileFunc
	if cfg.BundlePath != "" {
		profileRun = startBundleProfiles(ctx, newCarderClock(scheduler.RealClock(), ctx.Done()), cfg.BundlePath, st, logger, moduleCardTypes(hooks.host))
		profileFn = profileRun.Profile
		group = append(group, profileRun)
	}
	var wakeCarder func() // nil without a carder
	if cr := buildCarderRunner(ctx, st, provider, cfg, logger, hooks, hub, pause.Paused, wakeCards, profileFn, modHooks); cr != nil {
		group = append(group, cr)
		if w, ok := cr.(interface{ Wake() }); ok {
			pause.setWake(w.Wake)
			wakeCarder = w.Wake
		}
	}
	if expRunner != nil {
		group = append(group, expRunner)
	}
	if exchRunner != nil {
		group = append(group, exchRunner)
	}
	group = append(group, contradictRun)
	// The quality Runner builds the card quality rows (T020). The API rebuild
	// calls its Wake.
	qualityRun := newQualityRunner(newCarderClock(scheduler.RealClock(), ctx.Done()), st,
		func(name string, attrs map[string]any) { publishEvent(hub, name, attrs) }, logger)
	group = append(group, qualityRun)
	// The scope Runner recomputes repository scope from the bundle and
	// .git/config (T023). The collector wakes it when it stores new facts.
	scopeClock := hooks.scopeClock
	if scopeClock == nil {
		scopeClock = newCarderClock(scheduler.RealClock(), ctx.Done())
	}
	scopeRun := newScopeRunner(scopeClock, st, cfg.BundlePath, cfg.BundleFolders, logger)
	// The module scope hooks run inside the scope transaction (T028). Nil when no module has one.
	scopeRun.hook = hooks.host.ScopeHook(moduleDeps)
	// The module rows of a module that this build lacks become personal (T068).
	scopeRun.modules = hooks.host.Names()
	group = append(group, scopeRun)
	if isTeamOnly(cfg) {
		// In team-only mode the collectors ask the gate before storage. It defers until the
		// scope runner has a valid snapshot (fail closed).
		scopeRun.teamOnly = true
		if ccSet != nil {
			ccSet.setGate(newScopeGate(scopeRun.gateSnapshot))
		}
	}
	if ccSet != nil {
		wakeScope := scopeRun.Wake
		if profileRun != nil {
			wakeScope = func() {
				scopeRun.Wake()
				profileRun.Wake()
			}
		}
		ccSet.setWake(wakeScope)
	}
	// The module jobs start with the other runners, after the start hooks of Prepare (T023).
	if hooks.host != nil {
		jobClock := hooks.jobClock
		if jobClock == nil {
			jobClock = exthost.RealJobClock()
		}
		for _, jr := range hooks.host.JobRunners(moduleDeps, jobClock) {
			group = append(group, jr)
		}
		// One runner for each bundle section of the modules. Each loads once here, before the
		// runners start, and again on a bundle change (T031).
		for _, sr := range hooks.host.SectionRunners(ctx, moduleDeps, cfg.BundlePath, jobClock) {
			group = append(group, sr)
		}
	}
	var runner Runner = sched
	if len(group) > 1 {
		runner = group
	}
	lc := NewLifecycle(cfg, st, runner, logger,
		WithScheduler(sched),
		WithRunnerFailure(func(err error) {
			cancelRun(fmt.Errorf("%w: %w", errRunnerFailed, err))
		}))
	callHook(hooks.beforeStart)
	if err := lc.Start(ctx); err != nil {
		if ctx.Err() != nil {
			// A stop signal during the recovery: the requeue rolls back.
			code := ExitOK
			if err := st.Close(); err != nil {
				logger.Error("stop failed", "error", "close store: "+err.Error())
				code = ExitFailure
			}
			if c := earlyStop(); c != ExitOK {
				code = c
			}
			return code
		}
		logger.Error("start failed", "error", err.Error())
		_ = st.Close()
		fail(stderr, err)
		return ExitFailure
	}

	if hooks.afterStart != nil {
		hooks.afterStart(sched, st)
	}

	// Watchers run only with the default registry; a test registry has no
	// claude_code collectors. They stop before the store closes.
	stopWatchers := func() {}
	if ccSet != nil {
		stopCC := startClaudeCodeWatchers(ctx, st, sched, ccSet, logger)
		stopWatchers = stopCC

		if ccSet.md != nil {
			stopMD := startMarkdownWatchers(ctx, st, sched, ccSet.md, logger)
			stopWatchers = func() {
				stopMD()
				stopCC()
			}
		}
	}

	// The API starts after the runner and before "ready". A failure never stops
	// the daemon: it is logged once and shown by `status` (FR-008).
	apiSrv, apiSt := startAPI(ctx, cfg, logger, hub, apiControl{
		sched: sched, pause: pause, settings: st, outcomes: st, instOpt: instOpt,
		exchange: exchRunner, inst: inst, wakeCards: wakeCards, modHooks: modHooks, quality: qualityRun,
		stopper: stopRequester{logger: logger, cancel: cancelRun}, host: hooks.host,
		wakeCarder: wakeCarder,
		edition:    editionOf(hooks.moduleNames),
	})
	if apiSt.State != apiproto.APIOff {
		if err := publishAPIState(runPath, apiSt); err != nil {
			logger.Warn("run info update failed", "error", err.Error())
		}
	}

	logger.Info("ready", "pid", os.Getpid(), "version", version.Version, "data_dir", cfg.DataDir)
	if hooks.afterReady != nil {
		hooks.afterReady(logger)
	}
	<-ctx.Done()

	// The watchdog starts before anything of the stop sequence, so its limit
	// covers every step (and the test-only delay).
	guard := startStopGuard(cfg, logger, runPath, hooks)
	step := func(name string) {
		guard.step(name)
		logger.Info("stop step", "step", name)
	}
	if hooks.slowStop > 0 {
		// Test-only: keep the stop sequence slow (MEMORTEX_TEST_SLOW_STOP).
		time.Sleep(hooks.slowStop)
	}
	code := ExitOK
	// The API stops first, so no request reaches a closing store. It gets the
	// shutdown_timeout; open requests are cut when it ends (FR-008).
	step("api")
	apiCtx, cancelAPI := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	if err := apiSrv.stop(apiCtx); err != nil {
		logger.Warn("api stop incomplete", "error", err.Error())
	}
	cancelAPI()
	step("watchers")
	stopWatchers()
	step("lifecycle")
	if err := lc.Stop(stopReason(ctx)); err != nil {
		logger.Error("stop failed", "error", err.Error())
		code = ExitFailure
	}
	runInfoRemoved = true
	step("run_info")
	if err := retryRunInfoOp(func() error { return RemoveRunInfo(runPath) }); err != nil {
		logger.Error("run info remove failed", "error", err.Error())
		code = ExitFailure
	}
	if guard.done() {
		// The limit ended first: the watchdog ends the process with this code.
		code = ExitFailure
	}
	if errors.Is(context.Cause(ctx), errRunnerFailed) {
		// The scheduler failed: the daemon stopped itself with exit code 1.
		code = ExitFailure
		fail(stderr, context.Cause(ctx))
	}
	logger.Info("stopped", "reason", stopReason(ctx))
	return code
}

// stopGuardLimit is the limit of the stop watchdog of one run: the test-only
// override when it is set, else the limit from shutdown_timeout.
//
// @created-by T003
func stopGuardLimit(cfg config.Config, override time.Duration) time.Duration {
	if override > 0 {
		return override
	}
	return stopLimit(cfg.ShutdownTimeout)
}

// startStopGuard builds and starts the stop watchdog of one run. The test-only
// hooks replace its limit and its exit function.
//
// @created-by T003
func startStopGuard(cfg config.Config, logger *slog.Logger, runPath string, hooks *runHooks) *stopGuard {
	exit := hooks.exit
	if exit == nil {
		exit = os.Exit
	}
	dumpPath := filepath.Join(filepath.Dir(config.LogPath(cfg.DataDir)), stopDumpFile)
	guard := newStopGuard(logger, stopGuardLimit(cfg, hooks.stopLimit), dumpPath,
		func() error { return RemoveRunInfo(runPath) }, exit)
	guard.start()
	return guard
}

// ensureAgentSources creates the default source row of each agent collector
// that is on. An off collector gets no row.
//
// @created-by T010
// @spec FR-007
func ensureAgentSources(ctx context.Context, st *store.Store, off config.Collectors) error {
	if !off.Off(claudeCodeKind) {
		if err := ensureClaudeCodeSource(ctx, st); err != nil {
			return err
		}
	}
	if !off.Off(codexKind) {
		return ensureCodexSource(ctx, st)
	}
	return nil
}

// logCollectorSwitches logs one warning for each unknown key of the
// [collectors] table and one info record with the kinds that are off. It logs
// nothing when there is no problem and all collectors are on.
//
// @created-by T010
// @spec FR-010
func logCollectorSwitches(logger *slog.Logger, cfg config.Config) {
	for _, p := range cfg.CollectorProblems {
		logger.Warn("collectors config problem; the unknown key is ignored", "problem", collectorProblemText(p))
	}
	if off := cfg.Collectors.OffKinds(); len(off) > 0 {
		logger.Info("agent collectors off in the config", "kinds", strings.Join(off, ", "))
	}
}

// collectorKeyMax is the largest number of characters of an unknown key name
// in a log record.
//
// @created-by T010
const collectorKeyMax = 64

// collectorProblemText returns an unknown key problem as a one-line text. The
// key name is user text: it can be long, hold control characters or be a pasted
// secret. So the name loses its non-printable characters, then gets the full
// redactor, then the cut. A message of another form gives a fixed text.
//
// @created-by T010
// @spec FR-010
func collectorProblemText(p *config.Error) string {
	const prefix, suffix = "collectors.", ": unknown key"
	msg := "collectors" + suffix
	if rest, ok := strings.CutPrefix(p.Msg, prefix); ok {
		if name, ok := strings.CutSuffix(rest, suffix); ok {
			// Dropped before the redactor, so they cannot split a secret.
			name = strings.Map(func(r rune) rune {
				if !unicode.IsPrint(r) {
					return -1
				}
				return r
			}, name)
			msg = prefix + cutRunes(redact.Redact(name).Text, collectorKeyMax) + suffix
		}
	}
	safe := config.Error{Path: p.Path, Line: p.Line, Column: p.Column, Msg: msg}
	return oneLineText(redact.Secrets().Redact(safe.Error()).Text)
}

// callHook calls h when it is not nil.
//
// @created-by T030
// @spec FR-018
func callHook(h func()) {
	if h != nil {
		h()
	}
}

// acquireLockWithRetry takes the lock at path. While another process holds it,
// it retries every lockRetryStep for up to lockRetryWindow, then returns
// platform.ErrLocked. A cancelled ctx ends the wait with ctx.Err().
//
// @created-by T026
// @spec FR-013
// @spec FR-015
func acquireLockWithRetry(ctx context.Context, path string) (*platform.Lock, error) {
	deadline := time.Now().Add(lockRetryWindow)
	for {
		lock, err := platform.AcquireLock(path)
		if err == nil || !errors.Is(err, platform.ErrLocked) || !time.Now().Before(deadline) {
			return lock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(lockRetryStep):
		}
	}
}

// alreadyRunningMessage builds the "already running" line for the daemon that
// holds the lock. The details come from run.json; if it is missing or broken,
// the unknown fields show as "unknown".
//
// @created-by T026
// @spec FR-014
func alreadyRunningMessage(dataDir string) string {
	pid, since := "unknown", "unknown"
	if ri, err := ReadRunInfo(config.RunInfoPath(dataDir)); err == nil {
		pid = strconv.Itoa(ri.PID)
		since = ri.StartedAt.Format(time.RFC3339)
	}
	return fmt.Sprintf("memortex is already running (pid %s, since %s, data %s)", pid, since, dataDir)
}

// logMode names the command that opens the logger.
//
// @created-by T047
// @spec FR-023
type logMode int

const (
	// logModeRun is the run command: JSON to the log file, and text to stderr
	// when stderr is a terminal. Only the run daemon owns the log file.
	logModeRun logMode = iota
	// logModeMCP is the mcp command: stdout carries only the protocol, so logs
	// go to stderr only and the MCP host keeps them. mcp never opens the log
	// file, so only one process rotates it (research R9).
	logModeMCP
)

// stderrIsTerminal reports whether w is a terminal. It is a variable so a test
// can fake a console.
//
// @created-by T047
// @spec FR-023
var stderrIsTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && platform.IsTerminal(f)
}

// newLogger builds the daemon logger (FR-023, FR-024, FR-027).
//
// In logModeRun the JSON handler writes to the rotating log file in the logs
// folder (cfg.LogMaxSizeMB, cfg.LogMaxFiles), and a text handler writes to
// stderr when stderr is a terminal. If the log file cannot be opened, newLogger
// prints one warning to stderr and logs to stderr only, so no log line is lost.
//
// In logModeMCP only a text handler writes to stderr; the log file is never
// opened, because the run daemon owns it.
//
// All handlers use the same guard. The returned close function closes the log
// file; it is never nil.
//
// @created-by T047
// @spec FR-023
// @spec FR-024
// @spec FR-027
func newLogger(cfg config.Config, stderr io.Writer, mode logMode) (*slog.Logger, func() error, error) {
	level, err := logging.ParseLevel(cfg.LogLevel)
	if err != nil {
		return nil, nil, err
	}
	opts := logging.HandlerOptions(level)
	noClose := func() error { return nil }

	if mode == logModeMCP {
		return slog.New(slog.NewTextHandler(stderr, opts)), noClose, nil
	}

	var handlers []slog.Handler
	closeFn := noClose

	// Config validates both settings; a zero value (a hand-built Config) gets
	// the same default as config.Resolve.
	sizeMB := cfg.LogMaxSizeMB
	if sizeMB < 1 {
		sizeMB = config.DefaultLogMaxSizeMB
	}
	maxFiles := cfg.LogMaxFiles
	if maxFiles < 1 {
		maxFiles = config.DefaultLogMaxFiles
	}
	maxBytes := int64(sizeMB) * 1024 * 1024
	rw, err := logging.NewRotatingWriter(config.LogPath(cfg.DataDir), maxBytes, maxFiles)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex: log file disabled: %v\n", err)
	} else {
		handlers = append(handlers, slog.NewJSONHandler(rw, opts))
		closeFn = rw.Close
	}
	if err != nil || stderrIsTerminal(stderr) {
		handlers = append(handlers, slog.NewTextHandler(stderr, opts))
	}
	return slog.New(logging.Tee(handlers...)), closeFn, nil
}

// runInfoRetryWindow is how long run retries a failed write or remove of
// run.json. On Windows a concurrent `status` that reads run.json keeps the file
// open for a moment, and a replace or delete fails with "Access is denied".
//
// @created-by T026
// @spec FR-004
const runInfoRetryWindow = time.Second

// runInfoRetryStep is the pause between two run.json attempts.
//
// @created-by T026
// @spec FR-004
const runInfoRetryStep = 10 * time.Millisecond

// retryRunInfoOp runs op until it succeeds or runInfoRetryWindow ends, and
// returns the last error.
//
// @created-by T026
// @spec FR-004
func retryRunInfoOp(op func() error) error {
	deadline := time.Now().Add(runInfoRetryWindow)
	for {
		err := op()
		if err == nil || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(runInfoRetryStep)
	}
}

// writeOwnRunInfo writes run.json for the current process. It retries for a
// short time while a reader keeps the old file open.
//
// @created-by T020
// @modified-by T026
// @spec FR-003
// @spec FR-014
func writeOwnRunInfo(path, dataDir string) error {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	ri := RunInfo{
		PID:       os.Getpid(),
		StartedAt: time.Now().UTC(),
		Version:   version.Version,
		Exe:       exe,
		DataDir:   dataDir,
	}
	return retryRunInfoOp(func() error { return WriteRunInfo(path, ri) })
}

// stopReason names why the run ended: "signal" for a stop signal, "request" for
// POST /shutdown, "runner
// failed" when the scheduler failed, else "context".
//
// @created-by T020
// @spec FR-003
func stopReason(ctx context.Context) string {
	if errors.Is(context.Cause(ctx), errStopSignal) {
		return "signal"
	}
	if errors.Is(context.Cause(ctx), errStopRequest) {
		return "request"
	}
	if errors.Is(context.Cause(ctx), errRunnerFailed) {
		return "runner failed"
	}
	return "context"
}

// fail writes a one-line error to stderr.
//
// @created-by T020
// @spec FR-003
func fail(w io.Writer, err error) {
	_, _ = fmt.Fprintf(w, "memortex: %v\n", err)
}

// storeOpenError describes a failed store open for the user. A store with a
// newer schema version gets a clear message with the file version; any other
// error keeps the path and the cause.
//
// @created-by T022
// @spec FR-003
// @spec FR-004
func storeOpenError(path string, err error) error {
	var tooNew *store.SchemaTooNewError
	if errors.As(err, &tooNew) {
		return fmt.Errorf("store schema version %d is newer than this program", tooNew.Found)
	}
	return fmt.Errorf("open store %s: %w", path, err)
}

// isTeamOnly reports whether the instance runs in team-only mode (instance.mode, FR-020).
//
// @created-by T031
// @spec FR-020
func isTeamOnly(cfg config.Config) bool {
	return cfg.InstanceMode == instanceModeTeamOnly
}

// instanceModeTeamOnly is the value of instance.mode for a team-only instance.
const instanceModeTeamOnly = "team-only"

// teamOnlyStartText is the fixed start error of team-only mode with personal rows (FR-023).
const teamOnlyStartText = "team-only mode needs a database with team items only; set a new data folder (--data-dir)"

// checkTeamOnlyStart refuses the start of a team-only instance whose database holds a personal
// row. It returns ExitOK in normal mode and for a clean database, ExitUsage with the fixed
// message for personal rows, and ExitFailure when the count fails.
//
// @created-by T031
// @spec FR-023
func checkTeamOnlyStart(ctx context.Context, cfg config.Config, st *store.Store, stderr io.Writer) int {
	if !isTeamOnly(cfg) {
		return ExitOK
	}
	counts, err := st.CountPersonal(ctx)
	if err != nil {
		if ctx.Err() == nil {
			fail(stderr, fmt.Errorf("team-only start check: %w", err))
		}
		return ExitFailure
	}
	if counts.Total() > 0 {
		_, _ = fmt.Fprintln(stderr, "memortex: "+teamOnlyStartText)
		return ExitUsage
	}
	return ExitOK
}

// registerProfileKind adds the profile.md source and its job factory. Team-only mode adds
// neither: profile cards are personal, so no profile card comes from profile.md (FR-022).
//
// @created-by T031
// @spec FR-022
func registerProfileKind(ctx context.Context, reg *scheduler.Registry, st *store.Store, cfg config.Config, logger *slog.Logger) error {
	if isTeamOnly(cfg) {
		return nil
	}
	if err := ensureProfileSource(ctx, st); err != nil {
		return err
	}
	reg.Register(profileKind, profileFactory(st, cfg, logger))
	return nil
}
