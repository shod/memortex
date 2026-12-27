package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// blockingProvider is a carder provider whose Call blocks until its context is
// canceled. It reports the start of each call on called.
//
// @created-by T030
type blockingProvider struct {
	called    chan struct{}
	cancelled chan struct{}
}

// Name returns the fake name.
func (blockingProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (blockingProvider) Ready(context.Context) error { return nil }

// Call signals the start, then waits for the cancel of ctx and returns its error.
func (p blockingProvider) Call(ctx context.Context, _ carder.Request) (carder.Response, error) {
	select {
	case p.called <- struct{}{}:
	default:
	}
	<-ctx.Done()
	close(p.cancelled)

	return carder.Response{}, ctx.Err()
}

// TestCarderStopDuringCall stops the daemon while the provider call is in
// progress. No card must be written. After the next start the segments of the
// batch must be pending again and be processed again (a card appears).
//
// @created-by T030
// @spec FR-016
// @spec FR-018
func TestCarderStopDuringCall(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}

	seedClosedSegments(t, dataDir, cfg)

	// First run: the provider blocks; stop the daemon during the call.
	bp := blockingProvider{called: make(chan struct{}, 1), cancelled: make(chan struct{})}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	hooks := &runHooks{tick: 20 * time.Millisecond, provider: bp}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	select {
	case <-bp.called:
	case code := <-done:
		t.Fatalf("daemon ended with %d before the provider call\nstderr: %s", code, stderr.String())
	case <-time.After(20 * time.Second):
		cancel()
		t.Fatalf("provider was not called within 20s\nstderr: %s", stderr.String())
	}
	cancel()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}
	select {
	case <-bp.cancelled:
	default:
		t.Fatal("the provider call was not canceled by the stop")
	}
	if hasCard(t, dataDir) {
		t.Fatal("a card was written during the stopped call")
	}

	// Second run: a working provider must process the same segments again.
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	runCtx2, cancel2 := context.WithCancel(ctx)
	defer cancel2()
	var stderr2 bytes.Buffer
	done2 := make(chan int, 1)
	hooks2 := &runHooks{tick: 20 * time.Millisecond, provider: answerProvider{text: string(answer)}}
	go func() { done2 <- runDaemonWith(runCtx2, cfg, &stderr2, hooks2) }()

	deadline := time.Now().Add(20 * time.Second)
	for !hasCard(t, dataDir) {
		select {
		case code := <-done2:
			t.Fatalf("second daemon ended with %d before the card existed\nstderr: %s", code, stderr2.String())
		default:
		}
		if time.Now().After(deadline) {
			cancel2()
			t.Fatalf("segments were not processed again within 20s\nstderr: %s", stderr2.String())
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel2()
	select {
	case code := <-done2:
		if code != ExitOK {
			t.Fatalf("second exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr2.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("second daemon did not stop within 10s")
	}
}

// seedClosedSegments writes the Claude Code fixture and closes its segments with
// one manual sync, so the carder finds pending segments on its first pass.
//
// @created-by T030
func seedClosedSegments(t *testing.T, dataDir string, cfg config.Config) {
	t.Helper()
	ctx := t.Context()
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
	st, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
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
	job, err := claudeCodeFactory(st, cfg, slog.New(slog.DiscardHandler))(store.Source{ID: id, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
}

// runSafeCarderEnding runs a safeCarder whose run func returns runErr. The store
// starts with the carder state working. It returns the stored carder state after
// the run and the Run result.
//
// @created-by T003
func runSafeCarderEnding(t *testing.T, runErr error) (store.CarderState, error) {
	t.Helper()
	ctx := t.Context()
	st := storetest.New(t)
	if err := st.SetCarderState(ctx, store.CarderState{State: "working"}); err != nil {
		t.Fatalf("seed carder state: %v", err)
	}
	sc := safeCarder{
		log: slog.New(slog.DiscardHandler),
		st:  st,
		run: func(context.Context) error { return runErr },
	}
	got := sc.Run(ctx)
	status, err := st.CarderStatus(ctx, "2026-12-10")
	if err != nil {
		t.Fatalf("read carder state: %v", err)
	}

	return status.State, got
}

// TestSafeCarderWritesStoppedOnError ends the carder run with an error that is
// not a cancel. The stored state must be stopped with a reason, Run must return
// nil, and the status text must show the reason.
//
// @created-by T003
// @spec 261210-carder-stops-on-invalid-result/Requirement-4
func TestSafeCarderWritesStoppedOnError(t *testing.T) {
	state, got := runSafeCarderEnding(t, errors.New("boom"))
	if got != nil {
		t.Fatalf("Run = %v, want nil", got)
	}
	if state.State != "stopped" {
		t.Fatalf("carder state = %q, want stopped", state.State)
	}
	if state.Reason == "" {
		t.Fatal("stopped state has an empty reason")
	}
	text := carderStateText(CarderReport{State: state.State, Reason: state.Reason})
	if want := "stopped — " + state.Reason; text != want {
		t.Fatalf("carderStateText = %q, want %q", text, want)
	}
}

// TestSafeCarderCanceledKeepsState ends the carder run with a cancel. A clean
// stop of the daemon must not write the state stopped.
//
// @created-by T003
// @spec 261210-carder-stops-on-invalid-result/Requirement-5
func TestSafeCarderCanceledKeepsState(t *testing.T) {
	state, got := runSafeCarderEnding(t, context.Canceled)
	if got != nil {
		t.Fatalf("Run = %v, want nil", got)
	}
	if state.State == "stopped" {
		t.Fatal("a canceled run wrote the state stopped")
	}
}

// TestSafeCarderStoppedReasonIsRedacted ends the carder run with an error that
// holds a secret. The stored reason must hold the redact marker, not the secret.
//
// @spec 261210-carder-stops-on-invalid-result/Requirement-4
func TestSafeCarderStoppedReasonIsRedacted(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2c3", 6)
	state, _ := runSafeCarderEnding(t, errors.New("store rejected text with "+secret))
	if state.State != apiproto.CarderStopped {
		t.Fatalf("carder state = %q, want %s", state.State, apiproto.CarderStopped)
	}
	if strings.Contains(state.Reason, secret) {
		t.Fatalf("stopped reason holds the raw secret: %q", state.Reason)
	}
	if !strings.Contains(state.Reason, "store rejected text with") {
		t.Fatalf("stopped reason lost the error text: %q", state.Reason)
	}
}

// TestBuildCarderRunnerWritesStopped checks the wiring of the daemon carder:
// the runner that buildCarderRunner returns must write the state stopped to the
// store it got. It fails when buildCarderRunner does not pass the store.
//
// @spec 261210-carder-stops-on-invalid-result/Requirement-4
func TestBuildCarderRunnerWritesStopped(t *testing.T) {
	ctx := t.Context()
	st := storetest.New(t)
	if err := st.SetCarderState(ctx, store.CarderState{State: apiproto.CarderWorking}); err != nil {
		t.Fatalf("seed carder state: %v", err)
	}
	provider := blockingProvider{called: make(chan struct{}, 1), cancelled: make(chan struct{})}
	cfg := config.Config{DataDir: t.TempDir()}
	runner := buildCarderRunner(ctx, st, provider, cfg, slog.New(slog.DiscardHandler),
		&runHooks{provider: provider}, nil, func() bool { return false }, nil, nil, nil)
	built, ok := runner.(safeCarder)
	if !ok {
		t.Fatalf("runner type = %T, want safeCarder", runner)
	}
	built.run = func(context.Context) error { return errors.New("boom") }
	if err := built.Run(ctx); err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	status, err := st.CarderStatus(ctx, "2026-12-10")
	if err != nil {
		t.Fatalf("read carder state: %v", err)
	}
	if status.State.State != apiproto.CarderStopped {
		t.Fatalf("carder state = %q, want %s", status.State.State, apiproto.CarderStopped)
	}
}
