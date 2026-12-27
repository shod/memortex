package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// pauseWait is the time limit for a client to see a pause, a resume or a
// settings change (SC-005). Every wait in this file is capped by a constant.
const pauseWait = 2 * time.Second

// pauseSourceName is the name of the source that the pause tests seed.
const pauseSourceName = "pause-src"

// pausedLine matches the paused line of the text status. The group is the
// "since" time (contracts/status-delta.md).
var pausedLine = regexp.MustCompile(`(?m)^Paused:\s+yes \(since ([^)\r\n]+)\)\s*$`)

// notPausedLine matches the paused line of a daemon that is not paused.
var notPausedLine = regexp.MustCompile(`(?m)^Paused:\s+no\s*$`)

// countJob is a sync job that counts its runs.
//
// @created-by T050
// @spec FR-021
type countJob struct{ runs *atomic.Int64 }

// Run counts the run and finds nothing.
func (j countJob) Run(context.Context, scheduler.Trigger) (scheduler.Result, error) {
	j.runs.Add(1)
	return scheduler.Result{ItemsSeen: 1}, nil
}

// pauseHooks returns run hooks with a fast tick, a registry whose "github"
// jobs count their runs, and a fake carder provider with nothing to do.
//
// @created-by T050
// @spec FR-021
func pauseHooks(runs *atomic.Int64) *runHooks {
	reg := scheduler.NewRegistry()
	reg.Register("github", func(store.Source) (scheduler.Job, error) { return countJob{runs: runs}, nil })
	return &runHooks{tick: 20 * time.Millisecond, registry: reg, provider: answerProvider{}}
}

// seedPauseStore creates the store with one enabled "github" source (and, when
// withCard is true, one card). It returns the source id.
//
// @created-by T050
// @spec FR-021
func seedPauseStore(t *testing.T, cfg config.Config, withCard bool) int64 {
	t.Helper()
	ctx := t.Context()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	seed, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	id, err := seed.UpsertSource(ctx, store.Source{Kind: "github", Name: pauseSourceName, Enabled: true, SyncIntervalS: 3600})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	if withCard {
		storetest.SeedCards(t, seed, []store.Card{
			{Type: "note", Title: "Zebrafish rollout", Summary: "zebrafish rollout plan", Importance: 2},
		})
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
	return id
}

// pauseDaemon is a daemon run for the pause tests, with an API client.
//
// @created-by T050
// @spec FR-021
type pauseDaemon struct {
	cfg    config.Config
	ep     apiclient.Endpoint
	client *apiclient.Client
	sched  *scheduler.Scheduler
	st     *store.Store
	cancel context.CancelFunc
	done   chan int
	stderr *bytes.Buffer
}

// startPauseDaemon runs the daemon with hooks and waits until the API answers
// /status. The cleanup stops the daemon if the test did not. The token is read
// by Discover from the token file; the test never holds a token literal.
//
// @created-by T050
// @spec FR-021
func startPauseDaemon(t *testing.T, cfg config.Config, hooks *runHooks) *pauseDaemon {
	t.Helper()
	d := &pauseDaemon{cfg: cfg, done: make(chan int, 1), stderr: &bytes.Buffer{}}
	started := make(chan struct{})
	hooks.afterStart = func(sched *scheduler.Scheduler, st *store.Store) {
		d.sched, d.st = sched, st
		close(started)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() { d.done <- runDaemonWith(ctx, cfg, d.stderr, hooks) }()
	t.Cleanup(func() { d.stop(t) })

	deadline := time.Now().Add(5 * time.Second)
	for {
		if ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }}); err == nil {
			d.ep, d.client = ep, apiclient.New(ep, apiclient.WithTimeout(3*time.Second))
			if _, err := d.client.Status(context.Background()); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the API did not answer within 5s\nstderr: %s", d.stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon did not call the afterStart hook")
	}
	return d
}

