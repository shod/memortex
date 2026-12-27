package panel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
)

// @created-by T019
// @spec FR-072

// comeBackBackend runs back when Rediscover is called.
type comeBackBackend struct {
	*fakeBackend
	back func()
}

func (b *comeBackBackend) Rediscover() error {
	b.back()
	return b.fakeBackend.Rediscover()
}

func TestViewCacheKeepsLast64(t *testing.T) {
	c := newViewCache(viewCacheSize)
	at := time.Unix(0, 0)
	for i := range viewCacheSize + 1 {
		c.put(fmt.Sprint(i), i, at)
	}
	if _, ok := c.get("0"); ok {
		t.Error("the oldest view is still cached")
	}
	if _, ok := c.get("64"); !ok {
		t.Error("the newest view is missing")
	}
	// Reading key 1 makes it recent, so key 2 goes next.
	c.get("1")
	c.put("x", 0, at)
	if _, ok := c.get("1"); !ok {
		t.Error("a recently read view was dropped")
	}
	if _, ok := c.get("2"); ok {
		t.Error("the least recently used view was kept")
	}
}

func TestViewsRediscoverOnUnauthorizedOnce(t *testing.T) {
	fb := summaryBackend()
	fb.OnSources.Err = apiclient.ErrUnauthorized
	vs := newViews(fb, func() time.Time { return fixedNow })
	pv := vs.summaryView(context.Background())
	if n := fb.Count("Rediscover"); n != 1 {
		t.Errorf("Rediscover calls = %d, want 1", n)
	}
	if n := fb.Count("Sources"); n != 2 {
		t.Errorf("Sources calls = %d, want 2 (one retry)", n)
	}
	if pv.Banner != bannerDaemonDown && pv.Banner != bannerRefused {
		t.Errorf("banner = %q, want a banner", pv.Banner)
	}
}

func TestViewsRediscoverWhenDaemonIsDownIsRateLimited(t *testing.T) {
	fb := summaryBackend()
	fb.OnSources.Err = apiclient.ErrNotRunning
	clock := &testClock{t: fixedNow}
	vs := newViews(fb, clock.Now)
	ctx := context.Background()

	vs.summaryView(ctx)
	vs.summaryView(ctx)
	if n := fb.Count("Rediscover"); n != 1 {
		t.Errorf("Rediscover calls within the limit = %d, want 1", n)
	}
	clock.Advance(rediscoverEvery)
	vs.summaryView(ctx)
	if n := fb.Count("Rediscover"); n != 2 {
		t.Errorf("Rediscover calls after the limit = %d, want 2", n)
	}
}

func TestViewsFindsDaemonAfterRediscover(t *testing.T) {
	fb := summaryBackend()
	fb.OnSources.Err = apiclient.ErrNotRunning
	// The daemon comes back at the first Rediscover: the retry succeeds.
	be := &comeBackBackend{fakeBackend: fb, back: func() { fb.OnSources.Err = nil }}
	vs := newViews(be, func() time.Time { return fixedNow })
	pv := vs.summaryView(context.Background())
	if pv.Banner != bannerNone || pv.Stale {
		t.Errorf("view = banner %q stale %v, want a fresh view", pv.Banner, pv.Stale)
	}
}

func TestPartsServeSummaryParts(t *testing.T) {
	srv, client := newTestPanel(t, summaryBackend())
	login(t, srv, client)
	for name, want := range map[string]string{
		"summary-sources": "claude-code",
		"summary-cards":   "Summary card A",
		"summary-cost":    "$0.25",
		"status-banner":   `id="status-banner"`,
	} {
		status, body := getBody(t, srv, client, "/parts/"+name)
		if status != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", name, status)
		}
		if !strings.Contains(body, want) {
			t.Errorf("%s: part lacks %q:\n%s", name, want, body)
		}
		if strings.Contains(body, "<html") {
			t.Errorf("%s: part is a full page", name)
		}
	}
	if status, _ := getBody(t, srv, client, "/parts/nope"); status != http.StatusNotFound {
		t.Errorf("unknown part: status = %d, want 404", status)
	}
}
