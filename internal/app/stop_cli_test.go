package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
)

// The tests in this file replace package variables, so they do not run in
// parallel.

const (
	// stopTestToken is a fake API token. No output may contain it.
	stopTestToken = "stop-test-token"
	// stopTestShutdownTimeout differs from the default, so a command that does
	// not read the configured value computes another limit.
	stopTestShutdownTimeout = 7 * time.Second

	stopNotRunningOut = "memortex is not running\n"
	stopStoppedOut    = "memortex stopped\n"
)

// lockState is one answer of the fake lock probe.
type lockState struct {
	held bool
	err  error
}

var (
	lockHeld    = lockState{held: true}
	lockFree    = lockState{}
	lockFailure = lockState{err: errors.New("probe: access is denied")}
)

// stopFake holds the calls of the replaced seams.
type stopFake struct {
	env      cmdEnv
	out      bytes.Buffer
	errOut   bytes.Buffer
	probes   int
	requests int
}

// newStopFake builds a command environment in a temporary folder and replaces
// the lock probe. The probe gives the states in order; the last one repeats.
func newStopFake(t *testing.T, states ...lockState) *stopFake {
	t.Helper()
	oldProbe, oldRequest, oldPoll, oldExtra := stopProbeLock, stopRequest, stopPollInterval, stopExtraWait
	oldNotify := stopNotifyContext
	t.Cleanup(func() {
		stopProbeLock, stopRequest, stopPollInterval, stopExtraWait = oldProbe, oldRequest, oldPoll, oldExtra
		stopNotifyContext = oldNotify
	})

	root := t.TempDir()
	f := &stopFake{}
	f.env = cmdEnv{
		Stdout: &f.out,
		Stderr: &f.errOut,
		Getenv: func(string) string { return "" },
		Config: config.Config{
			ConfigPath:      filepath.Join(root, "cfg", "config.toml"),
			DataDir:         filepath.Join(root, "data"),
			ShutdownTimeout: stopTestShutdownTimeout,
		},
	}
	stopPollInterval = time.Millisecond
	stopProbeLock = func(path string) (bool, error) {
		if want := config.LockPath(f.env.Config.DataDir); path != want {
			t.Errorf("probed lock = %q, want %q", path, want)
		}
		s := states[min(f.probes, len(states)-1)]
		f.probes++
		return s.held, s.err
	}
	return f
}

// answer replaces the shutdown request with a fixed result.
func (f *stopFake) answer(err error) {
	stopRequest = func(context.Context, cmdEnv) error {
		f.requests++
		return err
	}
}

// run calls stopCommand. The guard context ends a wait that does not end.
func (f *stopFake) run(t *testing.T, args ...string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return stopCommand(ctx, f.env, args)
}

// check compares the exit code and stdout, looks for the parts in stderr and
// makes sure that no output holds the token.
func (f *stopFake) check(t *testing.T, code, wantCode int, wantOut string, errParts ...string) {
	t.Helper()
	stdout, stderr := f.out.String(), f.errOut.String()
	if code != wantCode {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, wantCode, stderr)
	}
	if stdout != wantOut {
		t.Errorf("stdout = %q, want %q", stdout, wantOut)
	}
	if len(errParts) == 0 && stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	for _, part := range errParts {
		if !strings.Contains(stderr, part) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, part)
		}
	}
	if strings.Contains(stdout+stderr, stopTestToken) {
		t.Errorf("output holds the API token: stdout %q, stderr %q", stdout, stderr)
	}
}

// TestStopCommandFreeLock checks that a free lock sends no request.
//
// @created-by T001
func TestStopCommandFreeLock(t *testing.T) {
	f := newStopFake(t, lockFree)
	f.answer(nil)

	f.check(t, f.run(t), ExitNotRunning, stopNotRunningOut)
	if f.requests != 0 {
		t.Errorf("requests = %d, want 0", f.requests)
	}
}

