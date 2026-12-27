package tray

import (
	"context"
	"sync"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// DaemonAPI is the seam to the daemon API. apiDaemon is the real adapter.
//
// @created-by T006
// @spec FR-024
type DaemonAPI interface {
	Status(ctx context.Context) (apiproto.Status, error)
	Sources(ctx context.Context) (apiproto.SourceList, error)
	Events(ctx context.Context) (EventStream, error)
	Sync(ctx context.Context, source string) (apiproto.SyncAnswer, error)
	Pause(ctx context.Context) (apiproto.SyncAnswer, error)
	Resume(ctx context.Context) (apiproto.SyncAnswer, error)
	// Shutdown asks the daemon to stop.
	Shutdown(ctx context.Context) error
	// Rediscover reads the endpoint again (run.json, token) and swaps the client.
	Rediscover() error
}

// EventStream is an open event stream. *apiclient.Stream implements it; tests
// use a fake with a channel they control.
//
// @created-by T007
// @spec FR-024
type EventStream interface {
	// C delivers decoded events. It closes when the stream ends.
	C() <-chan apiproto.Event
	// Err tells why the channel closed. It is nil while the stream is open.
	Err() error
}

// apiDaemon adapts a mutex-guarded *apiclient.Client to DaemonAPI.
//
// @created-by T006
type apiDaemon struct {
	discover func() (apiclient.Endpoint, error)
	opts     []apiclient.Option

	mu     sync.Mutex
	client *apiclient.Client
}

// newAPIDaemon builds the adapter. discover usually wraps apiclient.Discover
// with the command-line overrides and the environment. It tries one discovery
// now. When it fails (for example the daemon is not running), the adapter is
// still built without a client: every call returns apiclient.ErrNotRunning
// until Rediscover finds the daemon.
//
// @created-by T006
// @modified-by T009
// @spec FR-024
func newAPIDaemon(discover func() (apiclient.Endpoint, error), opts ...apiclient.Option) *apiDaemon {
	d := &apiDaemon{discover: discover, opts: opts}
	if ep, err := discover(); err == nil {
		d.client = apiclient.New(ep, opts...)
	}
	return d
}

// cur returns the current client, or apiclient.ErrNotRunning when there is none.
func (d *apiDaemon) cur() (*apiclient.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client == nil {
		return nil, apiclient.ErrNotRunning
	}
	return d.client, nil
}

// Status calls the client's Status.
//
// @created-by T006
// @modified-by T009
func (d *apiDaemon) Status(ctx context.Context) (apiproto.Status, error) {
	c, err := d.cur()
	if err != nil {
		return apiproto.Status{}, err
	}
	return c.Status(ctx)
}

// Sources calls the client's Sources.
//
// @created-by T006
// @modified-by T009
func (d *apiDaemon) Sources(ctx context.Context) (apiproto.SourceList, error) {
	c, err := d.cur()
	if err != nil {
		return apiproto.SourceList{}, err
	}
	return c.Sources(ctx)
}

// Events opens the event stream.
//
// @created-by T006
// @modified-by T007
// @modified-by T009
func (d *apiDaemon) Events(ctx context.Context) (EventStream, error) {
	c, err := d.cur()
	if err != nil {
		return nil, err
	}
	s, err := c.Events(ctx)
	if err != nil {
		return nil, err // never wrap a nil *Stream in the interface
	}
	return s, nil
}

// Sync calls the client's Sync.
//
// @created-by T006
// @modified-by T009
func (d *apiDaemon) Sync(ctx context.Context, source string) (apiproto.SyncAnswer, error) {
	c, err := d.cur()
	if err != nil {
		return apiproto.SyncAnswer{}, err
	}
	return c.Sync(ctx, source)
}

// Pause calls the client's Pause.
//
// @created-by T006
// @modified-by T009
func (d *apiDaemon) Pause(ctx context.Context) (apiproto.SyncAnswer, error) {
	c, err := d.cur()
	if err != nil {
		return apiproto.SyncAnswer{}, err
	}
	return c.Pause(ctx)
}

// Resume calls the client's Resume.
//
// @created-by T006
// @modified-by T009
func (d *apiDaemon) Resume(ctx context.Context) (apiproto.SyncAnswer, error) {
	c, err := d.cur()
	if err != nil {
		return apiproto.SyncAnswer{}, err
	}
	return c.Resume(ctx)
}

// Shutdown calls the client's Shutdown and drops the answer body.
//
// @created-by T006
// @modified-by T036
// @spec FR-025
func (d *apiDaemon) Shutdown(ctx context.Context) error {
	c, err := d.cur()
	if err != nil {
		return err
	}
	_, err = c.Shutdown(ctx)
	return err
}

// Rediscover reads the endpoint again and swaps the client. On error the old
// client stays in place.
//
// @created-by T006
// @spec FR-004
func (d *apiDaemon) Rediscover() error {
	ep, err := d.discover()
	if err != nil {
		return err
	}
	c := apiclient.New(ep, d.opts...)
	d.mu.Lock()
	d.client = c
	d.mu.Unlock()
	return nil
}

// Compile-time check.
var _ DaemonAPI = (*apiDaemon)(nil)
