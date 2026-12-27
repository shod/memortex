package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/shod/memortex/internal/store"
)

// Trigger says why a run started; it goes to sync_runs.trigger.
//
// @created-by T031
// @spec FR-028
type Trigger string

const (
	// TriggerTimer marks a run started by the planning loop.
	//
	// @created-by T031
	TriggerTimer Trigger = "timer"
	// TriggerManual marks a run requested by another part of the daemon.
	//
	// @created-by T031
	TriggerManual Trigger = "manual"
	// TriggerWatcher marks a run requested by a file watcher.
	//
	// @created-by T006
	TriggerWatcher Trigger = "watcher"
)

// Result is what a job reports. Partial maps to sync_runs.status = "partial".
//
// @created-by T031
// @modified-by T006
// @spec FR-028
type Result struct {
	ItemsSeen, ItemsNew, ItemsUpdated, CardsCreated int
	CostUSD                                         float64
	Partial                                         bool

	// Collector counters; they go to sync_runs (schema version 2).
	//
	// @created-by T006
	SegmentsNew, SegmentsSkipped, LinesTotal, ParseErrors int
}

// Job runs one sync of one source. It must return soon after ctx is cancelled.
// It must not log collected text.
//
// @created-by T031
// @spec FR-028
type Job interface {
	Run(ctx context.Context, trig Trigger) (Result, error)
}

// JobError is the only error whose text the scheduler stores in sync_runs.error
// and logs. SafeMsg must not contain collected text.
//
// @created-by T031
// @spec FR-026
type JobError struct {
	Kind    string // e.g. "io", "parse", "budget"
	SafeMsg string
	Err     error // cause; never stored or logged
}

// Error returns the safe text of the error.
//
// @created-by T031
func (e *JobError) Error() string { return e.Kind + ": " + e.SafeMsg }

// Unwrap returns the cause.
//
// @created-by T031
func (e *JobError) Unwrap() error { return e.Err }

// Factory builds a job for a source row. The scheduler calls it when the source
// first becomes due.
//
// @created-by T031
type Factory func(src store.Source) (Job, error)

// Registry maps a source kind to a job factory.
//
// @created-by T031
type Registry struct {
	mu        sync.Mutex
	factories map[string]Factory
}

// NewRegistry returns an empty registry.
//
// @created-by T031
func NewRegistry() *Registry {
	return &Registry{factories: make(map[string]Factory)}
}

// Register adds the factory of a source kind.
//
// @created-by T031
func (r *Registry) Register(kind string, f Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[kind] = f
}

// safeErrorText returns the text the scheduler may store and log for err: the
// text of a JobError, otherwise "job failed: <Go type name>". The type name is
// the one of the outermost error; the error text is never used.
//
// @created-by T031
// @modified-by T034
// @spec FR-026
func safeErrorText(err error) string {
	if err == nil {
		return ""
	}
	var je *JobError
	if errors.As(err, &je) {
		return je.Kind + ": " + je.SafeMsg
	}
	return fmt.Sprintf("job failed: %T", err)
}

// panicText is stored and logged when a job panics; the panic value is not.
//
// @created-by T035
// @spec FR-031
const panicText = "job panicked"

// lookup returns the factory of a source kind.
//
// @created-by T035
func (r *Registry) lookup(kind string) (Factory, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.factories[kind]
	return f, ok
}
