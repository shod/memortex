package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shod/memortex/internal/store"
)

// DefaultTick is the period of the planning loop (research R8).
//
// @created-by T031
// @spec FR-028
const DefaultTick = 30 * time.Second

// MinInterval is the lowest sync interval; lower store values are raised to it.
//
// @created-by T031
// @spec FR-032
const MinInterval = 60 * time.Second

// syncSourceKind is the kind of the sources that hold the cards of a foreign
// instance. The exchange runner fills them, so the scheduler never runs them.
//
// @created-by T033
// @spec FR-006
const syncSourceKind = "brain_sync"

const (
	// triggerBuffer is the size of the queue between Trigger and the Run loop.
	triggerBuffer = 64
	// finishTimeout limits the store write that closes a run after shutdown.
	finishTimeout = 5 * time.Second
)

// Scheduler plans and runs the jobs of the enabled sources. One goroutine plans;
// one goroutine runs each active job. An idle source costs no goroutine.
//
// @created-by T031
// @modified-by T035
// @modified-by T032
// @modified-by T052
// @modified-by T009
// @spec FR-028
// @spec FR-029
type Scheduler struct {
	st        *store.Store
	reg       *Registry
	clock     Clock
	log       *slog.Logger
	tick      time.Duration
	afterTick func()
	events    func(Event)
	paused    func() bool
	offKinds  []string // set by New only; read by the Run goroutine

	// states and warned belong to the Run goroutine.
	states map[int64]*sourceState
	warned map[string]struct{}

	trigMu sync.Mutex
	active bool // Run is listening; guarded by trigMu
	trigs  chan triggerReq

	// running counts the active jobs and the planning pass in progress, so
	// Wait never reports "all ended" while a pass can still start a job.
	jobsMu  sync.Mutex
	running int
	idle    chan struct{} // closed when running drops to zero
}

// sourceState is what the scheduler remembers about one source.
//
// @created-by T035
type sourceState struct {
	kind      string
	job       Job
	busy      atomic.Bool
	started   bool          // false until the first timer or manual run starts
	lastMono  time.Duration // start of the last timer or manual run
	lastWall  time.Time     // start of the last timer or manual run
	factFails bool          // the factory failed and the failure was logged
}

// triggerReq is one request from Trigger or TriggerAll.
//
// @created-by T035
type triggerReq struct {
	id   int64
	all  bool
	trig Trigger
	// ids and reply are set by TriggerSources: empty ids mean all enabled
	// sources; the Run loop sends one report to reply or closes it.
	ids   []int64
	reply chan TriggerReport
}

// Option changes a Scheduler.
//
// @created-by T031
type Option func(*Scheduler)

// WithClock sets the clock (default RealClock).
//
// @created-by T031
func WithClock(c Clock) Option { return func(s *Scheduler) { s.clock = c } }

// WithLogger sets the logger (default slog.Default).
//
// @created-by T031
func WithLogger(l *slog.Logger) Option { return func(s *Scheduler) { s.log = l } }

// WithTick sets the planning period (default DefaultTick).
//
// @created-by T031
func WithTick(d time.Duration) Option { return func(s *Scheduler) { s.tick = d } }

// WithAfterTick sets a hook that Run calls after every planning pass driven by
// the ticker, when all jobs of that pass are started and counted by Wait. Tests
// use it to wait for a tick to be processed.
//
// @created-by T031
func WithAfterTick(f func()) Option { return func(s *Scheduler) { s.afterTick = f } }

// WithPaused sets the user pause check. While f reports true the scheduler
// starts no new run (timer, watcher or manual trigger); running jobs end
// normally. Without this option the scheduler is never paused.
//
// A nil f means the scheduler is never paused.
//
// @created-by T043
// @modified-by T051
// @spec FR-021
func WithPaused(f func() bool) Option { return func(s *Scheduler) { s.paused = f } }

