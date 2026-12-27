package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// Tests of `memortex-panel serve` (contracts/cli.md serve, research R6, R7).
// Every test uses a temp data folder and port 0 or a port the test itself
// holds: never the real ports of a running daemon.
//
// @created-by T012
// @spec FR-004

// serveRun is one running serve call.
type serveRun struct {
	dir    string
	clock  *testClock
	tick   chan time.Time
	act    *activity
	stderr *bytes.Buffer
	cancel context.CancelFunc
	done   chan struct{} // closed when serve returned
	code   int           // the exit code; valid after done is closed
}

// startServe runs serve in a goroutine on a temp data folder and the given port.
func startServe(t *testing.T, dir string, port int) *serveRun {
	t.Helper()
	clock := &testClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	r := &serveRun{
		dir:    dir,
		clock:  clock,
		tick:   make(chan time.Time),
		act:    newActivity(clock.Now),
		stderr: &bytes.Buffer{},
		done:   make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
		}
	})
	go func() {
		defer close(r.done)
		r.code = serve(ctx, serveOptions{
			DataDir:    dir,
			ConfigPath: filepath.Join(dir, "config.toml"),
			Port:       port,
			Now:        clock.Now,
			Tick:       r.tick,
			Activity:   r.act,
			Backend:    newFakeBackend(),
			Stderr:     r.stderr,
		})
	}()
	return r
}

// panelInfoFile is the content of panel.json.
type panelInfoFile struct {
	Addr      string `json:"addr"`
	PID       int    `json:"pid"`
	StartedAt string `json:"started_at"`
}

// waitReady waits for panel.json. It fails when serve returns first.
func (r *serveRun) waitReady(t *testing.T) panelInfoFile {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-r.done:
			t.Fatalf("serve returned %d before panel.json appeared\nstderr: %s", r.code, r.stderr.String())
		case <-deadline:
			t.Fatal("panel.json did not appear in 5 s")
		case <-time.After(10 * time.Millisecond):
		}
		raw, err := os.ReadFile(config.PanelInfoPath(r.dir))
		if err != nil {
			continue
		}
		var info panelInfoFile
		if json.Unmarshal(raw, &info) == nil && info.Addr != "" {
			return info
		}
	}
}

// rawGet sends a GET request with a context.
func rawGet(t *testing.T, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return http.DefaultClient.Do(req)
}

// idleCheck moves the fake clock and delivers two ticks. The tick channel is
// unbuffered, so when the second send returns the first check has finished.
// When serve stops during the checks, idleCheck returns early.
func (r *serveRun) idleCheck(t *testing.T, advance time.Duration) {
	t.Helper()
	r.clock.Advance(advance)
	for range 2 {
		select {
		case r.tick <- r.clock.Now():
		case <-r.done:
			return
		case <-time.After(2 * time.Second):
			t.Fatal("serve did not read the idle tick")
		}
	}
}

