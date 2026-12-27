package mcpserver

import (
	"bytes"
	"context"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// syncBuffer is a bytes.Buffer that is safe for the background report goroutine.
//
// @created-by T047
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p.
//
// @created-by T047
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns the text written so far.
//
// @created-by T047
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fixedNow is the clock of the middleware tests.
var fixedNow = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

// mwEnv is a server with an opener, a fake daemon and a stderr buffer.
//
// @created-by T047
type mwEnv struct {
	cs     *mcp.ClientSession
	stderr *syncBuffer
}

// newMWEnv starts a server over in-memory transports. A nil open gives an
// opener that reports a missing database. A nil daemon means no WithDaemon.
//
// @created-by T047
func newMWEnv(t *testing.T, open Opener, d Daemon) *mwEnv {
	t.Helper()
	if open == nil {
		open = func(context.Context) (*store.Store, error) { return nil, fs.ErrNotExist }
	}
	e := &mwEnv{stderr: &syncBuffer{}}
	opts := []Option{WithStderr(e.stderr), WithClock(func() time.Time { return fixedNow })}
	if d != nil {
		opts = append(opts, WithDaemon(d))
	}
	srv := New(open, "brain.sqlite", "test", opts...)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(t.Context(), serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	e.cs = cs
	return e
}

// waitFor polls cond for up to two seconds.
//
// @created-by T047
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestMiddlewareUnknownTool checks FR-050: an unknown tool gives an isError
// result with the sorted list of the real tools.
//
// @created-by T047
// @modified-by T006
// @spec FR-050
func TestMiddlewareUnknownTool(t *testing.T) {
	d := &fakeDaemon{}
	e := newMWEnv(t, nil, d)
	res, err := callRaw(t, e.cs, "get_context", map[string]any{"query": "x"})
	if err != nil {
		t.Fatalf("protocol error %v; want a tool result with isError", err)
	}
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	want := `unknown tool "get_context"; available tools: about_me, explain_scope, find_similar_features, get_card, ` +
		`get_decisions, get_project_summary, list_due, list_sources, rate_card, recent, record_note, record_outcome, search, search_context`
	if got := resultText(t, res); got != want {
		t.Fatalf("text = %q\nwant   %q", got, want)
	}
	// FR-052: the unknown call is a failed call, so it is reported once.
	waitFor(t, "the failure report", func() bool { return len(d.reports()) > 0 })
	got := d.reports()
	if len(got) != 1 || got[0].Tool != "get_context" || got[0].Error != want {
		t.Fatalf("reports = %+v; want one for get_context with the FR-050 text", got)
	}
}

// TestUnknownToolListMatchesToolsList checks that the FR-050 list equals the
// tools/list names, so a new tool cannot be forgotten.
//
// @created-by T055
// @spec FR-050
func TestUnknownToolListMatchesToolsList(t *testing.T) {
	e := newMWEnv(t, nil, &fakeDaemon{})
	var names []string
	for tool, err := range e.cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	res, err := callRaw(t, e.cs, "no_such_tool", map[string]any{})
	if err != nil {
		t.Fatalf("protocol error %v", err)
	}
	want := `unknown tool "no_such_tool"; available tools: ` + strings.Join(names, ", ")
	if got := resultText(t, res); got != want {
		t.Fatalf("text = %q\nwant   %q", got, want)
	}
}

// TestMiddlewareReportsBadLimit checks that a bad limit sends one Failure with
// the error text and without the arguments.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareReportsBadLimit(t *testing.T) {
	d := &fakeDaemon{}
	e := newMWEnv(t, nil, d)
	text := requireToolError(t, e.cs, "search", map[string]any{"query": "secret-needle", "limit": 99})
	waitFor(t, "the failure report", func() bool { return len(d.reports()) > 0 })
	got := d.reports()
	if len(got) != 1 {
		t.Fatalf("reports = %d; want 1: %+v", len(got), got)
	}
	if got[0].Tool != "search" || !got[0].At.Equal(fixedNow) || got[0].Error != text {
		t.Fatalf("report = %+v; want tool search, at %v, error %q", got[0], fixedNow, text)
	}
	if strings.Contains(got[0].Error, "secret-needle") {
		t.Fatalf("report holds an argument value: %q", got[0].Error)
	}
}

// TestMiddlewareReportsMissingDatabase checks that a missing database sends one Failure.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareReportsMissingDatabase(t *testing.T) {
	d := &fakeDaemon{}
	e := newMWEnv(t, nil, d)
	text := requireToolError(t, e.cs, "recent", map[string]any{})
	waitFor(t, "the failure report", func() bool { return len(d.reports()) > 0 })
	got := d.reports()
	if len(got) != 1 || got[0].Tool != "recent" || got[0].Error != text {
		t.Fatalf("reports = %+v; want one for recent with error %q", got, text)
	}
	if !strings.Contains(text, "memortex database not found") {
		t.Fatalf("error text = %q; want the not-found text", text)
	}
}