// WithOffKinds sets the source kinds whose collector is off in the config. The
// scheduler starts no run and builds no job for a source of such a kind. The
// scheduler keeps its own copy of kinds. Without this option no kind is off.
//
// @created-by T006
// @modified-by T009
// @spec FR-002
// @spec FR-008
func WithOffKinds(kinds []string) Option {
	kinds = slices.Clone(kinds)
	return func(s *Scheduler) { s.offKinds = kinds }
}

// isOff reports whether the collector of the source is off in the config. Every
// path that starts runs must skip such a source.
//
// @created-by T009
// @spec FR-002
// @spec FR-012
func (s *Scheduler) isOff(src store.Source) bool { return slices.Contains(s.offKinds, src.Kind) }

// Event is one scheduler event for the local API stream. The scheduler does not
// know the API types: Name and Attrs map to the event name and data fields.
// Attrs hold the fields of specs/007-local-api/contracts/events.md, except the
// time, which the receiver adds.
//
// @created-by T025
// @spec FR-031
type Event struct {
	Name  string
	Attrs map[string]any
}

// WithEvents sets a receiver for the scheduler events (sync.started,
// sync.finished, segment.queued). The receiver must not block. Without this
// option the scheduler sends no events.
//
// @created-by T025
// @modified-by T032
// @spec FR-031
func WithEvents(f func(Event)) Option { return func(s *Scheduler) { s.events = f } }

// emit sends an event to the receiver, if there is one. Attrs hold only the
// source name, counters, the trigger and the status: never collected text.
//
// @created-by T032
// @spec FR-031
func (s *Scheduler) emit(name string, attrs map[string]any) {
	if s.events != nil {
		s.events(Event{Name: name, Attrs: attrs})
	}
}