// TestStopCommandProbeError checks that a failed first probe sends no request.
//
// @created-by T001
func TestStopCommandProbeError(t *testing.T) {
	f := newStopFake(t, lockFailure)
	f.answer(nil)

	f.check(t, f.run(t), ExitFailure, "", "access is denied")
	if f.requests != 0 {
		t.Errorf("requests = %d, want 0", f.requests)
	}
}

// TestStopCommandWaitsForFreeLock checks that stop waits for the lock after an
// accepted request.
//
// @created-by T001
func TestStopCommandWaitsForFreeLock(t *testing.T) {
	f := newStopFake(t, lockHeld, lockHeld, lockHeld, lockFree)
	f.answer(nil)

	f.check(t, f.run(t), ExitOK, stopStoppedOut)
	if f.requests != 1 {
		t.Errorf("requests = %d, want 1", f.requests)
	}
	if f.probes != 4 {
		t.Errorf("probes = %d, want 4", f.probes)
	}
}

// TestStopCommandProbeErrorDuringWait checks that a failed probe neither ends
// the wait nor counts as a free lock.
//
// @created-by T001
func TestStopCommandProbeErrorDuringWait(t *testing.T) {
	f := newStopFake(t, lockHeld, lockFailure, lockFailure, lockFree)
	f.answer(nil)

	f.check(t, f.run(t), ExitOK, stopStoppedOut)
	if f.probes != 4 {
		t.Errorf("probes = %d, want 4", f.probes)
	}
}

// TestStopCommandWaitLimit checks that the limit is
// config.StopLimit(shutdown_timeout) + stopExtraWait. The test makes the extra
// wait negative, so that the right formula gives a limit of 50 ms.
//
// @created-by T001
func TestStopCommandWaitLimit(t *testing.T) {
	if stopExtraWait != 10*time.Second {
		t.Errorf("stopExtraWait = %s, want 10s", stopExtraWait)
	}
	if stopPollInterval != 100*time.Millisecond {
		t.Errorf("stopPollInterval = %s, want 100ms", stopPollInterval)
	}
	const limit = 50 * time.Millisecond
	f := newStopFake(t, lockHeld)
	f.answer(nil)
	stopExtraWait = limit - config.StopLimit(stopTestShutdownTimeout)

	start := time.Now()
	code := f.run(t)
	took := time.Since(start)

	f.check(t, code, ExitFailure, "", limit.String())
	if took < limit || took > time.Second {
		t.Errorf("wait took %s, want about %s", took, limit)
	}
}

// TestStopCommandRequestErrors checks the message of each failed request while
// the lock stays held.
//
// @created-by T001
func TestStopCommandRequestErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		parts []string
	}{
		"api off":        {apiclient.ErrNotRunning, []string{"API", "off", "Ctrl+C"}},
		"rejected token": {apiclient.ErrUnauthorized, []string{"rejected the token", "Ctrl+C"}},
		"other error": {
			errors.New(`request failed: Post "http://127.0.0.1:50123/shutdown": EOF`),
			[]string{`Post "http://127.0.0.1:50123/shutdown": EOF`, "Ctrl+C"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStopFake(t, lockHeld)
			f.answer(tc.err)

			f.check(t, f.run(t), ExitFailure, "", tc.parts...)
			if f.requests != 1 {
				t.Errorf("requests = %d, want 1", f.requests)
			}
		})
	}
}

// TestStopCommandStoppedInTheMeantime checks that a failed request with a lock
// that is free afterwards means that the daemon does not run.
//
// @created-by T001
func TestStopCommandStoppedInTheMeantime(t *testing.T) {
	for name, err := range map[string]error{
		"api off":        apiclient.ErrNotRunning,
		"rejected token": apiclient.ErrUnauthorized,
		"other error":    errors.New("request failed: EOF"),
	} {
		t.Run(name, func(t *testing.T) {
			f := newStopFake(t, lockHeld, lockFree)
			f.answer(err)

			f.check(t, f.run(t), ExitNotRunning, stopNotRunningOut)
		})
	}
}

