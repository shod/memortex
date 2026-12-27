package mcpserver

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// usageFake is a Daemon that records the usage posts. When hold is set, a post
// blocks until hold is closed or its context ends, to simulate a hung daemon.
//
// @created-by T041
type usageFake struct {
	*fakeDaemon
	umu   sync.Mutex
	posts []UsageReport
	err   error
	hold  <-chan struct{}
}

// ReportUsage records the post and returns the set error.
//
// @created-by T041
func (u *usageFake) ReportUsage(ctx context.Context, in UsageReport) error {
	u.umu.Lock()
	u.posts = append(u.posts, in)
	hold, err := u.hold, u.err
	u.umu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	return err
}

// received returns a copy of the posts so far.
//
// @created-by T041
func (u *usageFake) received() []UsageReport {
	u.umu.Lock()
	defer u.umu.Unlock()
	return append([]UsageReport(nil), u.posts...)
}

// usageCards seeds n cards of project "usg" that all match the word usageword.
//
// @created-by T041
func usageCards(t *testing.T, st *store.Store, n int) []store.Card {
	t.Helper()
	cards := make([]store.Card, n)
	slugs := make([]string, n)
	for i := range cards {
		cards[i] = store.Card{
			Namespace: "personal", Type: "decision", Title: "Usage card",
			Summary: "usageword card", Importance: 2,
			OccurredAt: time.Date(2026, 10, 1+i%24, 9, 0, 0, 0, time.UTC),
		}
		slugs[i] = "usg"
	}
	return seedCards(t, st, cards, slugs...)
}

// usageEnv starts a server over st with the daemon and a stderr buffer.
//
// @created-by T041
func usageEnv(t *testing.T, st *store.Store, d Daemon) *mwEnv {
	t.Helper()
	return newMWEnv(t, func(context.Context) (*store.Store, error) { return st, nil }, d)
}

// cardIDs returns the sorted ids of cards.
//
// @created-by T041
func cardIDs(cards []store.Card) []int64 {
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	slices.Sort(ids)
	return ids
}

// TestUsageSearchPostsReturnedOnce checks that a successful search posts the
// returned ids once, as returned and not as opened.
//
// @created-by T041
// @spec FR-025
func TestUsageSearchPostsReturnedOnce(t *testing.T) {
	st := newStore(t)
	cards := usageCards(t, st, 3)
	d := &usageFake{fakeDaemon: &fakeDaemon{}}
	e := usageEnv(t, st, d)
	res := callTool(t, e.cs, "search", map[string]any{"query": "usageword"})
	if res.IsError {
		t.Fatalf("search failed: %s", resultText(t, res))
	}
	waitFor(t, "the usage post", func() bool { return len(d.received()) > 0 })
	time.Sleep(100 * time.Millisecond)
	got := d.received()
	if len(got) != 1 {
		t.Fatalf("posts = %d; want 1: %+v", len(got), got)
	}
	ids := slices.Clone(got[0].Returned)
	slices.Sort(ids)
	if got[0].Tool != "search" || !slices.Equal(ids, cardIDs(cards)) || len(got[0].Opened) != 0 {
		t.Fatalf("post = %+v; want tool search, returned %v, no opened", got[0], cardIDs(cards))
	}
}

// TestUsageReturningTools checks that every tool that lists cards posts them as
// returned under its own name.
//
// @created-by T041
// @spec FR-025
func TestUsageReturningTools(t *testing.T) {
	tools := []struct {
		name string
		args map[string]any
	}{
		{"search_context", map[string]any{"query": "usageword"}},
		{"recent", map[string]any{"days": 30, "limit": 20}},
		{"get_decisions", map[string]any{"project": "usg"}},
		{"find_similar_features", map[string]any{"query": "usageword"}},
		{"get_project_summary", map[string]any{"project": "usg"}},
	}
	for _, tc := range tools {
		t.Run(tc.name, func(t *testing.T) {
			st := newStore(t)
			usageCards(t, st, 2)
			d := &usageFake{fakeDaemon: &fakeDaemon{}}
			cs := connectWith(t, st, WithDaemon(d),
				WithClock(func() time.Time { return time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC) }))
			res := callTool(t, cs, tc.name, tc.args)
			if res.IsError {
				t.Fatalf("%s: isError: %s", tc.name, resultText(t, res))
			}
			waitFor(t, "the usage post", func() bool { return len(d.received()) > 0 })
			got := d.received()
			if len(got) != 1 || got[0].Tool != tc.name || len(got[0].Returned) == 0 || len(got[0].Opened) != 0 {
				t.Fatalf("posts = %+v; want one for %s with returned ids and no opened", got, tc.name)
			}
		})
	}
}

// TestUsageGetCardPostsOpened checks that get_card posts the card as opened.
//
// @created-by T041
// @spec FR-025
func TestUsageGetCardPostsOpened(t *testing.T) {
	st := newStore(t)
	cards := usageCards(t, st, 1)
	d := &usageFake{fakeDaemon: &fakeDaemon{}}
	e := usageEnv(t, st, d)
	res := callTool(t, e.cs, "get_card", map[string]any{"id": cards[0].ID})
	if res.IsError {
		t.Fatalf("get_card failed: %s", resultText(t, res))
	}
	waitFor(t, "the usage post", func() bool { return len(d.received()) > 0 })
	got := d.received()
	if len(got) != 1 || got[0].Tool != "get_card" || !slices.Equal(got[0].Opened, []int64{cards[0].ID}) || len(got[0].Returned) != 0 {
		t.Fatalf("posts = %+v; want one for get_card with opened [%d]", got, cards[0].ID)
	}
}

