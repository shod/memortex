# Contract: Scheduler (Go, `internal/app/scheduler`)

Later features (collectors 004+, export 010) use this contract to add background work.

```go
// Trigger says why a run started; it goes to sync_runs.trigger.
type Trigger string // "timer" | "manual"

// Result is what a job reports. Partial maps to sync_runs.status = "partial".
type Result struct {
    ItemsSeen, ItemsNew, ItemsUpdated, CardsCreated int
    CostUSD                                         float64
    Partial                                         bool
}

// Job runs one sync of one source. It must return soon after ctx is cancelled.
// It must not log collected text (spec FR-026).
type Job interface {
    Run(ctx context.Context, trig Trigger) (Result, error)
}

// JobError is the only error whose text the scheduler stores in sync_runs.error and logs.
// SafeMsg must not contain collected text. Any other error is stored and logged as
// "job failed: <Go type name>" (constitution II).
type JobError struct {
    Kind    string // e.g. "io", "parse", "budget"
    SafeMsg string
    Err     error  // cause; never stored or logged
}

// Factory builds a job for a source row. The scheduler calls it when the source first becomes due.
type Factory func(src store.Source) (Job, error)

type Registry struct{ /* kind -> Factory */ }
func (r *Registry) Register(kind string, f Factory)

// Clock is the time source. Mono counts monotonic time only; Wall has no monotonic reading.
// The due rule uses both, so tests can move them apart (sleep, clock change).
type Clock interface {
    Mono() time.Duration                 // monotonic time since a fixed origin
    Wall() time.Time                     // wall clock (Round(0))
    NewTicker(d time.Duration) Ticker
}
type Ticker interface {
    C() <-chan time.Time
    Stop()
}
func RealClock() Clock

type Scheduler struct{ /* ... */ }
func New(st *store.Store, reg *Registry, opts ...Option) *Scheduler // WithClock, WithLogger, WithTick, WithAfterTick
func (s *Scheduler) Run(ctx context.Context) error // returns after ctx is done and all jobs ended
func (s *Scheduler) Wait(timeout time.Duration) bool // true if all jobs ended before timeout
func (s *Scheduler) Trigger(sourceID int64)         // non-blocking; merged if the source is busy
func (s *Scheduler) TriggerAll()
```

`WithAfterTick(f)` sets a hook that `Run` calls after each ticker-driven planning pass, once the
jobs of that pass are started and counted by `Wait`. Tests use it with `schedtest.FakeClock`
(`internal/app/scheduler/schedtest`: `AdvanceMono`, `JumpWall`, `Tick`).

Guarantees:

- At most one running job per source.
- The first run of each enabled source starts within one tick (30 s) after `Run`.
- A source is due when it is idle and the monotonic or the wall time since its last start is at
  least its interval. Any number of missed intervals gives at most one run.
- The source list and the intervals are reloaded from the store on every tick.
- Each run is recorded with `StartSyncRun` and `FinishSyncRun`. An error or a panic gives
  `failed`, and the scheduler keeps running. The stored and logged error text follows the
  `JobError` rule above; a panic value is never stored or logged, only `job panicked`.
- A source with an unknown kind gives one warning per daemon life and is skipped.
- A job is built once per source and reused; it is rebuilt only when the source kind changes or the
  source is disabled/removed and comes back. Collectors read changed config on their own.

## Store methods used

New in this feature (`internal/store/runtime.go`):

- `ListSources(ctx) ([]Source, error)` — all sources, for the planning tick.
- `LastSyncs(ctx) (map[int64]LastSync, error)` — last finished run per source, for `status`.
- `Status(ctx) (StatusCounts, error)` — the `v_status` view, for `status`.
- `RequeueProcessing(ctx) (int64, error)` — `processing` → `pending`, writer only.

From feature 001: `StartSyncRun`, `FinishSyncRun`.