// wantExit waits for serve to return and checks the exit code.
func (r *serveRun) wantExit(t *testing.T, want int) {
	t.Helper()
	select {
	case <-r.done:
		if r.code != want {
			t.Fatalf("serve exit = %d, want %d\nstderr: %s", r.code, want, r.stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("serve did not stop; want exit %d", want)
	}
}

// wantRunning checks that serve has not returned.
func (r *serveRun) wantRunning(t *testing.T) {
	t.Helper()
	select {
	case <-r.done:
		t.Fatalf("serve stopped with %d, want it running\nstderr: %s", r.code, r.stderr.String())
	case <-time.After(100 * time.Millisecond):
	}
}

// wantNoFiles checks that panel.secret and panel.json are gone.
func wantNoFiles(t *testing.T, dir string) {
	t.Helper()
	for _, p := range []string{config.PanelSecretPath(dir), config.PanelInfoPath(dir)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists (stat error: %v)", filepath.Base(p), err)
		}
	}
}

// TestServeWritesSecretAndInfo checks the two files: a 43-character secret
// first, then panel.json with addr, pid and started_at.
func TestServeWritesSecretAndInfo(t *testing.T) {
	dir := t.TempDir()
	r := startServe(t, dir, 0)
	info := r.waitReady(t)

	secret, err := os.ReadFile(config.PanelSecretPath(dir))
	if err != nil {
		t.Fatalf("panel.secret missing when panel.json exists: %v", err)
	}
	if got := len(strings.TrimSpace(string(secret))); got != 43 {
		t.Errorf("secret length = %d, want 43", got)
	}
	host, _, err := net.SplitHostPort(info.Addr)
	if err != nil || host != "127.0.0.1" {
		t.Errorf("addr = %q, want 127.0.0.1:<port>", info.Addr)
	}
	if info.PID != os.Getpid() {
		t.Errorf("pid = %d, want %d", info.PID, os.Getpid())
	}
	if _, err := time.Parse(time.RFC3339, info.StartedAt); err != nil {
		t.Errorf("started_at = %q, want RFC 3339: %v", info.StartedAt, err)
	}
	resp, err := rawGet(t, "http://"+info.Addr+"/_ping")
	if err != nil {
		t.Fatalf("GET /_ping: %v", err)
	}
	_ = resp.Body.Close()
}

// TestServeSecondInstance checks exit 4 while another server holds the lock.
func TestServeSecondInstance(t *testing.T) {
	dir := t.TempDir()
	first := startServe(t, dir, 0)
	first.waitReady(t)

	second := startServe(t, dir, 0)
	second.wantExit(t, exitAlreadyRunning)
	if !strings.Contains(second.stderr.String(), "memortex-panel is already running") {
		t.Errorf("stderr = %q, want %q", second.stderr.String(), "memortex-panel is already running")
	}
	first.wantRunning(t) // the second call must not stop or clean up the first
	if _, err := os.Stat(config.PanelInfoPath(dir)); err != nil {
		t.Errorf("panel.json of the first server is gone: %v", err)
	}
}

// TestServePortInUse checks exit 1 and the message with the port and the config path.
func TestServePortInUse(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	dir := t.TempDir()
	r := startServe(t, dir, port)
	r.wantExit(t, exitFailure)
	want := fmt.Sprintf("port %d is in use; set panel_port in %s", port, filepath.Join(dir, "config.toml"))
	if !strings.Contains(r.stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", r.stderr.String(), want)
	}
	wantNoFiles(t, dir)
}

// TestServeStopsWhenIdle checks the 60-minute idle stop: exit 0 and both files removed.
func TestServeStopsWhenIdle(t *testing.T) {
	dir := t.TempDir()
	r := startServe(t, dir, 0)
	r.waitReady(t)

	r.idleCheck(t, idleLimit-time.Minute)
	r.wantRunning(t)

	r.idleCheck(t, 2*time.Minute)
	r.wantExit(t, 0)
	wantNoFiles(t, dir)
}

// TestServeRequestResetsIdle checks that a request restarts the 60 minutes.
func TestServeRequestResetsIdle(t *testing.T) {
	dir := t.TempDir()
	r := startServe(t, dir, 0)
	info := r.waitReady(t)

	r.idleCheck(t, 50*time.Minute)
	resp, err := rawGet(t, "http://"+info.Addr+"/login")
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	_ = resp.Body.Close()

	r.idleCheck(t, 50*time.Minute) // 100 min since start, 50 since the request
	r.wantRunning(t)

	r.idleCheck(t, 20*time.Minute) // 70 min since the request
	r.wantExit(t, 0)
}

// TestServeLiveSubscriberKeepsRunning checks that an open long-lived request
// (a /live subscriber) blocks the idle stop, and that the stop comes 60
// minutes after the last one leaves. The hub reports through activity.Begin
// and activity.End.
func TestServeLiveSubscriberKeepsRunning(t *testing.T) {
	dir := t.TempDir()
	r := startServe(t, dir, 0)
	r.waitReady(t)

	r.act.Begin()
	r.idleCheck(t, 3*time.Hour)
	r.wantRunning(t)

	r.act.End()
	r.idleCheck(t, idleLimit-time.Minute)
	r.wantRunning(t)

	r.idleCheck(t, 2*time.Minute)
	r.wantExit(t, 0)
	wantNoFiles(t, dir)
}

// TestServeStopsOnCancel checks the clean stop on Ctrl+C: exit 0, files removed.
func TestServeStopsOnCancel(t *testing.T) {
	dir := t.TempDir()
	r := startServe(t, dir, 0)
	r.waitReady(t)

	r.cancel()
	r.wantExit(t, 0)
	wantNoFiles(t, dir)
}
