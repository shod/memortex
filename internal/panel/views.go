package panel

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Banner kinds of a PageView (data-model.md, PageView).
const (
	bannerNone       = "none"
	bannerDaemonDown = "daemon_down"
	bannerRefused    = "refused"
)

// bannerTexts are the banner texts by kind. "none" has no text.
var bannerTexts = map[string]string{
	bannerDaemonDown: "The daemon is not running. Start it with `memortex run` or from the tray.",
	bannerRefused:    "The daemon refused the request. See the daemon log for the reason.",
}

// viewCacheSize is the number of last good views the panel keeps (R10).
const viewCacheSize = 64

// rediscoverEvery is the shortest time between two Rediscover calls caused by
// a daemon that is not reachable.
const rediscoverEvery = 3 * time.Second

// PageView is one page answer with the state of the daemon link.
//
// @created-by T019
// @spec FR-072
type PageView struct {
	// Data is the page specific view model. It is never nil: when the daemon
	// is down and the cache is empty, it is the zero value of the model.
	Data any
	// ReadAt is the time of the API answer behind Data.
	ReadAt time.Time
	// Stale is true when Data comes from the cache.
	Stale bool
	// Banner is one of the banner kinds: none, daemon_down, refused.
	Banner string
}

// BannerText returns the banner text of the view. Empty means no banner.
//
// @created-by T019
func (v PageView) BannerText() string { return bannerTexts[v.Banner] }

// viewCache keeps the last good view per page key. It is an LRU with a fixed
// size and is safe for concurrent use.
//
// @created-by T019
type viewCache struct {
	mu    sync.Mutex
	max   int
	order *list.List // front = most recent; values are *cacheEntry
	items map[string]*list.Element
}

// cacheEntry is one cached view.
type cacheEntry struct {
	key    string
	data   any
	readAt time.Time
}

// newViewCache makes a cache with room for max views.
func newViewCache(max int) *viewCache {
	return &viewCache{max: max, order: list.New(), items: map[string]*list.Element{}}
}

// get returns the cached view and marks it as recently used.
func (c *viewCache) get(key string) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return cacheEntry{}, false
	}
	c.order.MoveToFront(el)
	return *el.Value.(*cacheEntry), true
}

// put stores a view and drops the least recently used one when full.
func (c *viewCache) put(key string, data any, readAt time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		*el.Value.(*cacheEntry) = cacheEntry{key: key, data: data, readAt: readAt}
		c.order.MoveToFront(el)
		return
	}
	c.items[key] = c.order.PushFront(&cacheEntry{key: key, data: data, readAt: readAt})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(*cacheEntry).key)
	}
}

// views loads page view models from the backend. It keeps the last good model
// of each page and finds the daemon again when it moved (research R10).
//
// @created-by T019
// @spec FR-072
type views struct {
	be    Backend
	now   func() time.Time
	cache *viewCache

	mu             sync.Mutex
	lastRediscover time.Time

	// lastProjects is the last project list the daemon gave (research R4).
	//
	// @created-by T016
	projMu       sync.Mutex
	lastProjects []string

	// addr is the panel listen address for the side status block.
	//
	// @created-by T013
	addr string
}

// projectList reads the project list from the backend. On success it keeps a
// copy and returns the list with true. On an error it returns a copy of the
// last good list (nil when there is none) and false.
//
// @created-by T016
// @spec FR-008
func (v *views) projectList(ctx context.Context) ([]string, bool) {
	if v.be != nil {
		if list, err := v.be.Projects(ctx); err == nil {
			cp := append([]string(nil), list.Projects...)
			v.projMu.Lock()
			v.lastProjects = cp
			v.projMu.Unlock()
			return append([]string(nil), cp...), true
		}
	}
	v.projMu.Lock()
	defer v.projMu.Unlock()
	return append([]string(nil), v.lastProjects...), false
}

// newViews makes a loader over be. now is the panel clock.
//
// @created-by T019
func newViews(be Backend, now func() time.Time) *views {
	return &views{be: be, now: now, cache: newViewCache(viewCacheSize)}
}

// rediscover calls Backend.Rediscover and reports whether a retry makes sense.
// With force false, calls are at most one per rediscoverEvery.
func (v *views) rediscover(force bool) bool {
	v.mu.Lock()
	now := v.now()
	if !force && !v.lastRediscover.IsZero() && now.Sub(v.lastRediscover) < rediscoverEvery {
		v.mu.Unlock()
		return false
	}
	v.lastRediscover = now
	v.mu.Unlock()
	return v.be.Rediscover() == nil
}

// isDown tells that the error means "the daemon is not reachable": the daemon
// is not running or the connection failed. An answer of the daemon (APIError)
// and a canceled request are not down.
func isDown(err error) bool {
	var ae *apiproto.APIError
	if errors.As(err, &ae) {
		return false
	}
	return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// fetchWithRetry runs fetch. On ErrUnauthorized it calls Rediscover once and
// retries. On ErrNotRunning or a transport error it does the same, but at most
// once per rediscoverEvery for the whole panel.
func fetchWithRetry[T any](v *views, fetch func() (T, error)) (T, error) {
	var zero T
	if v.be == nil {
		return zero, apiclient.ErrNotRunning
	}
	out, err := fetch()
	if err == nil {
		return out, nil
	}
	switch {
	case errors.Is(err, apiclient.ErrUnauthorized):
		if !v.rediscover(true) {
			return zero, err
		}
	case isDown(err):
		if !v.rediscover(false) {
			return zero, err
		}
	default:
		return zero, err
	}
	return fetch()
}

// loadView builds the view of the page key with fetch. A good answer is
// cached. On an error the last good model comes back marked stale; without
// one the zero model comes back. The banner tells why.
//
// @created-by T019
// @spec FR-072
func loadView[T any](v *views, key string, fetch func() (T, error)) PageView {
	out, err := fetchWithRetry(v, fetch)
	if err == nil {
		now := v.now()
		v.cache.put(key, out, now)
		return PageView{Data: out, ReadAt: now, Banner: bannerNone}
	}
	banner := bannerRefused
	if isDown(err) {
		banner = bannerDaemonDown
	}
	if e, ok := v.cache.get(key); ok {
		return PageView{Data: e.data, ReadAt: e.readAt, Stale: true, Banner: banner}
	}
	var zero T
	return PageView{Data: zero, Banner: banner}
}