// New returns a scheduler that reads sources from st and builds jobs with reg.
//
// @created-by T031
// @modified-by T035
func New(st *store.Store, reg *Registry, opts ...Option) *Scheduler {
	s := &Scheduler{
		st: st, reg: reg, clock: RealClock(), log: slog.Default(), tick: DefaultTick,
		states: make(map[int64]*sourceState),
		warned: make(map[string]struct{}),
		trigs:  make(chan triggerReq, triggerBuffer),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Run plans and runs jobs until ctx is done and all jobs ended. It returns nil
// after a clean stop. Requests sent with Trigger before Run starts or after it
// ends are dropped (with a debug log record).
//
// Run blocks until every job has ended. A job that ignores the cancel keeps Run
// blocked; Lifecycle abandons such a job (and this goroutine) after
// ShutdownTimeout, and the process exits soon after.
//
// @created-by T031
// @modified-by T035
// @spec FR-028
func (s *Scheduler) Run(ctx context.Context) error {
	tk := s.clock.NewTicker(s.tick)
	defer tk.Stop()

	s.trigMu.Lock()
	s.active = true
	s.trigMu.Unlock()

	for {
		if ctx.Err() != nil {
			// select picks a ready case at random: do not start a pass after the cancel.
			s.deactivate()
			s.waitIdle()
			return nil
		}
		select {
		case <-ctx.Done():
			s.deactivate()
			s.waitIdle()
			return nil
		case <-tk.C():
			s.plan(ctx)
			if s.afterTick != nil {
				s.afterTick()
			}
		case req := <-s.trigs:
			if req.reply != nil {
				s.handleSources(ctx, req)
			} else {
				s.handleTrigger(ctx, req)
			}
		}
	}
}

// deactivate stops accepting triggers and drops the queued ones.
//
// @created-by T035
func (s *Scheduler) deactivate() {
	s.trigMu.Lock()
	s.active = false
	s.trigMu.Unlock()
	for {
		select {
		case req := <-s.trigs:
			if req.reply != nil {
				close(req.reply) // the caller gets an error, not a hang
			}
		default:
			return
		}
	}
}

// Wait reports whether all jobs ended before the timeout. A planning pass in
// progress counts as a job: it can still start one.
//
// @created-by T031
// @modified-by T035
// @spec FR-016
func (s *Scheduler) Wait(timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		s.jobsMu.Lock()
		if s.running == 0 {
			s.jobsMu.Unlock()
			return true
		}
		idle := s.idle
		s.jobsMu.Unlock()
		select {
		case <-idle:
		case <-timer.C:
			return false
		}
	}
}

// waitIdle blocks until no job runs.
//
// @created-by T035
func (s *Scheduler) waitIdle() {
	for {
		s.jobsMu.Lock()
		if s.running == 0 {
			s.jobsMu.Unlock()
			return
		}
		idle := s.idle
		s.jobsMu.Unlock()
		<-idle
	}
}

// jobStarted counts a job (or a planning pass) before it starts, so Wait sees it.
//
// @created-by T035
func (s *Scheduler) jobStarted() {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	if s.running == 0 {
		s.idle = make(chan struct{})
	}
	s.running++
}

// jobEnded removes a job (or a planning pass) from the count.
//
// @created-by T035
func (s *Scheduler) jobEnded() {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	s.running--
	if s.running == 0 {
		close(s.idle)
	}
}

// Trigger requests an immediate run of one source. It never blocks. A request
// for a busy, disabled or unknown source, or for a source of an off kind,
// starts nothing and is not queued.
//
// @created-by T031
// @modified-by T035
// @modified-by T006
// @modified-by T009
// @spec FR-033
func (s *Scheduler) Trigger(sourceID int64) { s.TriggerWith(sourceID, TriggerManual) }

// TriggerWith is Trigger with a chosen trigger value; the run and its
// sync_runs row carry it. It never blocks.
//
// @created-by T006
// @spec FR-033
func (s *Scheduler) TriggerWith(sourceID int64, trig Trigger) {
	s.send(triggerReq{id: sourceID, trig: trig})
}

// TriggerAll requests an immediate run of every enabled source whose kind is not
// off. It never blocks.
//
// @created-by T031
// @modified-by T035
// @modified-by T009
// @spec FR-033
func (s *Scheduler) TriggerAll() { s.send(triggerReq{all: true}) }

// TriggerReport tells what TriggerSources did with each requested source.
// A source that is unknown or disabled is in no list. A source of an off kind
// is only in Off, also while paused.
//
// @created-by T044
// @modified-by T006
// @modified-by T009
// @spec FR-020
// @spec FR-008
type TriggerReport struct {
	Started []int64 // sources whose run started now
	Busy    []int64 // sources with a running job; no second run started
	Paused  []int64 // sources not started because of the user pause
	Off     []int64 // enabled sources not started because their kind is off
}

// TriggerSources requests an immediate run of the given sources (all enabled
// sources when ids is empty). The Run loop handles the request and the answer
// comes back before the started jobs end. It returns an error, and starts
// nothing, when ctx ends or Run is not running.
//
// @created-by T044
// @modified-by T052
// @spec FR-020
// @spec FR-021
func (s *Scheduler) TriggerSources(ctx context.Context, ids []int64) (TriggerReport, error) {
	if err := ctx.Err(); err != nil {
		return TriggerReport{}, err
	}
	// The reply channel is buffered, so the Run loop never blocks on a gone caller.
	reply := make(chan TriggerReport, 1)
	req := triggerReq{ids: slices.Clone(ids), trig: TriggerManual, reply: reply}
	if err := s.sendRequest(req); err != nil {
		return TriggerReport{}, err
	}
	select {
	case rep, ok := <-reply:
		if !ok {
			return TriggerReport{}, errNoReply
		}
		return rep, nil
	case <-ctx.Done():
		return TriggerReport{}, ctx.Err()
	}
}

// errNoReply is returned by TriggerSources when the Run loop ended or failed
// before it could answer.
//
// @created-by T052
var errNoReply = errors.New("scheduler: request was not answered; the scheduler stopped or failed")

// sendRequest queues a request that wants a reply, without blocking. It returns
// an error when Run is not active or the queue is full.
//
// @created-by T052
// @spec FR-020
func (s *Scheduler) sendRequest(req triggerReq) error {
	s.trigMu.Lock()
	defer s.trigMu.Unlock()
	if !s.active {
		return errNotRunning
	}
	select {
	case s.trigs <- req:
		return nil
	default:
		return errQueueFull
	}
}

// errNotRunning and errQueueFull are the errors of sendRequest.
//
// @created-by T052
var (
	errNotRunning = errors.New("scheduler: not running")
	errQueueFull  = errors.New("scheduler: trigger queue is full")
)

// send queues a request without blocking; it drops the request when Run is not
// active or the queue is full, and logs a debug record for the drop.
//
// @created-by T035
func (s *Scheduler) send(req triggerReq) {
	s.trigMu.Lock()
	defer s.trigMu.Unlock()
	if !s.active {
		s.logDropped(req, "scheduler not running")
		return
	}
	select {
	case s.trigs <- req:
	default:
		s.logDropped(req, "queue full")
	}
}

// logDropped logs a debug record for a dropped trigger request.
//
// @created-by T035
func (s *Scheduler) logDropped(req triggerReq, reason string) {
	if req.all {
		s.log.Debug("scheduler: trigger dropped", "source_id", "all", "reason", reason)
		return
	}
	s.log.Debug("scheduler: trigger dropped", "source_id", req.id, "reason", reason)
}

// beginPass counts a planning pass like a job and reports whether the pass may
// run: after the cancel it may not. The caller must call s.jobEnded when the
// pass ends, also when beginPass reports false.
//
// @created-by T035
func (s *Scheduler) beginPass(ctx context.Context) bool {
	s.jobStarted()
	return ctx.Err() == nil
}

// isPaused reports whether the user pause is on. It logs a debug record when it
// is, so a dropped start is visible. A nil check means never paused.
//
// @created-by T051
// @spec FR-021
func (s *Scheduler) isPaused(what string) bool {
	if s.paused == nil || !s.paused() {
		return false
	}
	s.log.Debug("scheduler: paused; no run started", "request", what)
	return true
}

// plan runs one planning pass: it reloads the sources and starts every due,
// idle source whose kind is not off. While paused it starts nothing and keeps
// the due times as they are, so the first pass after the resume starts the
// sources that are due.
//
// @created-by T035
// @modified-by T051
// @modified-by T009
// @spec FR-028
// @spec FR-030
// @spec FR-032
// @spec FR-021
func (s *Scheduler) plan(ctx context.Context) {
	defer s.jobEnded()
	if !s.beginPass(ctx) {
		return
	}
	if s.isPaused("timer") {
		return
	}
	srcs, err := s.st.ListSources(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("scheduler: cannot list sources", "error", err)
		}
		return
	}
	s.forget(srcs)
	mono, wall := s.clock.Mono(), s.clock.Wall()
	for _, src := range srcs {
		if !src.Enabled || s.isOff(src) {
			continue
		}
		st := s.states[src.ID]
		if st != nil && st.busy.Load() {
			continue // a missed start is skipped, not queued
		}
		if st != nil && st.started && !s.due(src, st, mono, wall) {
			continue
		}
		s.start(ctx, src, TriggerTimer)
	}
}

