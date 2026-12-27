package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// eventDeadline is the time limit for one event (SC-002).
const eventDeadline = time.Second

// quietJob is a sync job that finds nothing. Its first run waits for gate, so
// the run does not end before the test client is connected (the daemon runs its
// first pass at once, before the client can open /events).
//
// @created-by T029
type quietJob struct {
	gate  <-chan struct{}
	first sync.Once
}

// Run returns a small fixed result, after gate is closed on the first run.
func (j *quietJob) Run(ctx context.Context, _ scheduler.Trigger) (scheduler.Result, error) {
	j.first.Do(func() {
		select {
		case <-j.gate:
		case <-ctx.Done():
		}
	})
	return scheduler.Result{ItemsSeen: 1, ItemsNew: 1}, nil
}

// gatedProvider is a fake carder provider whose Call waits for gate. The carder
// makes its first pass at once; the gate keeps the card from existing before the
// test client is connected.
//
// @created-by T029
type gatedProvider struct {
	answerProvider
	gate <-chan struct{}
}

// Call waits for the gate, then returns the fixed answer.
func (p gatedProvider) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	select {
	case <-p.gate:
	case <-ctx.Done():
		return carder.Response{}, ctx.Err()
	}
	return p.answerProvider.Call(ctx, req)
}

// eventsDaemon is a daemon run for the events tests, with its API client.
//
// @created-by T029
type eventsDaemon struct {
	cfg    config.Config
	stream *apiclient.Stream
	sched  *scheduler.Scheduler
	st     *store.Store
	cancel context.CancelFunc
	done   chan int
	stderr *bytes.Buffer
}