// TestMiddlewareSuccessSendsNothing checks that a successful call sends no report.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareSuccessSendsNothing(t *testing.T) {
	d := &fakeDaemon{}
	st := newStore(t)
	e := newMWEnv(t, func(context.Context) (*store.Store, error) { return st, nil }, d)
	res := callTool(t, e.cs, "search", map[string]any{"query": "sqlite"})
	if res.IsError {
		t.Fatalf("search failed: %s", resultText(t, res))
	}
	time.Sleep(100 * time.Millisecond)
	if got := d.reports(); len(got) != 0 {
		t.Fatalf("reports = %+v; want none", got)
	}
	if got := e.stderr.String(); got != "" {
		t.Fatalf("stderr = %q; want empty", got)
	}
}

// TestMiddlewareSlowReportDoesNotDelay checks that a report that takes 3 s
// delays the answer by less than 50 ms.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareSlowReportDoesNotDelay(t *testing.T) {
	args := map[string]any{"query": "x", "limit": 99}
	fast := newMWEnv(t, nil, &fakeDaemon{})
	start := time.Now()
	requireToolError(t, fast.cs, "search", args)
	base := time.Since(start)

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	d := &fakeDaemon{hold: release}
	slow := newMWEnv(t, nil, d)
	start = time.Now()
	requireToolError(t, slow.cs, "search", args)
	took := time.Since(start)
	if took > base+50*time.Millisecond {
		t.Fatalf("answer took %v with a slow report; %v without; want at most 50 ms more", took, base)
	}
	waitFor(t, "the slow report to start", func() bool { return len(d.reports()) > 0 })
}

// TestMiddlewareReportErrorWritesStderr checks the stderr line when the report fails.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareReportErrorWritesStderr(t *testing.T) {
	d := &fakeDaemon{reportErr: ErrDaemonNotRunning}
	e := newMWEnv(t, nil, d)
	text := requireToolError(t, e.cs, "recent", map[string]any{})
	want := "mcp tool failed tool=recent error=" + text
	waitFor(t, "the stderr line", func() bool { return strings.Contains(e.stderr.String(), "mcp tool failed") })
	got := strings.TrimRight(e.stderr.String(), "\n")
	if got != want || strings.Count(e.stderr.String(), "\n") != 1 {
		t.Fatalf("stderr = %q; want one line %q", e.stderr.String(), want)
	}
}

// TestMiddlewareWithoutDaemonWritesStderr checks that without a Daemon only the
// stderr line is written.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareWithoutDaemonWritesStderr(t *testing.T) {
	e := newMWEnv(t, nil, nil)
	text := requireToolError(t, e.cs, "recent", map[string]any{})
	want := "mcp tool failed tool=recent error=" + text
	waitFor(t, "the stderr line", func() bool { return strings.Contains(e.stderr.String(), "mcp tool failed") })
	if got := strings.TrimRight(e.stderr.String(), "\n"); got != want {
		t.Fatalf("stderr = %q; want %q", got, want)
	}
}

// TestMiddlewareRecordOutcomeNotRunningStderrOnly checks that the record_outcome
// "daemon does not run" error goes to stderr and is not reported to the daemon.
//
// @created-by T047
// @spec FR-052
func TestMiddlewareRecordOutcomeNotRunningStderrOnly(t *testing.T) {
	d := &fakeDaemon{err: ErrDaemonNotRunning}
	e := newMWEnv(t, nil, d)
	text := requireToolError(t, e.cs, "record_outcome", outcomeArgs())
	waitFor(t, "the stderr line", func() bool { return strings.Contains(e.stderr.String(), "mcp tool failed") })
	want := "mcp tool failed tool=record_outcome error=" + text
	if got := strings.TrimRight(e.stderr.String(), "\n"); got != want {
		t.Fatalf("stderr = %q; want %q", got, want)
	}
	if got := d.reports(); len(got) != 0 {
		t.Fatalf("reports = %+v; want none (the daemon is not running)", got)
	}
}