// handleTrigger starts the sources named by a Trigger or TriggerAll request.
//
// @created-by T035
// @modified-by T006
// @modified-by T051
// @modified-by T009
// @spec FR-033
// @spec FR-021
// @spec FR-008
func (s *Scheduler) handleTrigger(ctx context.Context, req triggerReq) {
	defer s.jobEnded()
	if !s.beginPass(ctx) {
		return
	}
	if s.isPaused("trigger") {
		return
	}
	srcs, err := s.st.ListSources(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("scheduler: cannot list sources", "error", err)
		}
		return
	}
	s.forget(srcs)
	trig := req.trig
	if trig == "" {
		trig = TriggerManual
	}
	for _, src := range srcs {
		if !src.Enabled || s.isOff(src) || (!req.all && src.ID != req.id) {
			continue
		}
		if st := s.states[src.ID]; st != nil && st.busy.Load() {
			continue // merged into the run that is active
		}
		s.start(ctx, src, trig)
	}
}

// handleSources answers a TriggerSources request: it starts the idle enabled
// sources, reports the busy ones and the ones of an off kind, and starts nothing
// while paused. It sends one report to req.reply, or closes it when it cannot
// answer.
//
// @created-by T052
// @modified-by T009
// @spec FR-020
// @spec FR-021
// @spec FR-008
func (s *Scheduler) handleSources(ctx context.Context, req triggerReq) {
	defer s.jobEnded()
	if !s.beginPass(ctx) {
		close(req.reply)
		return
	}
	srcs, err := s.st.ListSources(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("scheduler: cannot list sources", "error", err)
		}
		close(req.reply)
		return
	}
	s.forget(srcs)
	paused := s.isPaused("trigger-sources")
	var rep TriggerReport
	for _, src := range srcs {
		if !src.Enabled || (len(req.ids) > 0 && !slices.Contains(req.ids, src.ID)) {
			continue
		}
		switch st := s.states[src.ID]; {
		case s.isOff(src):
			rep.Off = append(rep.Off, src.ID) // wins over the pause: a resume starts no run
		case paused:
			rep.Paused = append(rep.Paused, src.ID)
		case st != nil && st.busy.Load():
			rep.Busy = append(rep.Busy, src.ID)
		case s.start(ctx, src, req.trig):
			rep.Started = append(rep.Started, src.ID)
		}
	}
	req.reply <- rep
}

