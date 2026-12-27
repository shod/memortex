package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/platform"
)

const (
	// exitFailure is the exit code of a failed start (contracts/cli.md).
	exitFailure = 1
	// exitAlreadyRunning is the exit code when another server holds panel.lock.
	exitAlreadyRunning = 4
	// idleLimit is how long serve runs without a request and without a /live
	// subscriber before it stops (FR-004).
	idleLimit = 60 * time.Minute
)

// activity tracks requests and long-lived requests (the /live stream) for the
// idle stop. The /live hub calls Begin when a subscriber connects and End when
// it leaves.
//
// @created-by T012
// @spec FR-004
type activity struct {
	mu     sync.Mutex
	now    func() time.Time
	last   time.Time
	active int
}

// newActivity returns a tracker that counts from now.
//
// @created-by T012
func newActivity(now func() time.Time) *activity {
	return &activity{now: now, last: now()}
}

// Touch records a request at the current time.
//
// @created-by T012
func (a *activity) Touch() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = a.now()
}

// Begin records the start of a long-lived request such as a /live subscriber.
//
// @created-by T012
func (a *activity) Begin() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.active++
	a.last = a.now()
}

// End records the end of a long-lived request. The idle time counts from here.
//
// @created-by T012
func (a *activity) End() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active > 0 {
		a.active--
	}
	a.last = a.now()
}

// Idle reports whether no request ran for limit and no long-lived request is open.
//
// @created-by T012
func (a *activity) Idle(limit time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active == 0 && a.now().Sub(a.last) >= limit
}

// serveOptions is the input of serve. Tests fill every field; the command fills
// them from the flags, the config and the real clock.
//
// @created-by T012
// @spec FR-004
type serveOptions struct {
	// DataDir holds panel.lock, panel.secret and panel.json.
	DataDir string
	// ConfigPath is named in the "port is in use" message.
	ConfigPath string
	// Port is the TCP port on 127.0.0.1. Zero picks a free port (tests).
	Port int
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Tick delivers the idle checks. Nil means a real one-minute ticker.
	Tick <-chan time.Time
	// Activity is the tracker the handler and the /live hub report to. Nil
	// means serve creates one over Now.
	Activity *activity
	// Backend answers the pages. Nil means the real backend over apiclient.
	Backend Backend
	// Stderr receives the one-line errors.
	Stderr io.Writer
}

// Log rotation limits of memortex-panel.log and the idle check period.
const (
	logMaxBytes    = 5 * 1024 * 1024
	logMaxFiles    = 3
	idleTick       = time.Minute
	shutdownGrace  = 3 * time.Second
	routeUnmatched = "unmatched"
)

