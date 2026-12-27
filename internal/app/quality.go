package app

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/quality"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// Quality build timing and limits (research R7).
const (
	// qualityFirstDelay is the time from the start to the first build.
	qualityFirstDelay = time.Minute
	// qualityInterval is the time between two builds when no Wake arrives.
	qualityInterval = 60 * time.Minute
	// qualityPageSize is the number of cards one QualityInput call reads.
	qualityPageSize = 1000

	keyQualityThinChars = "quality.thin_chars"
	keyQualityDupPct    = "quality.dup_threshold_pct"
)

// qualitySettingGetter reads one stored setting.
//
// @created-by T018
type qualitySettingGetter interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
}

// qualityStore is the part of the store that the quality build uses.
//
// @created-by T018
type qualityStore interface {
	qualitySettingGetter
	QualityInput(ctx context.Context, afterID int64, limit int) ([]store.QualityCardInput, error)
	SaveQuality(ctx context.Context, rows []store.QualityRow, info store.QualityBuildInfo) error
	SaveQualityFailure(ctx context.Context, errClass string) error
}

// qualityPublishFunc publishes one event to the stream (see publishEvent).
//
// @created-by T018
type qualityPublishFunc func(name string, attrs map[string]any)

// qualityRunner builds the card quality rows. It is a Runner with the same
// structure as exchangeRunner. The loop runs each build itself, so only one
// build runs at a time; a Wake during a build stays pending and gives one more
// build after it.
//
// @created-by T018
// @spec FR-001
type qualityRunner struct {
	clock   carder.Clock
	st      qualityStore
	publish qualityPublishFunc
	log     *slog.Logger

	wake chan struct{} // buffered (1): wakes merge and never block
	wg   sync.WaitGroup
}

// newQualityRunner returns a Runner that builds on the triggers above. publish
// may be nil.
//
// @created-by T018
func newQualityRunner(clock carder.Clock, st qualityStore, publish qualityPublishFunc, log *slog.Logger) *qualityRunner {
	r := &qualityRunner{clock: clock, st: st, publish: publish, log: log, wake: make(chan struct{}, 1)}
	// Add here, not in Run: Wait must see a Runner that is about to start.
	r.wg.Add(1)
	return r
}

// Run builds 1 minute after the start, then every 60 minutes and on each Wake.
// A failed build never stops the loop. Run returns nil when ctx ends.
//
// @created-by T018
// @spec FR-001
func (r *qualityRunner) Run(ctx context.Context) error {
	defer r.wg.Done()

	timer := r.clock.After(qualityFirstDelay)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
		case <-timer:
		}
		if ctx.Err() != nil {
			return nil
		}
		r.buildOnce(ctx)
		timer = r.clock.After(qualityInterval)
	}
}

// Wake asks for a build. It is safe from any goroutine and never blocks: while
// a Wake is pending, a new one merges with it.
//
// @created-by T018
func (r *qualityRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// RequestRebuild is Wake under the name of api.QualityRebuilder.
//
// @created-by T018
func (r *qualityRunner) RequestRebuild() { r.Wake() }

// Wait blocks until Run has returned or the timeout passes. It reports true
// when Run ended (or never started).
//
// @created-by T018
func (r *qualityRunner) Wait(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// buildOnce runs one build, records a failure and publishes quality.built. The
// log and the stored error hold the error class only, never card text.
//
// @created-by T018
// @spec FR-001
func (r *qualityRunner) buildOnce(ctx context.Context) {
	started := r.clock.Now()
	class, err := r.build(ctx, started)
	if ctx.Err() != nil {
		// The daemon is stopping: the build stops without a failure record.
		return
	}
	status := "ok"
	if err != nil {
		status = "failed"
		r.log.Warn("quality.failed", "error_class", class)
		if serr := r.st.SaveQualityFailure(ctx, class); serr != nil && ctx.Err() == nil {
			r.log.Warn("quality.record_failed", "error_class", "store_write")
		}
	}
	if r.publish != nil {
		r.publish(apiproto.EventQualityBuilt, map[string]any{
			"built_at": r.clock.Now().UTC().Format(time.RFC3339),
			"status":   status,
		})
	}
}

// build reads all cards in pages, computes the rows and saves them. On error it
// returns the error class.
//
// @created-by T018
func (r *qualityRunner) build(ctx context.Context, started time.Time) (string, error) {
	cfg := readQualityConfig(ctx, r.st)
	var inputs []quality.CardInput
	var after int64
	for {
		page, err := r.st.QualityInput(ctx, after, qualityPageSize)
		if err != nil {
			return "store_read", err
		}
		for _, c := range page {
			inputs = append(inputs, quality.CardInput{
				ID: c.ID, Project: c.Project, Namespace: c.Namespace, Title: c.Title,
				Summary: c.Summary, Atoms: c.Atoms, Pinned: c.Pinned,
			})
		}
		if len(page) < qualityPageSize {
			break
		}
		after = page[len(page)-1].ID
	}
	results, _ := quality.Build(inputs, cfg)
	rows := make([]store.QualityRow, 0, len(results))
	for _, c := range results {
		rows = append(rows, store.QualityRow{
			CardID: c.ID, Thin: c.Thin, ThinReason: c.ThinReason, DupGroup: c.DupGroup, DupScore: c.DupScore,
		})
	}
	info := store.QualityBuildInfo{
		BuiltAt:      r.clock.Now(),
		CardsChecked: len(inputs),
		DurationMS:   r.clock.Now().Sub(started).Milliseconds(),
	}
	if err := r.st.SaveQuality(ctx, rows, info); err != nil {
		if errors.Is(err, context.Canceled) {
			return "canceled", err
		}
		return "store_write", err
	}
	return "", nil
}

// readQualityConfig reads quality.thin_chars and quality.dup_threshold_pct at
// each build. A missing or invalid value gives the default. It never logs the
// stored value.
//
// @created-by T018
// @spec FR-001
func readQualityConfig(ctx context.Context, st qualitySettingGetter) quality.Config {
	cfg := quality.DefaultConfig()
	read := func(key string, def, lo, hi int) int {
		raw, ok, err := st.GetSetting(ctx, key)
		if err != nil || !ok {
			return def
		}
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < lo || n > hi {
			return def
		}
		return n
	}
	cfg.ThinChars = read(keyQualityThinChars, quality.DefaultThinChars, 0, 500)
	cfg.DupThresholdPct = read(keyQualityDupPct, quality.DefaultDupThresholdPct, 50, 100)
	return cfg
}