// TestUsageFailedCallPostsNothing checks that a failed tool call posts no usage.
//
// @created-by T041
// @spec FR-025
func TestUsageFailedCallPostsNothing(t *testing.T) {
	st := newStore(t)
	usageCards(t, st, 2)
	d := &usageFake{fakeDaemon: &fakeDaemon{}}
	e := usageEnv(t, st, d)
	requireToolError(t, e.cs, "search", map[string]any{"query": "usageword", "limit": 99})
	requireToolError(t, e.cs, "get_card", map[string]any{"id": 987654})
	time.Sleep(300 * time.Millisecond)
	if got := d.received(); len(got) != 0 {
		t.Fatalf("posts = %+v; want none", got)
	}
}

// TestUsageDaemonErrorIsSilent checks that a failing daemon changes nothing in
// the answer and writes nothing to stderr.
//
// @created-by T041
// @spec FR-025
func TestUsageDaemonErrorIsSilent(t *testing.T) {
	st := newStore(t)
	usageCards(t, st, 2)
	d := &usageFake{fakeDaemon: &fakeDaemon{}, err: ErrDaemonNotRunning}
	e := usageEnv(t, st, d)
	res := callTool(t, e.cs, "search", map[string]any{"query": "usageword"})
	if res.IsError {
		t.Fatalf("search failed: %s", resultText(t, res))
	}
	waitFor(t, "the usage post", func() bool { return len(d.received()) > 0 })
	time.Sleep(200 * time.Millisecond)
	if got := e.stderr.String(); got != "" {
		t.Fatalf("stderr = %q; want empty", got)
	}
}

// TestUsageHungDaemonDoesNotDelay checks that a daemon that hangs past the 2 s
// timeout does not delay the answer and writes nothing to stderr.
//
// @created-by T041
// @spec FR-025
func TestUsageHungDaemonDoesNotDelay(t *testing.T) {
	st := newStore(t)
	usageCards(t, st, 2)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	d := &usageFake{fakeDaemon: &fakeDaemon{}, hold: release, err: context.DeadlineExceeded}
	e := usageEnv(t, st, d)
	start := time.Now()
	res := callTool(t, e.cs, "search", map[string]any{"query": "usageword"})
	took := time.Since(start)
	if res.IsError {
		t.Fatalf("search failed: %s", resultText(t, res))
	}
	if took > 500*time.Millisecond {
		t.Fatalf("answer took %v with a hung daemon; want under 500 ms", took)
	}
	waitFor(t, "the hung post to start", func() bool { return len(d.received()) > 0 })
	if got := e.stderr.String(); got != "" {
		t.Fatalf("stderr = %q; want empty", got)
	}
}

// TestUsageAtMost50IDsPerPost checks that a search that returns 50 cards posts
// at most 50 ids per post and misses none.
//
// @created-by T041
// @spec FR-025
func TestUsageAtMost50IDsPerPost(t *testing.T) {
	st := newStore(t)
	usageCards(t, st, 60)
	d := &usageFake{fakeDaemon: &fakeDaemon{}}
	e := usageEnv(t, st, d)
	res := callTool(t, e.cs, "search", map[string]any{"query": "usageword", "limit": 50})
	if res.IsError {
		t.Fatalf("search failed: %s", resultText(t, res))
	}
	waitFor(t, "the usage post", func() bool { return len(d.received()) > 0 })
	time.Sleep(100 * time.Millisecond)
	total := 0
	for _, p := range d.received() {
		if n := len(p.Returned) + len(p.Opened); n > 50 {
			t.Fatalf("post holds %d ids; want at most 50", n)
		}
		total += len(p.Returned)
	}
	if total != 50 {
		t.Fatalf("returned ids posted = %d; want 50", total)
	}
}

// TestUsageChunks checks the chunk helper: slices of at most 50 ids, in order,
// with no id lost.
//
// @created-by T041
// @spec FR-025
func TestUsageChunks(t *testing.T) {
	ids := make([]int64, 120)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	chunks := usageChunks(ids)
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d; want 3", len(chunks))
	}
	var flat []int64
	for _, c := range chunks {
		if len(c) == 0 || len(c) > usageMaxIDs {
			t.Fatalf("chunk size %d; want 1..%d", len(c), usageMaxIDs)
		}
		flat = append(flat, c...)
	}
	if !slices.Equal(flat, ids) {
		t.Fatalf("chunks lost or reordered ids: %v", flat)
	}
	if got := usageChunks(nil); len(got) != 0 {
		t.Fatalf("chunks of no ids = %v; want none", got)
	}
}

// TestUsageIDsTypedNilPointer checks that a typed nil result gives no ids and no panic.
//
// @created-by T044
// @spec FR-025
func TestUsageIDsTypedNilPointer(t *testing.T) {
	var nilAnswer *SearchAnswer
	returned, opened := usageIDs("search", nilAnswer)
	if returned != nil || opened != nil {
		t.Errorf("usageIDs(nil pointer) = %v, %v; want nil, nil", returned, opened)
	}
}