// startEventsDaemon runs the daemon with hooks, waits for "ready", and opens
// /events with the client. The token is read from the token file at run time.
// The cleanup stops the daemon.
//
// @created-by T029
// @spec FR-031
func startEventsDaemon(t *testing.T, cfg config.Config, hooks *runHooks) *eventsDaemon {
	t.Helper()
	d := &eventsDaemon{cfg: cfg, done: make(chan int, 1), stderr: &bytes.Buffer{}}
	userStart := hooks.afterStart
	started := make(chan struct{})
	hooks.afterStart = func(sched *scheduler.Scheduler, st *store.Store) {
		d.sched, d.st = sched, st
		close(started)
		if userStart != nil {
			userStart(sched, st)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() { d.done <- runDaemonWith(ctx, cfg, d.stderr, hooks) }()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-d.done:
			d.done <- code
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop at cleanup")
		}
	})

	readyWait := perfslack.Scale(5 * time.Second)
	deadline := time.Now().Add(readyWait)
	for {
		data, _ := os.ReadFile(config.LogPath(cfg.DataDir))
		if strings.Contains(string(data), `"msg":"ready"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ready log line did not appear within %v\nstderr: %s", readyWait, d.stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-started:
	default:
		t.Fatal("the daemon did not call the afterStart hook")
	}

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	sctx, scancel := context.WithCancel(context.Background())
	t.Cleanup(scancel)
	s, err := apiclient.New(ep).Events(sctx)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	d.stream = s
	// The first frame is hello: the stream is live from here on.
	if ev := d.next(t, eventDeadline); ev.Name != apiproto.EventHello {
		t.Fatalf("first event = %q, want %q", ev.Name, apiproto.EventHello)
	}
	return d
}

// next returns the next event or fails the test after limit.
//
// @created-by T029
func (d *eventsDaemon) next(t *testing.T, limit time.Duration) apiproto.Event {
	t.Helper()
	ev, ok := d.tryNext(limit)
	if !ok {
		t.Fatalf("no event within %s (stream error: %v)\nstderr: %s", limit, d.stream.Err(), d.stderr.String())
	}
	return ev
}

// tryNext returns the next event, or false after limit or when the stream ends.
//
// @created-by T029
func (d *eventsDaemon) tryNext(limit time.Duration) (apiproto.Event, bool) {
	select {
	case ev, ok := <-d.stream.C():
		return ev, ok
	case <-time.After(limit):
		return apiproto.Event{}, false
	}
}

// waitFor reads events until one passes match, and fails the test when it does
// not arrive within limit. Events that do not match are skipped.
//
// @created-by T029
// @spec SC-002
func (d *eventsDaemon) waitFor(t *testing.T, name string, limit time.Duration, match func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			t.Fatalf("event %q did not arrive within %s", name, limit)
		}
		ev, ok := d.tryNext(left)
		if !ok {
			t.Fatalf("event %q did not arrive within %s (stream error: %v)", name, limit, d.stream.Err())
		}
		if ev.Name != name {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatalf("event %q data %q: %v", name, ev.Data, err)
		}
		if match == nil || match(data) {
			return data
		}
	}
}

// TestAPIEventsSyncAndWarnings checks the sync and warning events in a daemon
// with a test registry. A manual trigger gives sync.started and sync.finished;
// a "format" warning gives format.warning; a "root_missing" warning gives no
// event. Every event must arrive within one second (SC-002).
//
// @created-by T029
// @spec FR-031
// @spec SC-002
func TestAPIEventsSyncAndWarnings(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	seed, err := store.Open(context.Background(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	srcID, err := seed.UpsertSource(context.Background(), store.Source{Kind: "github", Name: "events-src", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	reg := scheduler.NewRegistry()
	gate := make(chan struct{})
	reg.Register("github", func(store.Source) (scheduler.Job, error) { return &quietJob{gate: gate}, nil })
	d := startEventsDaemon(t, cfg, &runHooks{tick: 20 * time.Millisecond, registry: reg})

	// The first pass after start runs the source with the timer trigger. It is
	// held at the gate until the client is connected; wait for it to end, so the
	// manual trigger below is not merged into it.
	close(gate)
	d.waitFor(t, apiproto.EventSyncFinished, 5*time.Second, nil)

	d.sched.Trigger(srcID)
	started := d.waitFor(t, apiproto.EventSyncStarted, eventDeadline, func(m map[string]any) bool { return m["trigger"] == "manual" })
	if started["source"] != "events-src" {
		t.Errorf("sync.started source = %v, want events-src", started["source"])
	}
	finished := d.waitFor(t, apiproto.EventSyncFinished, eventDeadline, nil)
	if finished["source"] != "events-src" || finished["status"] != "ok" {
		t.Errorf("sync.finished = %v, want source events-src and status ok", finished)
	}

	// A root_missing warning gives no event. The format warning after it must
	// be the next warning event: nothing else is queued before it.
	ctx := context.Background()
	if err := d.st.RaiseWarning(ctx, store.SourceWarning{SourceID: srcID, Kind: "root_missing", Message: "root folder is missing"}); err != nil {
		t.Fatalf("raise root_missing: %v", err)
	}
	if err := d.st.RaiseWarning(ctx, store.SourceWarning{SourceID: srcID, Kind: "format", Message: "unknown line shape"}); err != nil {
		t.Fatalf("raise format: %v", err)
	}
	for {
		ev := d.next(t, eventDeadline)
		if strings.HasPrefix(ev.Name, "sync.") {
			continue
		}
		if ev.Name != apiproto.EventFormatWarning {
			t.Fatalf("event after warnings = %q (%s), want %q and no event for root_missing", ev.Name, ev.Data, apiproto.EventFormatWarning)
		}
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatalf("format.warning data %q: %v", ev.Data, err)
		}
		if data["source"] != "events-src" || data["message"] != "unknown line shape" {
			t.Errorf("format.warning = %v, want source events-src and the raised message", data)
		}
		break
	}
}

// TestAPIEventsCardCreated runs the carder with a fake provider on a fixture
// Claude Code root and checks that a client on /events gets card.created.
// The segments are closed by a first sync before the daemon starts (as in
// TestCarderEndToEnd). The wait covers the whole pipeline, so its limit is
// longer than the one-second delivery limit of SC-002.
//
// @created-by T029
// @spec FR-031
// @spec SC-002
func TestAPIEventsCardCreated(t *testing.T) {
	ctx := context.Background()
	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}

	root := filepath.Join(t.TempDir(), "projects")
	fixture, err := os.ReadFile(filepath.Join("..", "collector", "claudecode", "testdata", "dialog_bugfix.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	folder := filepath.Join(root, "C--Projects-demo")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(folder, "sess-bugfix.jsonl"), fixture, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}

	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	srcJSON := `{"roots":[` + jsonString(root) + `]}`
	id, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, nil)(store.Source{ID: id, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	gate := make(chan struct{})
	d := startEventsDaemon(t, cfg, &runHooks{tick: 20 * time.Millisecond, provider: gatedProvider{answerProvider: answerProvider{text: string(answer)}, gate: gate}})
	// The carder made its first pass at once and waits at the gate; the client
	// is connected now.
	close(gate)
	card := d.waitFor(t, apiproto.EventCardCreated, 10*time.Second, nil)
	if _, ok := card["card_id"]; !ok {
		t.Errorf("card.created = %v, want a card_id field", card)
	}
	if title, _ := card["title"].(string); title == "" {
		t.Errorf("card.created = %v, want a title", card)
	}
}