// serve runs the panel server until ctx ends or the idle limit passes. It
// returns the process exit code.
//
// @created-by T012
// @modified-by T013, T020
// @spec FR-004
func serve(ctx context.Context, o serveOptions) int {
	fail := func(format string, args ...any) int {
		if o.Stderr != nil {
			_, _ = fmt.Fprintf(o.Stderr, "memortex-panel: "+format+"\n", args...)
		}
		return exitFailure
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return fail("create data folder: %v", err)
	}

	lock, err := platform.AcquireLock(config.PanelLockPath(o.DataDir))
	if err != nil {
		if errors.Is(err, platform.ErrLocked) {
			if o.Stderr != nil {
				_, _ = fmt.Fprintln(o.Stderr, "memortex-panel is already running")
			}
			return exitAlreadyRunning
		}
		return fail("take the panel lock: %v", err)
	}
	defer func() { _ = lock.Release() }()

	log, closeLog := openServeLog(o.DataDir, o.Stderr)
	defer closeLog()

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(o.Port)))
	if err != nil {
		return fail("port %d is in use; set panel_port in %s", o.Port, o.ConfigPath)
	}
	defer func() { _ = ln.Close() }()

	act := o.Activity
	if act == nil {
		act = newActivity(now)
	}
	backend := o.Backend
	if backend == nil {
		backend = newAPIBackend(config.Overrides{ConfigPath: o.ConfigPath, DataDir: o.DataDir}, os.Getenv)
	}

	secret := randomToken()
	secretPath, infoPath := config.PanelSecretPath(o.DataDir), config.PanelInfoPath(o.DataDir)
	// The files go away on every exit after this point.
	defer func() {
		_ = os.Remove(infoPath)
		_ = os.Remove(secretPath)
	}()
	if err := writeFileAtomic(secretPath, []byte(secret+"\n")); err != nil {
		return fail("write panel.secret: %v", err)
	}
	info, _ := json.Marshal(struct {
		Addr      string `json:"addr"`
		PID       int    `json:"pid"`
		StartedAt string `json:"started_at"`
	}{ln.Addr().String(), os.Getpid(), now().UTC().Format(time.RFC3339)})
	if err := writeFileAtomic(infoPath, append(info, '\n')); err != nil {
		return fail("write panel.json: %v", err)
	}

	hb := newHub(hubOptions{Backend: backend, Activity: act})
	defer hb.Close()
	handler := withActivity(Handler(Deps{Backend: backend, Now: now, Secret: secret, Addr: ln.Addr().String(), Hub: hb}), act, log)
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	log.Info("panel started", "addr", ln.Addr().String())

	tick := o.Tick
	if tick == nil {
		t := time.NewTicker(idleTick)
		defer t.Stop()
		tick = t.C
	}
	code := 0
loop:
	for {
		select {
		case <-ctx.Done():
			log.Info("panel stopping", "reason", "signal")
			break loop
		case <-tick:
			if act.Idle(idleLimit) {
				log.Info("panel stopping", "reason", "idle")
				break loop
			}
		case err := <-serveErr:
			if !errors.Is(err, http.ErrServerClosed) {
				log.Error("panel server failed", "err", err.Error())
				code = fail("serve: %v", err)
			}
			break loop
		}
	}
	shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		_ = srv.Close() // open /live streams do not block the exit
	}
	return code
}

// openServeLog opens memortex-panel.log. When the file cannot be opened it warns
// on stderr and logs nothing, so the server still starts.
//
// @created-by T013
// @spec FR-082
func openServeLog(dataDir string, stderr io.Writer) (*slog.Logger, func()) {
	rw, err := logging.NewRotatingWriter(config.PanelLogPath(dataDir), logMaxBytes, logMaxFiles)
	if err != nil {
		if stderr != nil {
			_, _ = fmt.Fprintf(stderr, "memortex-panel: log file disabled: %v\n", err)
		}
		return slog.New(slog.DiscardHandler), func() {}
	}
	return logging.New(rw, slog.LevelInfo), func() { _ = rw.Close() }
}

// statusWriter records the status code of a response. Unwrap keeps Flush and
// the other optional interfaces of the real writer reachable (the /live stream).
//
// @created-by T013
type statusWriter struct {
	http.ResponseWriter
	status int
}

// WriteHeader records the status and passes it on.
//
// @created-by T013
func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write records the implicit 200 and passes the bytes on.
//
// @created-by T013
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap returns the real writer.
//
// @created-by T013
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// withActivity reports every request to act and logs method, route pattern,
// status and duration. It never logs the path, the query, a cookie, a code or
// the secret (research R12, FR-082).
//
// @created-by T013
// @spec FR-004, FR-082
func withActivity(next http.Handler, act *activity, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		act.Touch()
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		route := r.Pattern // set by the mux on this request
		if route == "" {
			route = routeUnmatched
		}
		log.Info("request", "method", r.Method, "route", route, "status", status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

// writeFileAtomic writes data with mode 0600 through a temp file and a rename,
// so a reader never sees a partial file. On Windows the profile ACL applies.
//
// @created-by T013
// @spec FR-008
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".panel-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