// forget drops the state of the sources that are gone or disabled, once their
// run has ended.
//
// @created-by T035
// @spec FR-032
func (s *Scheduler) forget(srcs []store.Source) {
	enabled := make(map[int64]bool, len(srcs))
	for _, src := range srcs {
		enabled[src.ID] = src.Enabled
	}
	for id, st := range s.states {
		if !enabled[id] && !st.busy.Load() {
			delete(s.states, id)
		}
	}
}

// due applies the due rule: the monotonic or the wall time since the last start
// is at least the interval. A wall clock moved back gives a negative elapsed
// time and so no run.
//
// @created-by T035
// @spec FR-030
func (s *Scheduler) due(src store.Source, st *sourceState, mono time.Duration, wall time.Time) bool {
	iv := s.interval(src)
	return mono-st.lastMono >= iv || wall.Sub(st.lastWall) >= iv
}

// interval returns the interval of a source, raised to MinInterval with one
// warning per source.
//
// @created-by T035
// @spec FR-032
func (s *Scheduler) interval(src store.Source) time.Duration {
	iv := time.Duration(src.SyncIntervalS) * time.Second
	if iv >= MinInterval {
		return iv
	}
	if s.warnOnce(fmt.Sprintf("interval:%d", src.ID)) {
		s.log.Warn("scheduler: sync interval is below the minimum and was raised",
			"source_id", src.ID, "source", src.Name, "minimum", MinInterval.String())
	}
	return MinInterval
}

// warnOnce reports true the first time it sees the key.
//
// @created-by T035
func (s *Scheduler) warnOnce(key string) bool {
	if _, ok := s.warned[key]; ok {
		return false
	}
	s.warned[key] = struct{}{}
	return true
}

