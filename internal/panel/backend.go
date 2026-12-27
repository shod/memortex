package panel

import (
	"context"
	"sync"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Backend is what the panel pages need from the local API (research R8).
// The pages never call pkg/apiclient directly, so tests can use a fake.
//
// @created-by T007
// @spec FR-091
type Backend interface {
	// Rediscover reads run.json and api.token again and builds a new client.
	// It returns apiclient.ErrNotRunning when the files are missing.
	Rediscover() error

	Status(ctx context.Context) (apiproto.Status, error)
	Sources(ctx context.Context) (apiproto.SourceList, error)
	Projects(ctx context.Context) (apiproto.ProjectList, error)
	Queue(ctx context.Context) (apiproto.QueueSummary, error)
	Costs(ctx context.Context) (apiproto.CostSummary, error)
	Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error)
	Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error)
	Card(ctx context.Context, id int64) (apiproto.FullCard, error)
	Settings(ctx context.Context) ([]apiproto.Setting, error)
	UpdateSettings(ctx context.Context, values map[string]any) ([]apiproto.Setting, error)
	Sync(ctx context.Context, source string) (apiproto.SyncAnswer, error)
	Pause(ctx context.Context) (apiproto.SyncAnswer, error)
	Resume(ctx context.Context) (apiproto.SyncAnswer, error)
	// Quality calls GET /quality (feature 028).
	Quality(ctx context.Context, f apiproto.QualityFilter) (apiproto.QualityReport, error)
	// RebuildQuality calls POST /quality/rebuild (feature 028).
	RebuildQuality(ctx context.Context) (apiproto.QualityRebuildAnswer, error)
	// RateCard calls POST /feedback (feature 028). A bad field comes back as an
	// *apiproto.APIError with Fields; a missing card as code card_not_found.
	//
	// @created-by T047
	RateCard(ctx context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, error)

	// Events opens the event stream. The channel closes when the stream ends;
	// then Err tells why.
	Events(ctx context.Context) (EventStream, error)
}

// EventStream is an open event stream.
//
// @created-by T007
type EventStream interface {
	C() <-chan apiproto.Event
	Err() error
	Close()
}

// apiBackend is the production Backend over pkg/apiclient. It is safe for
// calls from several goroutines: Rediscover swaps the client under a mutex.
//
// @created-by T007
type apiBackend struct {
	overrides config.Overrides
	env       func(string) string

	mu     sync.RWMutex
	client *apiclient.Client // nil while discovery fails
	err    error             // why client is nil
}

// newAPIBackend builds the production backend. It never fails: it tries
// discovery once, and a failure shows up as the error of the first call.
//
// @created-by T007
func newAPIBackend(o config.Overrides, env func(string) string) *apiBackend {
	b := &apiBackend{overrides: o, env: env}
	_ = b.Rediscover() // the error is kept and returned by the next call
	return b
}

// Rediscover reads run.json and api.token again and swaps the client. The new
// client is built first, so calls in flight never see a missing client.
//
// @created-by T007
func (b *apiBackend) Rediscover() error {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: b.overrides.ConfigPath, DataDir: b.overrides.DataDir, Getenv: b.env})
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.client, b.err = nil, err
		return err
	}
	b.client, b.err = apiclient.New(ep), nil
	return nil
}

// current returns the client, or the discovery error when there is none.
//
// @created-by T007
func (b *apiBackend) current() (*apiclient.Client, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.client == nil {
		return nil, b.err
	}
	return b.client, nil
}

// Status calls GET /status.
//
// @created-by T007
func (b *apiBackend) Status(ctx context.Context) (apiproto.Status, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.Status{}, err
	}
	return c.Status(ctx)
}

// Sources calls GET /sources.
//
// @created-by T007
func (b *apiBackend) Sources(ctx context.Context) (apiproto.SourceList, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.SourceList{}, err
	}
	return c.Sources(ctx)
}

// Projects calls GET /projects.
//
// @created-by T009
// @spec FR-002, FR-003, FR-010
func (b *apiBackend) Projects(ctx context.Context) (apiproto.ProjectList, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.ProjectList{}, err
	}
	return c.Projects(ctx)
}