// TestStopCommandCancelled checks that a cancelled context ends the wait.
//
// @created-by T001
func TestStopCommandCancelled(t *testing.T) {
	f := newStopFake(t, lockHeld)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopRequest = func(context.Context, cmdEnv) error {
		cancel()
		return nil
	}

	f.check(t, stopCommand(ctx, f.env, nil), ExitFailure, "", "sent", "stopping")
}

// TestStopCommandInterrupt checks that stop waits on the signal context, so
// that Ctrl+C ends the wait. The parent context stays open and no real signal is
// sent.
//
// @created-by T002
func TestStopCommandInterrupt(t *testing.T) {
	f := newStopFake(t, lockHeld)
	interrupt := func() {}
	released := false
	stopNotifyContext = func(parent context.Context, signals ...os.Signal) (context.Context, context.CancelFunc) {
		if !slices.Contains(signals, os.Interrupt) {
			t.Errorf("signals = %v, want os.Interrupt in the list", signals)
		}
		ctx, cancel := context.WithCancel(parent)
		interrupt = cancel
		return ctx, func() {
			released = true
			cancel()
		}
	}
	stopRequest = func(context.Context, cmdEnv) error {
		interrupt()
		return nil
	}

	// The guard ends a wait that ignores the signal context. It must not expire.
	parent, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	f.check(t, stopCommand(parent, f.env, nil), ExitFailure, "", "sent", "stopping")
	if err := parent.Err(); err != nil {
		t.Errorf("parent context = %v, want an open context: stop did not wait on the signal context", err)
	}
	if !released {
		t.Error("the signal context was not released")
	}
}

// TestStopCommandExtraArgument checks that an argument is a usage error.
//
// @created-by T001
func TestStopCommandExtraArgument(t *testing.T) {
	f := newStopFake(t, lockHeld)
	f.answer(nil)

	f.check(t, f.run(t, "now"), ExitUsage, "", "stop")
	if f.requests != 0 {
		t.Errorf("requests = %d, want 0", f.requests)
	}
}

// TestStopCommandRealRequest keeps the real request: discovery and POST
// /shutdown against a local test server. No output may hold the token.
//
// @created-by T001
func TestStopCommandRealRequest(t *testing.T) {
	for name, tc := range map[string]struct {
		status   int
		states   []lockState
		wantCode int
		wantOut  string
		errParts []string
	}{
		"accepted": {
			status: http.StatusAccepted, states: []lockState{lockHeld, lockFree},
			wantCode: ExitOK, wantOut: stopStoppedOut,
		},
		"rejected token": {
			status: http.StatusUnauthorized, states: []lockState{lockHeld},
			wantCode: ExitFailure, errParts: []string{"rejected the token"},
		},
		"server error": {
			status: http.StatusInternalServerError, states: []lockState{lockHeld},
			wantCode: ExitFailure, errParts: []string{"HTTP 500"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStopFake(t, tc.states...)
			var posts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/shutdown" &&
					r.Header.Get("Authorization") == "Bearer "+stopTestToken {
					posts.Add(1)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"stopping":true}`))
			}))
			defer srv.Close()
			writeStopFile(t, config.TokenPath(f.env.Config.ConfigPath), stopTestToken+"\n")
			writeStopFile(t, config.RunInfoPath(f.env.Config.DataDir),
				`{"api_addr":"`+srv.Listener.Addr().String()+`"}`)

			f.check(t, f.run(t), tc.wantCode, tc.wantOut, tc.errParts...)
			if n := posts.Load(); n != 1 {
				t.Errorf("POST /shutdown with the token = %d, want 1", n)
			}
		})
	}
}

// writeStopFile writes a file and its folder.
func writeStopFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