// start begins a run of an idle source: it finds or builds the job and starts
// one goroutine. A source with an unknown kind or a failing factory gets a
// warning and no run. Nothing starts after ctx is cancelled.
//
// A job is built once per source and reused. It is rebuilt only when the
// source kind changes or the source is disabled or removed and comes back.
//
// It reports whether a run started.
//
// @created-by T035
// @modified-by T052
// @modified-by T033
// @spec FR-029
// @spec FR-031
func (s *Scheduler) start(ctx context.Context, src store.Source, trig Trigger) bool {
	if ctx.Err() != nil {
		return false
	}
	if src.Kind == syncSourceKind {
		return false // the exchange runner owns these sources; no job and no warning
	}
	st := s.states[src.ID]
	if st == nil || st.kind != src.Kind {
		st = &sourceState{kind: src.Kind}
		s.states[src.ID] = st
	}
	if st.job == nil {
		factory, ok := s.reg.lookup(src.Kind)
		if !ok {
			if s.warnOnce(fmt.Sprintf("kind:%d", src.ID)) {
				s.log.Warn("scheduler: no job factory for source kind; source skipped",
					"source_id", src.ID, "source", src.Name, "kind", src.Kind)
			}
			return false
		}
		job, err := factory(src)
		if err != nil {
			if !st.factFails {
				st.factFails = true
				s.log.Warn("scheduler: cannot build job; will retry",
					"source_id", src.ID, "kind", src.Kind, "error", safeErrorText(err))
			}
			return false
		}
		st.job, st.factFails = job, false
	}
	if ctx.Err() != nil {
		return false // the factory can be slow: the cancel may have come meanwhile
	}
	st.busy.Store(true)
	if trig != TriggerWatcher {
		// A watcher run reads only the changed files. It must not take the
		// place of a timer run, or constant activity postpones the full run.
		st.started = true
		st.lastMono, st.lastWall = s.clock.Mono(), s.clock.Wall()
	}

	job := st.job
	s.jobStarted()
	go func() {
		defer s.jobEnded()
		defer st.busy.Store(false)
		s.execute(ctx, src, job, trig)
	}()
	return true
}

// execute runs one job and records the run in sync_runs.
//
// @created-by T035
// @modified-by T006
// @modified-by T032
// @spec FR-031
func (s *Scheduler) execute(ctx context.Context, src store.Source, job Job, trig Trigger) {
	runID, err := s.st.StartSyncRun(ctx, src.ID, string(trig))
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("scheduler: cannot open sync run", "source_id", src.ID, "error", err)
		}
		return
	}
	s.emit("sync.started", map[string]any{"source": src.Name, "trigger": string(trig)})
	began := s.clock.Mono()
	res, runErr, panicked := runJob(ctx, job, trig)
	elapsed := s.clock.Mono() - began

	run := store.SyncRun{
		ID: runID, Status: "ok",
		ItemsSeen: res.ItemsSeen, ItemsNew: res.ItemsNew, ItemsUpdated: res.ItemsUpdated,
		CardsCreated: res.CardsCreated, CostUSD: res.CostUSD,
		SegmentsNew: res.SegmentsNew, SegmentsSkipped: res.SegmentsSkipped,
		LinesTotal: res.LinesTotal, ParseErrors: res.ParseErrors,
	}
	switch {
	case panicked:
		run.Status, run.Error = "failed", panicText
	case runErr != nil:
		run.Status, run.Error = "failed", safeErrorText(runErr)
	case res.Partial:
		run.Status = "partial"
	}
	if run.Error != "" {
		s.log.Warn("scheduler: sync run failed",
			"source_id", src.ID, "kind", src.Kind, "trigger", string(trig), "error", run.Error)
	}

	// A run that ends during shutdown must still be recorded.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := s.st.FinishSyncRun(fctx, run); err != nil {
		s.log.Warn("scheduler: cannot finish sync run", "source_id", src.ID, "run_id", runID, "error", err)
	}

	s.emit("sync.finished", map[string]any{
		"source": src.Name, "status": run.Status,
		"items_new": res.ItemsNew, "items_updated": res.ItemsUpdated,
		"segments_new": res.SegmentsNew, "segments_skipped": res.SegmentsSkipped,
		"parse_errors": res.ParseErrors, "duration_ms": elapsed.Milliseconds(),
	})
	if res.SegmentsNew > 0 {
		s.emit("segment.queued", map[string]any{"source": src.Name, "count": res.SegmentsNew})
	}
}

// runJob calls job.Run and turns a panic into a flag. The panic value is
// dropped: it can hold collected text.
//
// @created-by T035
// @spec FR-031
func runJob(ctx context.Context, job Job, trig Trigger) (res Result, err error, panicked bool) {
	defer func() {
		if recover() != nil {
			res, err, panicked = Result{}, nil, true
		}
	}()
	res, err = job.Run(ctx, trig)
	return res, err, false
}
