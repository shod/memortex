package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// answerProvider is a carder provider for the end-to-end test: it never calls
// out and always returns the same answer text.
//
// @created-by T027
type answerProvider struct{ text string }

// Name returns the fake name.
func (answerProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (answerProvider) Ready(context.Context) error { return nil }

// Call returns the fixed answer.
func (p answerProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	return carder.Response{Text: p.text, Model: req.Model, TokensIn: 100, TokensOut: 50, CostUSD: 0.001, CostReported: true}, nil
}

// TestCarderEndToEnd runs the daemon on a fixture Claude Code root with a fake
// provider that returns the example answer. The segments are closed by a first
// sync before the daemon starts: the carder waits idleWait (60 s) on an empty
// queue and has no wake-up yet, so it must find the pending segments on its
// first pass. The test waits (with a deadline) for the card, stops the daemon
// and checks the exit code, then finds the card with the search command.
//
// @created-by T027
// @spec FR-001
// @spec FR-005
func TestCarderEndToEnd(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}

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

	// Seed the source and close the segments with one manual sync.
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

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	hooks := &runHooks{tick: 20 * time.Millisecond, provider: answerProvider{text: string(answer)}}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	// Wait for the card with a deadline.
	deadline := time.Now().Add(20 * time.Second)
	for !hasCard(t, dataDir) {
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before the card existed\nstderr: %s", code, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("no card within 20s\nstderr: %s", stderr.String())
		}
		time.Sleep(25 * time.Millisecond)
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

	code, out, errOut := runSearchIn(dataDir, "--json", "tripbot")
	if code != ExitOK {
		t.Fatalf("search exit code = %d\nstderr: %s", code, errOut)
	}
	var rows []jsonRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("parse search output %q: %v", out, err)
	}
	if len(rows) != 1 || rows[0].Type != "error_fix" {
		t.Fatalf("search rows = %+v, want one error_fix card", rows)
	}
}

// hasCard reports whether the store of dataDir holds a card. It opens the store
// read-only, so it does not disturb the running daemon.
//
// @created-by T027
func hasCard(t *testing.T, dataDir string) bool {
	t.Helper()
	st, err := store.Open(context.Background(), config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return false
	}
	defer func() { _ = st.Close() }()
	cards, err := st.ListCards(context.Background(), store.CardFilter{Limit: 1})
	return err == nil && len(cards) > 0
}
