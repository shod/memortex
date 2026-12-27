package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/store"
)

// Internal settings keys of the user pause (data-model.md, "State: user pause").
// They are not in the user settings registry, so GET and PATCH /settings never
// show or change them. Only the pause and resume calls write them.
//
// @created-by T057
// @spec FR-021
const (
	// settingPaused is "1" while the pause is on; absent or "0" means off.
	settingPaused = "daemon.paused"
	// settingPausedSince is the pause start time (RFC 3339, UTC). It is blank
	// after a resume. The text status shows it, also after a restart.
	settingPausedSince = "daemon.paused_since"
)

// pauseReader reads one stored setting.
type pauseReader interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
}

// pauseWriter writes several settings in one transaction.
type pauseWriter interface {
	SetSettings(ctx context.Context, values map[string]string) error
}

// pauseState is the stored user pause.
//
// @created-by T057
// @spec FR-021
type pauseState struct {
	Paused bool
	// Since is the pause start time; the zero time when unknown.
	Since time.Time
}

// readPauseState reads the stored pause: "1" is on, an absent or other value is
// off. A bad or blank since time stays zero.
//
// @created-by T057
// @spec FR-021
func readPauseState(ctx context.Context, r pauseReader) (pauseState, error) {
	v, ok, err := r.GetSetting(ctx, settingPaused)
	if err != nil {
		return pauseState{}, fmt.Errorf("read %s: %w", settingPaused, err)
	}
	if !ok || v != "1" {
		return pauseState{}, nil
	}
	ps := pauseState{Paused: true}
	raw, ok, err := r.GetSetting(ctx, settingPausedSince)
	if err != nil {
		return pauseState{}, fmt.Errorf("read %s: %w", settingPausedSince, err)
	}
	if ok {
		if t, perr := time.Parse(time.RFC3339, raw); perr == nil {
			ps.Since = t.UTC()
		}
	}
	return ps, nil
}

// pauseCache is the in-memory copy of the user pause. The scheduler and the
// carder read it on every pass, so it must not touch the store. SetPaused writes
// the store first and updates the cache after, so the cache never shows a pause
// that is not stored.
//
// @created-by T057
// @spec FR-021
type pauseCache struct {
	st    pauseWriter
	now   func() time.Time
	flag  atomic.Bool
	mu    sync.Mutex // serializes SetPaused and guards since and wake
	since time.Time
	wake  func()
}

// newPauseCache reads the stored pause at start.
//
// @created-by T057
// @spec FR-021
func newPauseCache(ctx context.Context, st *store.Store) (*pauseCache, error) {
	ps, err := readPauseState(ctx, st)
	if err != nil {
		return nil, err
	}
	c := &pauseCache{st: st, now: time.Now, since: ps.Since}
	c.flag.Store(ps.Paused)
	return c, nil
}

// setWake sets the function that SetPaused calls after a change, so the carder
// shows its new state at once. Call it before the cache is shared.
//
// @created-by T057
// @spec FR-021
func (c *pauseCache) setWake(f func()) {
	c.mu.Lock()
	c.wake = f
	c.mu.Unlock()
}

// Paused reports whether the user pause is on. It never blocks.
//
// @created-by T057
// @spec FR-021
func (c *pauseCache) Paused() bool { return c.flag.Load() }

// SetPaused stores the pause, updates the cache, then wakes the carder. Pausing
// an already paused daemon keeps the first since time. On a store error the
// cache stays as it was.
//
// @created-by T057
// @spec FR-021
func (c *pauseCache) SetPaused(ctx context.Context, paused bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	values := map[string]string{settingPaused: "0", settingPausedSince: ""}
	since := time.Time{}
	if paused {
		since = c.since
		if !c.flag.Load() || since.IsZero() {
			since = c.now().UTC().Truncate(time.Second)
		}
		values = map[string]string{settingPaused: "1", settingPausedSince: since.Format(time.RFC3339)}
	}
	if err := c.st.SetSettings(ctx, values); err != nil {
		return fmt.Errorf("store pause: %w", err)
	}
	c.since = since
	c.flag.Store(paused)
	if c.wake != nil {
		c.wake()
	}
	return nil
}

// schedulerSyncer implements api.Syncer over Scheduler.TriggerSources.
//
// @created-by T057
// @spec FR-020
// @spec FR-021
type schedulerSyncer struct {
	sched *scheduler.Scheduler
	st    *store.Store
}

// Sync starts a sync of the named source (all enabled sources when source is
// empty). It returns the names that started, the names that were already
// running and the names that did not start because their collector is off in
// the config, each in sorted order. An unknown name gives api.ErrUnknownSource;
// a pause gives api.ErrPaused.
//
// @created-by T057
// @modified-by T012
// @spec FR-020
// @spec FR-021
// @spec FR-008
func (s schedulerSyncer) Sync(ctx context.Context, source string) (started, busy, off []string, err error) {
	var ids []int64
	if source != "" {
		src, err := s.st.GetSourceByName(ctx, source)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, nil, api.ErrUnknownSource
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("find source: %w", err)
		}
		ids = []int64{src.ID}
	}
	rep, err := s.sched.TriggerSources(ctx, ids)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("trigger sources: %w", err)
	}
	if len(rep.Paused) > 0 {
		return nil, nil, nil, api.ErrPaused
	}
	if len(rep.Started) == 0 && len(rep.Busy) == 0 && len(rep.Off) == 0 {
		return nil, nil, nil, nil
	}
	list, err := s.st.ListSources(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list sources: %w", err)
	}
	names := make(map[int64]string, len(list))
	for _, src := range list {
		names[src.ID] = src.Name
	}
	return namesOf(names, rep.Started), namesOf(names, rep.Busy), namesOf(names, rep.Off), nil
}

// namesOf maps source ids to names (ids without a name are dropped) and sorts them.
func namesOf(names map[int64]string, ids []int64) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if n, ok := names[id]; ok {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}
