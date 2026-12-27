package tui

import (
	"context"
	"os"
	"runtime"
	"sync"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Backend is what the screens need from the local API (contracts/backend.md).
//
// @created-by T006
type Backend interface {
	// Rediscover reads run.json and api.token again and builds a new client.
	// It returns apiclient.ErrNotRunning when the files are missing.
	Rediscover() error

	Status(ctx context.Context) (apiproto.Status, error)
	Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error)
	Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error)
	Card(ctx context.Context, id int64) (apiproto.FullCard, error)
	// Projects returns the complete project list (GET /projects).
	//
	// @created-by T012
	// @spec FR-004, FR-010
	Projects(ctx context.Context) (apiproto.ProjectList, error)

	// Events opens the event stream. The channel closes when the stream ends;
	// then Err tells why.
	Events(ctx context.Context) (EventStream, error)

	// Paths returns the run.json and api.token paths for user messages.
	Paths() (runInfo, token string)
}

// EventStream is an open event stream.
//
// @created-by T006
type EventStream interface {
	C() <-chan apiproto.Event
	Err() error
	Close()
}

// apiBackend is the production Backend over pkg/apiclient. It is safe for
// calls from several goroutines: Rediscover swaps the client under a mutex.
//
// @created-by T006
// @modified-by T007
type apiBackend struct {
	overrides config.Overrides
	env       func(string) string

	// runInfoPath and tokenPath are fixed at construction; they are empty when
	// the config cannot be resolved.
	runInfoPath string
	tokenPath   string

	mu     sync.RWMutex
	client *apiclient.Client // nil while discovery fails
	err    error             // why client is nil
}

// newAPIBackend builds the production backend. It never fails: it tries
// discovery once, and a failure shows up as the error of the first call.
//
// @created-by T006
// @modified-by T007
func newAPIBackend(o config.Overrides, env func(string) string) *apiBackend {
	b := &apiBackend{overrides: o, env: env}
	home, _ := os.UserHomeDir()
	if cfg, err := config.Resolve(o, env, runtime.GOOS, home); err == nil {
		b.runInfoPath = config.RunInfoPath(cfg.DataDir)
		b.tokenPath = config.TokenPath(cfg.ConfigPath)
	}
	_ = b.Rediscover() // the error is kept and returned by the next call
	return b
}

// Rediscover reads run.json and api.token again and swaps the client. The new
// client is built first, so calls in flight never see a missing client.
//
// @created-by T006
// @modified-by T007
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
// @created-by T006
// @modified-by T007
func (b *apiBackend) Status(ctx context.Context) (apiproto.Status, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.Status{}, err
	}
	return c.Status(ctx)
}

// Search calls GET /search.
//
// @created-by T006
// @modified-by T007
func (b *apiBackend) Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.SearchAnswer{}, err
	}
	return c.Search(ctx, p)
}

// Cards calls GET /cards.
//
// @created-by T006
// @modified-by T007
func (b *apiBackend) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.CardPage{}, err
	}
	return c.Cards(ctx, p)
}

// Projects calls GET /projects.
//
// @created-by T012
// @spec FR-004, FR-010
func (b *apiBackend) Projects(ctx context.Context) (apiproto.ProjectList, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.ProjectList{}, err
	}
	return c.Projects(ctx)
}

// Card calls GET /cards/{id}.
//
// @created-by T006
// @modified-by T007
func (b *apiBackend) Card(ctx context.Context, id int64) (apiproto.FullCard, error) {
	c, err := b.current()
	if err != nil {
		return apiproto.FullCard{}, err
	}
	return c.Card(ctx, id)
}

// Events opens the event stream. Close on the result cancels its context.
//
// @created-by T006
// @modified-by T007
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

// Paths returns the run.json and api.token paths.
//
// @created-by T006
// @modified-by T007
func (b *apiBackend) Paths() (runInfo, token string) { return b.runInfoPath, b.tokenPath }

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