// Queue calls GET /queue.
//
// @created-by T007
func (b *apiBackend) Queue(ctx context.Context) (apiproto.QueueSummary, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.QueueSummary{}, err
	}
	return c.Queue(ctx)
}

// Costs calls GET /costs.
//
// @created-by T007
func (b *apiBackend) Costs(ctx context.Context) (apiproto.CostSummary, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.CostSummary{}, err
	}
	return c.Costs(ctx)
}

// Search calls GET /search.
//
// @created-by T007
func (b *apiBackend) Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.SearchAnswer{}, err
	}
	return c.Search(ctx, p)
}

// Cards calls GET /cards.
//
// @created-by T007
func (b *apiBackend) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.CardPage{}, err
	}
	return c.Cards(ctx, p)
}

// Card calls GET /cards/{id}.
//
// @created-by T007
func (b *apiBackend) Card(ctx context.Context, id int64) (apiproto.FullCard, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.FullCard{}, err
	}
	return c.Card(ctx, id)
}

// Settings calls GET /settings.
//
// @created-by T007
func (b *apiBackend) Settings(ctx context.Context) ([]apiproto.Setting, error) {
	c, err := b.current()
	if err != nil {
		return nil, err
	}
	return c.Settings(ctx)
}

// UpdateSettings calls PATCH /settings.
//
// @created-by T007
func (b *apiBackend) UpdateSettings(ctx context.Context, values map[string]any) ([]apiproto.Setting, error) {
	c, err := b.current()
	if err != nil {
		return nil, err
	}
	return c.UpdateSettings(ctx, values)
}

// Sync calls POST /sync.
//
// @created-by T007
func (b *apiBackend) Sync(ctx context.Context, source string) (apiproto.SyncAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.SyncAnswer{}, err
	}
	return c.Sync(ctx, source)
}

// Quality calls GET /quality.
//
// @created-by T045
func (b *apiBackend) Quality(ctx context.Context, f apiproto.QualityFilter) (apiproto.QualityReport, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.QualityReport{}, err
	}
	return c.Quality(ctx, f)
}

// RebuildQuality calls POST /quality/rebuild.
//
// @created-by T045
func (b *apiBackend) RebuildQuality(ctx context.Context) (apiproto.QualityRebuildAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.QualityRebuildAnswer{}, err
	}
	return c.RebuildQuality(ctx)
}

// Pause calls POST /sync/pause.
//
// @created-by T007
func (b *apiBackend) Pause(ctx context.Context) (apiproto.SyncAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.SyncAnswer{}, err
	}
	return c.Pause(ctx)
}

// Resume calls POST /sync/resume.
//
// @created-by T007
func (b *apiBackend) Resume(ctx context.Context) (apiproto.SyncAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.SyncAnswer{}, err
	}
	return c.Resume(ctx)
}

// Events opens the event stream. Close on the result cancels its context.
//
// @created-by T007
func (b *apiBackend) Events(ctx context.Context) (EventStream, error) {
	c, err := b.current()
	if err != nil {
		return nil, err
	}
	sctx, cancel := context.WithCancel(ctx)
	s, err := c.Events(sctx)
	if err != nil {
		cancel()
		return nil, err
	}
	return &apiStream{Stream: s, cancel: cancel}, nil
}

// apiStream adds Close to *apiclient.Stream.
//
// @created-by T007
type apiStream struct {
	*apiclient.Stream
	cancel context.CancelFunc
}

// Close cancels the stream context; the channel then closes.
//
// @created-by T007
func (s *apiStream) Close() { s.cancel() }

var (
	_ Backend     = (*apiBackend)(nil)
	_ EventStream = (*apiStream)(nil)
)

// RateCard calls POST /feedback.
//
// @created-by T047
// @spec FR-001
func (b *apiBackend) RateCard(ctx context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.FeedbackAnswer{}, err
	}
	return c.RateCard(ctx, req)
}