// stop cancels the run and waits for the exit. It is safe to call twice.
//
// @created-by T050
func (d *pauseDaemon) stop(t *testing.T) {
	t.Helper()
	d.cancel()
	select {
	case code := <-d.done:
		d.done <- code
	case <-time.After(10 * time.Second):
		t.Error("daemon did not stop within 10s")
	}
}

// call sends one request with a plain net/http client. The client has no pause,
// resume or settings methods yet (T058 adds them). It returns the status code
// and the body.
//
// @created-by T050
// @spec FR-021
// @spec FR-022
func (d *pauseDaemon) call(t *testing.T, method, path, body string) (int, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+d.ep.Addr+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+d.ep.Token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return resp.StatusCode, data
}

// setPause calls POST /sync/pause or /sync/resume and checks the answer.
//
// @created-by T050
// @spec FR-021
func (d *pauseDaemon) setPause(t *testing.T, paused bool) {
	t.Helper()
	path := "/sync/resume"
	if paused {
		path = "/sync/pause"
	}
	code, data := d.call(t, http.MethodPost, path, "")
	if code != http.StatusOK {
		t.Fatalf("POST %s = %d %s, want 200", path, code, data)
	}
	var ans apiproto.SyncAnswer
	if err := json.Unmarshal(data, &ans); err != nil {
		t.Fatalf("POST %s answer %q: %v", path, data, err)
	}
	if ans.Paused != paused {
		t.Errorf("POST %s answer paused = %v, want %v", path, ans.Paused, paused)
	}
}

// pollUntil calls cond every 25 ms until it reports true, and fails the test
// when limit passes. cond returns the reason text for the failure message.
//
// @created-by T050
// @spec SC-005
func pollUntil(t *testing.T, limit time.Duration, what string, cond func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		ok, detail := cond()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s not seen within %s: %s", what, limit, detail)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// waitAPIStatus polls GET /status until match is true.
//
// @created-by T050
// @spec SC-005
func (d *pauseDaemon) waitAPIStatus(t *testing.T, what string, match func(apiproto.Status) bool) {
	t.Helper()
	pollUntil(t, pauseWait, what, func() (bool, string) {
		st, err := d.client.Status(context.Background())
		if err != nil {
			return false, err.Error()
		}
		return match(st), "paused=" + boolText(st.Paused) + ", carder=" + st.Carder.State
	})
}

// boolText returns "true" or "false".
func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// cliStatus builds the report of `memortex status` for a running daemon
// and returns the text form and the decoded JSON form.
//
// @created-by T050
// @spec FR-004
// @spec FR-021
func cliStatus(t *testing.T, cfg config.Config) (string, map[string]any) {
	t.Helper()
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: true}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var text, js bytes.Buffer
	if err := r.WriteText(&text); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if err := r.WriteJSON(&js); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(js.Bytes(), &m); err != nil {
		t.Fatalf("status JSON %q: %v", js.String(), err)
	}
	return text.String(), m
}

// carderStateOf returns carder.state from the decoded status JSON.
func carderStateOf(m map[string]any) string {
	c, _ := m["carder"].(map[string]any)
	s, _ := c["state"].(string)
	return s
}

// checkPausedStatus checks the three views of a pause: the API, the text
// status and the JSON status. It returns the "since" text of the paused line.
//
// @created-by T050
// @spec FR-010
// @spec FR-021
// @spec SC-005
func checkPausedStatus(t *testing.T, d *pauseDaemon) string {
	t.Helper()
	d.waitAPIStatus(t, "GET /status with paused=true and carder paused_user", func(st apiproto.Status) bool {
		return st.Paused && st.Carder.State == apiproto.CarderPausedUser
	})
	text, js := cliStatus(t, d.cfg)
	m := pausedLine.FindStringSubmatch(text)
	if m == nil {
		t.Errorf("text status has no %q line:\n%s", "Paused: yes (since <time>)", text)
	}
	if got, ok := js["paused"].(bool); !ok || !got {
		t.Errorf("JSON status paused = %v, want true", js["paused"])
	}
	if got := carderStateOf(js); got != apiproto.CarderPausedUser {
		t.Errorf("JSON status carder.state = %q, want %q", got, apiproto.CarderPausedUser)
	}
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// TestPauseShowsInStatus pauses the daemon through the API. The API status, the
// text status and the JSON status must show the pause, and the carder state must
// be paused_user, all within two seconds. Before the pause the status shows
// "Paused: no" and "paused": false.
//
// @created-by T050
// @spec FR-010
// @spec FR-021
// @spec SC-005
func TestPauseShowsInStatus(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	seedPauseStore(t, cfg, false)
	d := startPauseDaemon(t, cfg, pauseHooks(&atomic.Int64{}))

	text, js := cliStatus(t, cfg)
	if !notPausedLine.MatchString(text) {
		t.Errorf("text status before the pause has no %q line:\n%s", "Paused: no", text)
	}
	if got, ok := js["paused"].(bool); !ok || got {
		t.Errorf("JSON status before the pause: paused = %v, want false", js["paused"])
	}

	d.setPause(t, true)
	if since := checkPausedStatus(t, d); since == "" {
		t.Error("the paused line has an empty since time")
	}
}

// TestPauseSurvivesRestart pauses the daemon, stops it, and starts it again on
// the same data folder. The pause must stay on, with the same since time, and
// the scheduler must start no sync (FR-021). The since time must be stored: the
// settings table keeps only the value today (note for T057).
//
// @created-by T050
// @spec FR-021
func TestPauseSurvivesRestart(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	seedPauseStore(t, cfg, false)
	first := startPauseDaemon(t, cfg, pauseHooks(&atomic.Int64{}))
	first.setPause(t, true)
	since := checkPausedStatus(t, first)
	first.stop(t)

	runs := &atomic.Int64{}
	second := startPauseDaemon(t, cfg, pauseHooks(runs))
	if again := checkPausedStatus(t, second); again != since {
		t.Errorf("since time after the restart = %q, want %q", again, since)
	}
	// The first pass after a start runs a never-synced source. Under the pause
	// it must not start.
	time.Sleep(300 * time.Millisecond)
	if n := runs.Load(); n != 0 {
		t.Errorf("sync runs after a restart under the pause = %d, want 0", n)
	}
}

// TestResumeRunsSyncsAgain pauses and resumes the daemon. While paused, a
// trigger and POST /sync start nothing (POST /sync answers 409 paused). After
// the resume, a trigger and POST /sync start the sync again.
//
// The scheduler clock cannot be replaced from the run hooks, and the lowest
// interval is 60 s. So "scheduled syncs" are checked with the scheduler's own
// trigger path, which the pause blocks in the same place as the timer.
//
// @created-by T050
// @spec FR-020
// @spec FR-021
// @spec SC-005
func TestResumeRunsSyncsAgain(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	srcID := seedPauseStore(t, cfg, false)
	runs := &atomic.Int64{}
	d := startPauseDaemon(t, cfg, pauseHooks(runs))

	// The first pass after the start runs the source once.
	pollUntil(t, 5*time.Second, "the first sync run", func() (bool, string) {
		return runs.Load() >= 1, "no run yet"
	})

	d.setPause(t, true)
	d.waitAPIStatus(t, "paused=true", func(st apiproto.Status) bool { return st.Paused })
	before := runs.Load()

	code, data := d.call(t, http.MethodPost, "/sync", "{}")
	var apiErr struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &apiErr)
	if code != http.StatusConflict || apiErr.Error.Code != apiproto.CodePaused {
		t.Errorf("POST /sync while paused = %d %s, want 409 %s", code, data, apiproto.CodePaused)
	}
	d.sched.Trigger(srcID)
	time.Sleep(300 * time.Millisecond)
	if n := runs.Load(); n != before {
		t.Errorf("sync runs while paused = %d, want %d (no new run)", n, before)
	}

	d.setPause(t, false)
	d.waitAPIStatus(t, "paused=false", func(st apiproto.Status) bool { return !st.Paused })
	d.sched.Trigger(srcID)
	pollUntil(t, pauseWait, "a sync run after the resume", func() (bool, string) {
		return runs.Load() > before, "no new run"
	})

	after := runs.Load()
	code, data = d.call(t, http.MethodPost, "/sync", "{}")
	if code != http.StatusAccepted {
		t.Fatalf("POST /sync after the resume = %d %s, want 202", code, data)
	}
	var ans apiproto.SyncAnswer
	if err := json.Unmarshal(data, &ans); err != nil {
		t.Fatalf("POST /sync answer %q: %v", data, err)
	}
	if ans.Paused {
		t.Error("POST /sync answer paused = true after the resume")
	}
	pollUntil(t, pauseWait, "a sync run from POST /sync", func() (bool, string) {
		return runs.Load() > after, "no new run"
	})
}

// TestMCPSearchWorksWhilePaused pauses the daemon and calls the MCP search
// tool. The pause must not touch MCP reads (FR-021).
//
// @created-by T050
// @spec FR-021
func TestMCPSearchWorksWhilePaused(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	seedPauseStore(t, cfg, true)
	d := startPauseDaemon(t, cfg, pauseHooks(&atomic.Int64{}))
	d.setPause(t, true)
	d.waitAPIStatus(t, "paused=true", func(st apiproto.Status) bool { return st.Paused })

	ctx := t.Context()
	srv := newMCPServer(cfg)
	serverT, clientT := mcp.NewInMemoryTransports()
	srvCtx, stopSrv := context.WithCancel(ctx)
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		_ = srv.Run(srvCtx, serverT)
	}()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "pause-test", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	})

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "zebrafish", "limit": 5}})
	if err != nil {
		t.Fatalf("search while paused: %v", err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	if res.IsError || !strings.Contains(text.String(), "Zebrafish rollout") {
		t.Errorf("search while paused: isError = %v, text = %q, want the seeded card", res.IsError, text.String())
	}
}

// TestSettingsPatchAppliesWithoutRestart changes budget.daily_usd through
// PATCH /settings. The real reader of the carder budget check, GET /costs and
// the status limits must all show the new value within two seconds, with no
// restart of the daemon (SC-005, FR-022).
//
// @created-by T050
// @spec FR-022
// @spec SC-005
func TestSettingsPatchAppliesWithoutRestart(t *testing.T) {
	const want = 0.25
	cfg := apiTestConfig(t, loopbackPort(t))
	seedPauseStore(t, cfg, false)
	d := startPauseDaemon(t, cfg, pauseHooks(&atomic.Int64{}))

	if got := carder.ReadSettings(t.Context(), d.st).Limits.USD; got == want {
		t.Fatalf("daily limit before the change is already %v; pick another test value", want)
	}
	code, data := d.call(t, http.MethodPatch, "/settings", `{"budget.daily_usd": 0.25}`)
	if code != http.StatusOK {
		t.Fatalf("PATCH /settings = %d %s, want 200", code, data)
	}

	pollUntil(t, pauseWait, "the new daily limit in the budget reader, /costs and status", func() (bool, string) {
		reader := carder.ReadSettings(t.Context(), d.st).Limits.USD
		costs, err := d.client.Costs(context.Background())
		if err != nil {
			return false, err.Error()
		}
		_, js := cliStatus(t, cfg)
		carderPart, _ := js["carder"].(map[string]any)
		limits, _ := carderPart["limits"].(map[string]any)
		inStatus, _ := limits["daily_usd"].(float64)
		ok := reader == want && costs.Limits.DailyUSD == want && inStatus == want
		return ok, "reader=" + formatUSD(reader) + " costs=" + formatUSD(costs.Limits.DailyUSD) + " status=" + formatUSD(inStatus)
	})
}

// formatUSD formats a limit for a failure message.
func formatUSD(v float64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
